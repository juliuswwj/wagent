package auth

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/anthropics/wagent/internal/config"
	"github.com/anthropics/wagent/internal/model"
	"github.com/anthropics/wagent/internal/store"
	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"
	"golang.org/x/oauth2"
	"golang.org/x/oauth2/google"
)

type contextKey string

const UserContextKey contextKey = "user"

// Service handles OAuth2 and JWT operations.
type Service struct {
	oauthCfg  *oauth2.Config
	jwtSecret []byte
	jwtExpiry time.Duration
	store     *store.Store
}

// New creates an auth service.
func New(cfg *config.AuthConfig, s *store.Store) (*Service, error) {
	expiry, err := time.ParseDuration(cfg.JWTExpiry)
	if err != nil {
		expiry = 24 * time.Hour
	}
	oauthCfg := &oauth2.Config{
		ClientID:     cfg.Google.ClientID,
		ClientSecret: cfg.Google.ClientSecret,
		RedirectURL:  cfg.Google.RedirectURL,
		Scopes:       []string{"openid", "email", "profile"},
		Endpoint:     google.Endpoint,
	}
	return &Service{
		oauthCfg:  oauthCfg,
		jwtSecret: []byte(cfg.JWTSecret),
		jwtExpiry: expiry,
		store:     s,
	}, nil
}

// GoogleLoginURL returns the OAuth2 consent URL.
func (s *Service) GoogleLoginURL(state string) string {
	return s.oauthCfg.AuthCodeURL(state, oauth2.AccessTypeOffline)
}

// GoogleCallback exchanges the auth code, fetches user info, upserts user, and returns a JWT.
func (s *Service) GoogleCallback(ctx context.Context, code string) (string, *model.User, error) {
	token, err := s.oauthCfg.Exchange(ctx, code)
	if err != nil {
		return "", nil, fmt.Errorf("exchange token: %w", err)
	}
	client := s.oauthCfg.Client(ctx, token)
	resp, err := client.Get("https://www.googleapis.com/oauth2/v2/userinfo")
	if err != nil {
		return "", nil, fmt.Errorf("get userinfo: %w", err)
	}
	defer resp.Body.Close()

	var info struct {
		ID      string `json:"id"`
		Email   string `json:"email"`
		Name    string `json:"name"`
		Picture string `json:"picture"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&info); err != nil {
		return "", nil, fmt.Errorf("decode userinfo: %w", err)
	}

	// Upsert user
	user := &model.User{
		ID:        info.ID,
		Email:     info.Email,
		Name:      info.Name,
		AvatarURL: info.Picture,
		Role:      "user",
	}
	// Check if user exists to preserve existing role
	existing, _ := s.store.GetUserByEmail(ctx, info.Email)
	if existing != nil {
		user.ID = existing.ID
		user.Role = existing.Role
	} else {
		user.ID = uuid.New().String()
	}
	if err := s.store.UpsertUser(ctx, user); err != nil {
		return "", nil, fmt.Errorf("upsert user: %w", err)
	}

	jwtToken, err := s.SignJWT(user)
	if err != nil {
		return "", nil, fmt.Errorf("sign jwt: %w", err)
	}
	return jwtToken, user, nil
}

// SignJWT creates a signed JWT for the given user.
func (s *Service) SignJWT(user *model.User) (string, error) {
	now := time.Now()
	claims := jwt.MapClaims{
		"sub":   user.ID,
		"email": user.Email,
		"name":  user.Name,
		"role":  user.Role,
		"iat":   now.Unix(),
		"exp":   now.Add(s.jwtExpiry).Unix(),
		"jti":   uuid.New().String(),
	}
	token := jwt.NewWithClaims(jwt.SigningMethodHS256, claims)
	return token.SignedString(s.jwtSecret)
}

// ValidateJWT parses and validates a JWT, returning the claims.
func (s *Service) ValidateJWT(tokenStr string) (jwt.MapClaims, error) {
	token, err := jwt.Parse(tokenStr, func(t *jwt.Token) (interface{}, error) {
		if _, ok := t.Method.(*jwt.SigningMethodHMAC); !ok {
			return nil, fmt.Errorf("unexpected signing method: %v", t.Header["alg"])
		}
		return s.jwtSecret, nil
	})
	if err != nil {
		return nil, err
	}
	claims, ok := token.Claims.(jwt.MapClaims)
	if !ok || !token.Valid {
		return nil, fmt.Errorf("invalid token")
	}
	return claims, nil
}

// UserFromClaims extracts a User from JWT claims.
func UserFromClaims(claims jwt.MapClaims) *model.User {
	return &model.User{
		ID:    claimStr(claims, "sub"),
		Email: claimStr(claims, "email"),
		Name:  claimStr(claims, "name"),
		Role:  claimStr(claims, "role"),
	}
}

func claimStr(c jwt.MapClaims, key string) string {
	v, _ := c[key].(string)
	return v
}

// Middleware returns an HTTP middleware that validates JWT from Authorization header.
func (s *Service) Middleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		tokenStr := extractToken(r)
		if tokenStr == "" {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		claims, err := s.ValidateJWT(tokenStr)
		if err != nil {
			http.Error(w, "invalid token", http.StatusUnauthorized)
			return
		}
		user := UserFromClaims(claims)
		ctx := context.WithValue(r.Context(), UserContextKey, user)
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

// GetUser extracts the authenticated user from context.
func GetUser(ctx context.Context) *model.User {
	u, _ := ctx.Value(UserContextKey).(*model.User)
	return u
}

func extractToken(r *http.Request) string {
	// Try Authorization header first
	auth := r.Header.Get("Authorization")
	if strings.HasPrefix(auth, "Bearer ") {
		return strings.TrimPrefix(auth, "Bearer ")
	}
	// Try query parameter (for WebSocket)
	return r.URL.Query().Get("token")
}
