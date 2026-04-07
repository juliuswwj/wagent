package auth

import (
	"context"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"

	"github.com/anthropics/wagent/internal/config"
	"github.com/anthropics/wagent/internal/model"
	"github.com/anthropics/wagent/internal/store"
	"github.com/golang-jwt/jwt/v5"
)

func newTestAuth(t *testing.T) *Service {
	t.Helper()
	dbPath := filepath.Join(t.TempDir(), "test.db")
	s, err := store.New(dbPath)
	if err != nil {
		t.Fatalf("store.New: %v", err)
	}
	t.Cleanup(func() { s.Close() })

	cfg := &config.AuthConfig{
		Google: config.GoogleOAuthConfig{
			ClientID:     "test-client-id",
			ClientSecret: "test-client-secret",
			RedirectURL:  "http://localhost/callback",
		},
		JWTSecret: "test-secret-key-32bytes-long!!!",
		JWTExpiry: "1h",
	}
	svc, err := New(cfg, s)
	if err != nil {
		t.Fatalf("auth.New: %v", err)
	}
	return svc
}

func TestSignAndValidateJWT(t *testing.T) {
	svc := newTestAuth(t)

	user := &model.User{
		ID:    "user-123",
		Email: "alice@example.com",
		Name:  "Alice",
		Role:  "admin",
	}

	tokenStr, err := svc.SignJWT(user)
	if err != nil {
		t.Fatalf("SignJWT: %v", err)
	}
	if tokenStr == "" {
		t.Fatal("token is empty")
	}

	claims, err := svc.ValidateJWT(tokenStr)
	if err != nil {
		t.Fatalf("ValidateJWT: %v", err)
	}

	if claims["sub"] != "user-123" {
		t.Errorf("sub = %v, want user-123", claims["sub"])
	}
	if claims["email"] != "alice@example.com" {
		t.Errorf("email = %v", claims["email"])
	}
	if claims["name"] != "Alice" {
		t.Errorf("name = %v", claims["name"])
	}
	if claims["role"] != "admin" {
		t.Errorf("role = %v", claims["role"])
	}
	if claims["jti"] == nil || claims["jti"] == "" {
		t.Error("jti should be set")
	}
}

func TestValidateJWT_Invalid(t *testing.T) {
	svc := newTestAuth(t)

	_, err := svc.ValidateJWT("not-a-real-token")
	if err == nil {
		t.Fatal("expected error for invalid token")
	}
}

func TestValidateJWT_WrongSecret(t *testing.T) {
	svc := newTestAuth(t)

	// Sign with a different secret
	claims := jwt.MapClaims{
		"sub": "user-123",
		"exp": time.Now().Add(time.Hour).Unix(),
	}
	token := jwt.NewWithClaims(jwt.SigningMethodHS256, claims)
	tokenStr, _ := token.SignedString([]byte("wrong-secret"))

	_, err := svc.ValidateJWT(tokenStr)
	if err == nil {
		t.Fatal("expected error for wrong secret")
	}
}

func TestValidateJWT_Expired(t *testing.T) {
	svc := newTestAuth(t)

	claims := jwt.MapClaims{
		"sub": "user-123",
		"exp": time.Now().Add(-time.Hour).Unix(),
	}
	token := jwt.NewWithClaims(jwt.SigningMethodHS256, claims)
	tokenStr, _ := token.SignedString([]byte("test-secret-key-32bytes-long!!!"))

	_, err := svc.ValidateJWT(tokenStr)
	if err == nil {
		t.Fatal("expected error for expired token")
	}
}

func TestValidateJWT_WrongSigningMethod(t *testing.T) {
	svc := newTestAuth(t)

	// Sign with RSA method but HMAC secret (should fail validation)
	claims := jwt.MapClaims{
		"sub": "user-123",
		"exp": time.Now().Add(time.Hour).Unix(),
	}
	token := jwt.NewWithClaims(jwt.SigningMethodNone, claims)
	tokenStr, _ := token.SignedString(jwt.UnsafeAllowNoneSignatureType)

	_, err := svc.ValidateJWT(tokenStr)
	if err == nil {
		t.Fatal("expected error for none signing method")
	}
}

