package ws

import (
	"context"
	"encoding/json"
	"log"
	"net/http"
	"sync"
	"time"

	"github.com/juliuswwj/wagent/internal/auth"
	"github.com/juliuswwj/wagent/internal/model"
	"github.com/google/uuid"
	"nhooyr.io/websocket"
	"nhooyr.io/websocket/wsjson"
)

const (
	writeTimeout = 10 * time.Second
	pingInterval = 30 * time.Second
	pongTimeout  = 60 * time.Second
)

// Client represents a connected WebSocket client.
type Client struct {
	ID     string
	UserID string
	User   *model.User
	conn   *websocket.Conn
	hub    *Hub
	send   chan *Message
	ctx    context.Context
	cancel context.CancelFunc
}

// Hub manages all active WebSocket connections and message routing.
type Hub struct {
	mu       sync.RWMutex
	clients  map[string]*Client            // clientID -> Client
	users    map[string]map[string]*Client  // userID -> {clientID -> Client}
	authSvc  *auth.Service
	handlers map[string]MessageHandler       // type -> handler
}

// MessageHandler processes an incoming WebSocket message.
type MessageHandler func(client *Client, msg *Message) error

// NewHub creates a new WebSocket hub.
func NewHub(authSvc *auth.Service) *Hub {
	return &Hub{
		clients:  make(map[string]*Client),
		users:    make(map[string]map[string]*Client),
		authSvc:  authSvc,
		handlers: make(map[string]MessageHandler),
	}
}

// RegisterHandler registers a handler for a message type.
func (h *Hub) RegisterHandler(msgType string, handler MessageHandler) {
	h.handlers[msgType] = handler
}

// ServeHTTP upgrades HTTP to WebSocket with JWT auth.
func (h *Hub) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	// Validate JWT from query param
	tokenStr := r.URL.Query().Get("token")
	if tokenStr == "" {
		http.Error(w, "missing token", http.StatusUnauthorized)
		return
	}
	claims, err := h.authSvc.ValidateJWT(tokenStr)
	if err != nil {
		http.Error(w, "invalid token", http.StatusUnauthorized)
		return
	}
	user := auth.UserFromClaims(claims)

	conn, err := websocket.Accept(w, r, &websocket.AcceptOptions{
		InsecureSkipVerify: true, // Allow all origins in dev
	})
	if err != nil {
		log.Printf("websocket accept: %v", err)
		return
	}

	ctx, cancel := context.WithCancel(r.Context())
	client := &Client{
		ID:     uuid.New().String(),
		UserID: user.ID,
		User:   user,
		conn:   conn,
		hub:    h,
		send:   make(chan *Message, 256),
		ctx:    ctx,
		cancel: cancel,
	}

	h.register(client)
	go client.writePump()
	client.readPump()
}

func (h *Hub) register(c *Client) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.clients[c.ID] = c
	if h.users[c.UserID] == nil {
		h.users[c.UserID] = make(map[string]*Client)
	}
	h.users[c.UserID][c.ID] = c
	log.Printf("client connected: %s (user: %s)", c.ID, c.User.Email)
}

func (h *Hub) unregister(c *Client) {
	h.mu.Lock()
	defer h.mu.Unlock()
	delete(h.clients, c.ID)
	if userClients, ok := h.users[c.UserID]; ok {
		delete(userClients, c.ID)
		if len(userClients) == 0 {
			delete(h.users, c.UserID)
		}
	}
	log.Printf("client disconnected: %s (user: %s)", c.ID, c.User.Email)
}

// SendToUser sends a message to all connected clients of a user.
func (h *Hub) SendToUser(userID string, msg *Message) {
	h.mu.RLock()
	userClients := h.users[userID]
	clients := make([]*Client, 0, len(userClients))
	for _, c := range userClients {
		clients = append(clients, c)
	}
	h.mu.RUnlock()
	for _, c := range clients {
		select {
		case c.send <- msg:
		default:
			log.Printf("send buffer full for client %s, dropping message", c.ID)
		}
	}
}

// SendToClient sends a message to a specific client.
func (h *Hub) SendToClient(clientID string, msg *Message) {
	h.mu.RLock()
	c, ok := h.clients[clientID]
	h.mu.RUnlock()
	if ok {
		select {
		case c.send <- msg:
		default:
		}
	}
}

func (c *Client) readPump() {
	defer func() {
		c.hub.unregister(c)
		c.cancel()
		c.conn.Close(websocket.StatusNormalClosure, "")
	}()

	for {
		var msg Message
		err := wsjson.Read(c.ctx, c.conn, &msg)
		if err != nil {
			if websocket.CloseStatus(err) == websocket.StatusNormalClosure {
				return
			}
			log.Printf("read error from %s: %v", c.ID, err)
			return
		}
		if msg.Ts == 0 {
			msg.Ts = time.Now().Unix()
		}
		if msg.ID == "" {
			msg.ID = uuid.New().String()
		}

		handler, ok := c.hub.handlers[msg.Type]
		if !ok {
			c.sendError(msg.ID, 400, "unknown message type: "+msg.Type)
			continue
		}
		if err := handler(c, &msg); err != nil {
			c.sendError(msg.ID, 500, err.Error())
		}
	}
}

func (c *Client) writePump() {
	ticker := time.NewTicker(pingInterval)
	defer ticker.Stop()

	for {
		select {
		case msg, ok := <-c.send:
			if !ok {
				return
			}
			ctx, cancel := context.WithTimeout(c.ctx, writeTimeout)
			err := wsjson.Write(ctx, c.conn, msg)
			cancel()
			if err != nil {
				log.Printf("write error to %s: %v", c.ID, err)
				return
			}
		case <-ticker.C:
			ctx, cancel := context.WithTimeout(c.ctx, writeTimeout)
			err := c.conn.Ping(ctx)
			cancel()
			if err != nil {
				log.Printf("ping error to %s: %v", c.ID, err)
				return
			}
		case <-c.ctx.Done():
			return
		}
	}
}

func (c *Client) sendError(reqID string, code int, message string) {
	payload, _ := json.Marshal(SystemErrorPayload{
		Code:    code,
		Message: message,
	})
	c.send <- &Message{
		ID:      reqID,
		Type:    "system",
		Action:  "error",
		Payload: payload,
		Ts:      time.Now().Unix(),
	}
}

// Send sends a message directly to this client.
func (c *Client) Send(msg *Message) {
	select {
	case c.send <- msg:
	default:
	}
}

// Ctx returns the client's context.
func (c *Client) Ctx() context.Context {
	return c.ctx
}
