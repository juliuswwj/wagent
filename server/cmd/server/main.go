package main

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/anthropics/wagent/internal/agent"
	"github.com/anthropics/wagent/internal/auth"
	"github.com/anthropics/wagent/internal/channel"
	"github.com/anthropics/wagent/internal/config"
	"github.com/anthropics/wagent/internal/file"
	"github.com/anthropics/wagent/internal/mcp"
	"github.com/anthropics/wagent/internal/media"
	"github.com/anthropics/wagent/internal/model"
	"github.com/anthropics/wagent/internal/store"
	"github.com/anthropics/wagent/internal/ws"
	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"
	"github.com/google/uuid"
	"github.com/redis/go-redis/v9"
)

func main() {
	// Load config
	cfgPath := "config.yaml"
	if p := os.Getenv("WAGENT_CONFIG"); p != "" {
		cfgPath = p
	}
	cfg, err := config.Load(cfgPath)
	if err != nil {
		log.Fatalf("load config: %v", err)
	}

	// Init SQLite
	db, err := store.New(cfg.Database.Path)
	if err != nil {
		log.Fatalf("init store: %v", err)
	}
	defer db.Close()

	// Init Redis (optional — graceful degradation if unavailable)
	var rdb *redis.Client
	rdb = redis.NewClient(&redis.Options{
		Addr:     cfg.Redis.Addr,
		Password: cfg.Redis.Password,
		DB:       cfg.Redis.DB,
	})
	if err := rdb.Ping(context.Background()).Err(); err != nil {
		log.Printf("warning: redis not available: %v (falling back to local-only sync)", err)
		rdb.Close()
		rdb = nil
	}
	if rdb != nil {
		defer rdb.Close()
	}

	// Init auth
	authSvc, err := auth.New(&cfg.Auth, db)
	if err != nil {
		log.Fatalf("init auth: %v", err)
	}

	// Init WebSocket hub
	hub := ws.NewHub(authSvc)

	// Init LLM registry and MCP manager
	llmRegistry := agent.NewLLMRegistry(cfg.LLM)
	mcpManager := mcp.NewManager()
	defer mcpManager.CloseAll()
	agentRunner := agent.NewRunner(llmRegistry, mcpManager)

	// Init channel service and chat handler
	channelSvc := channel.NewService(db)
	chatHandler := channel.NewChatHandler(db, channelSvc, hub, agentRunner)

	// Init sync (Redis pubsub for multi-device)
	syncSvc := channel.NewSync(rdb, hub, db)
	chatHandler.SetOnMessage(func(channelID string, msg *model.Message) {
		syncSvc.Publish(context.Background(), channelID, msg)
	})

	// Init file service and handler
	fileSvc := file.NewService(cfg.Files.Roots, db)
	fileHandler := file.NewHandler(fileSvc)
	mediaHandler := media.NewHandler(fileSvc)

	// Register WebSocket handlers
	hub.RegisterHandler("chat", chatHandler.Handle)
	hub.RegisterHandler("file", fileHandler.Handle)

	// Start Redis subscriber in background
	syncCtx, syncCancel := context.WithCancel(context.Background())
	defer syncCancel()
	go syncSvc.Subscribe(syncCtx)

	// Router
	r := chi.NewRouter()
	r.Use(middleware.Logger)
	r.Use(middleware.Recoverer)
	r.Use(middleware.RequestID)
	r.Use(corsMiddleware)

	// Health check
	r.Get("/health", func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).Encode(map[string]string{"status": "ok"})
	})

	// OAuth2 routes
	r.Get("/auth/login", func(w http.ResponseWriter, r *http.Request) {
		state := uuid.New().String()
		url := authSvc.GoogleLoginURL(state)
		http.Redirect(w, r, url, http.StatusTemporaryRedirect)
	})

	r.Get("/auth/callback", func(w http.ResponseWriter, r *http.Request) {
		code := r.URL.Query().Get("code")
		if code == "" {
			http.Error(w, "missing code", http.StatusBadRequest)
			return
		}
		token, user, err := authSvc.GoogleCallback(r.Context(), code)
		if err != nil {
			log.Printf("oauth callback error: %v", err)
			http.Error(w, "authentication failed", http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]interface{}{
			"token": token,
			"user":  user,
		})
	})

	// Protected REST API routes
	r.Group(func(r chi.Router) {
		r.Use(authSvc.Middleware)

		// User info
		r.Get("/api/me", func(w http.ResponseWriter, r *http.Request) {
			user := auth.GetUser(r.Context())
			jsonResponse(w, user)
		})

		// Channel CRUD
		r.Post("/api/channels", func(w http.ResponseWriter, r *http.Request) {
			user := auth.GetUser(r.Context())
			var input channel.CreateInput
			if err := json.NewDecoder(r.Body).Decode(&input); err != nil {
				http.Error(w, "invalid request body", http.StatusBadRequest)
				return
			}
			ch, err := channelSvc.Create(r.Context(), user.ID, &input)
			if err != nil {
				http.Error(w, err.Error(), http.StatusBadRequest)
				return
			}
			w.WriteHeader(http.StatusCreated)
			jsonResponse(w, ch)
		})

		r.Get("/api/channels", func(w http.ResponseWriter, r *http.Request) {
			user := auth.GetUser(r.Context())
			channels, err := channelSvc.List(r.Context(), user.ID)
			if err != nil {
				http.Error(w, err.Error(), http.StatusInternalServerError)
				return
			}
			if channels == nil {
				channels = []*model.Channel{}
			}
			jsonResponse(w, channels)
		})

		r.Get("/api/channels/{id}", func(w http.ResponseWriter, r *http.Request) {
			user := auth.GetUser(r.Context())
			id := chi.URLParam(r, "id")
			ch, err := channelSvc.Get(r.Context(), user.ID, id)
			if err != nil {
				http.Error(w, err.Error(), http.StatusForbidden)
				return
			}
			if ch == nil {
				http.Error(w, "not found", http.StatusNotFound)
				return
			}
			jsonResponse(w, ch)
		})

		r.Post("/api/channels/{id}/members", func(w http.ResponseWriter, r *http.Request) {
			user := auth.GetUser(r.Context())
			id := chi.URLParam(r, "id")
			var input struct {
				UserID string `json:"user_id"`
				Role   string `json:"role"`
			}
			if err := json.NewDecoder(r.Body).Decode(&input); err != nil {
				http.Error(w, "invalid request body", http.StatusBadRequest)
				return
			}
			if err := channelSvc.AddMember(r.Context(), user.ID, id, input.UserID, input.Role); err != nil {
				http.Error(w, err.Error(), http.StatusForbidden)
				return
			}
			w.WriteHeader(http.StatusNoContent)
		})
	})

	// WebSocket endpoint (auth via query token)
	r.Get("/ws", hub.ServeHTTP)

	// Media streaming (auth via middleware)
	r.Group(func(r chi.Router) {
		r.Use(authSvc.Middleware)
		r.Get("/media/stream", mediaHandler.ServeHTTP)
	})

	// Start server
	addr := fmt.Sprintf("%s:%d", cfg.Server.Host, cfg.Server.Port)
	srv := &http.Server{
		Addr:    addr,
		Handler: r,
	}

	go func() {
		log.Printf("server starting on %s", addr)
		if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			log.Fatalf("listen: %v", err)
		}
	}()

	quit := make(chan os.Signal, 1)
	signal.Notify(quit, syscall.SIGINT, syscall.SIGTERM)
	<-quit
	log.Println("shutting down...")

	syncCancel()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := srv.Shutdown(ctx); err != nil {
		log.Fatalf("shutdown: %v", err)
	}
	log.Println("server stopped")
}

func jsonResponse(w http.ResponseWriter, v interface{}) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(v)
}

func corsMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Access-Control-Allow-Origin", "*")
		w.Header().Set("Access-Control-Allow-Methods", "GET, POST, PUT, DELETE, OPTIONS")
		w.Header().Set("Access-Control-Allow-Headers", "Authorization, Content-Type")
		if r.Method == "OPTIONS" {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		next.ServeHTTP(w, r)
	})
}