func TestUserFromClaims(t *testing.T) {
	claims := jwt.MapClaims{
		"sub":   "u1",
		"email": "test@example.com",
		"name":  "Test User",
		"role":  "viewer",
	}
	user := UserFromClaims(claims)
	if user.ID != "u1" {
		t.Errorf("ID = %q", user.ID)
	}
	if user.Email != "test@example.com" {
		t.Errorf("Email = %q", user.Email)
	}
	if user.Name != "Test User" {
		t.Errorf("Name = %q", user.Name)
	}
	if user.Role != "viewer" {
		t.Errorf("Role = %q", user.Role)
	}
}

func TestUserFromClaims_MissingFields(t *testing.T) {
	claims := jwt.MapClaims{}
	user := UserFromClaims(claims)
	if user.ID != "" || user.Email != "" || user.Name != "" || user.Role != "" {
		t.Errorf("expected empty user, got %+v", user)
	}
}

func TestMiddleware_ValidToken(t *testing.T) {
	svc := newTestAuth(t)

	user := &model.User{ID: "u1", Email: "a@x.com", Name: "A", Role: "user"}
	tokenStr, _ := svc.SignJWT(user)

	var gotUser *model.User
	handler := svc.Middleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotUser = GetUser(r.Context())
		w.WriteHeader(http.StatusOK)
	}))

	req := httptest.NewRequest("GET", "/api/me", nil)
	req.Header.Set("Authorization", "Bearer "+tokenStr)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Errorf("status = %d, want 200", rec.Code)
	}
	if gotUser == nil {
		t.Fatal("user not set in context")
	}
	if gotUser.ID != "u1" {
		t.Errorf("user.ID = %q, want u1", gotUser.ID)
	}
}

func TestMiddleware_NoToken(t *testing.T) {
	svc := newTestAuth(t)

	handler := svc.Middleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Fatal("handler should not be called")
	}))

	req := httptest.NewRequest("GET", "/api/me", nil)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusUnauthorized {
		t.Errorf("status = %d, want 401", rec.Code)
	}
}

func TestMiddleware_InvalidToken(t *testing.T) {
	svc := newTestAuth(t)

	handler := svc.Middleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Fatal("handler should not be called")
	}))

	req := httptest.NewRequest("GET", "/api/me", nil)
	req.Header.Set("Authorization", "Bearer invalid-token")
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusUnauthorized {
		t.Errorf("status = %d, want 401", rec.Code)
	}
}

func TestMiddleware_QueryToken(t *testing.T) {
	svc := newTestAuth(t)

	user := &model.User{ID: "u1", Email: "a@x.com", Name: "A", Role: "user"}
	tokenStr, _ := svc.SignJWT(user)

	var gotUser *model.User
	handler := svc.Middleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotUser = GetUser(r.Context())
		w.WriteHeader(http.StatusOK)
	}))

	req := httptest.NewRequest("GET", "/ws?token="+tokenStr, nil)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Errorf("status = %d, want 200", rec.Code)
	}
	if gotUser == nil || gotUser.ID != "u1" {
		t.Errorf("user = %+v", gotUser)
	}
}

func TestGetUser_NoContext(t *testing.T) {
	user := GetUser(context.Background())
	if user != nil {
		t.Errorf("expected nil, got %+v", user)
	}
}

func TestGoogleLoginURL(t *testing.T) {
	svc := newTestAuth(t)
	url := svc.GoogleLoginURL("test-state")
	if url == "" {
		t.Fatal("URL is empty")
	}
	// Should contain client_id and state
	if !contains(url, "client_id=test-client-id") {
		t.Errorf("URL missing client_id: %s", url)
	}
	if !contains(url, "state=test-state") {
		t.Errorf("URL missing state: %s", url)
	}
}

func TestNew_InvalidExpiry(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "test.db")
	s, _ := store.New(dbPath)
	defer s.Close()

	cfg := &config.AuthConfig{
		JWTSecret: "secret",
		JWTExpiry: "invalid-duration",
	}
	svc, err := New(cfg, s)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	// Should fallback to 24h
	if svc.jwtExpiry != 24*time.Hour {
		t.Errorf("expiry = %v, want 24h", svc.jwtExpiry)
	}
}

func contains(s, substr string) bool {
	return len(s) >= len(substr) && searchString(s, substr)
}

func searchString(s, substr string) bool {
	for i := 0; i <= len(s)-len(substr); i++ {
		if s[i:i+len(substr)] == substr {
			return true
		}
	}
	return false
}
