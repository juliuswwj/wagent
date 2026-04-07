package media

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/anthropics/wagent/internal/auth"
	"github.com/anthropics/wagent/internal/config"
	"github.com/anthropics/wagent/internal/file"
	"github.com/anthropics/wagent/internal/model"
	"github.com/anthropics/wagent/internal/store"
)

func newTestHandler(t *testing.T) (*Handler, *auth.Service, string) {
	t.Helper()
	root := t.TempDir()
	dbPath := filepath.Join(t.TempDir(), "test.db")
	s, _ := store.New(dbPath)
	t.Cleanup(func() { s.Close() })

	s.UpsertUser(context.Background(), &model.User{ID: "u1", Email: "a@x.com", Name: "A", Role: "user"})

	fileSvc := file.NewService([]config.FileRoot{{Name: "Test", Path: root}}, s)

	authCfg := &config.AuthConfig{JWTSecret: "test-secret-key-32bytes-long!!!", JWTExpiry: "1h"}
	authSvc, _ := auth.New(authCfg, s)

	return NewHandler(fileSvc), authSvc, root
}

func TestMedia_StreamFile(t *testing.T) {
	h, authSvc, root := newTestHandler(t)

	// Create a test media file
	videoPath := filepath.Join(root, "test.mp4")
	content := []byte("fake video content for testing range requests")
	os.WriteFile(videoPath, content, 0644)

	user := &model.User{ID: "u1", Email: "a@x.com", Name: "A", Role: "user"}
	token, _ := authSvc.SignJWT(user)

	// Wrap with auth middleware
	handler := authSvc.Middleware(http.HandlerFunc(h.ServeHTTP))

	req := httptest.NewRequest("GET", "/media/stream?path="+videoPath, nil)
	req.Header.Set("Authorization", "Bearer "+token)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Errorf("status = %d, want 200", rec.Code)
	}
	if rec.Header().Get("Content-Type") != "video/mp4" {
		t.Errorf("Content-Type = %q", rec.Header().Get("Content-Type"))
	}
	if rec.Header().Get("Accept-Ranges") != "bytes" {
		t.Errorf("Accept-Ranges = %q", rec.Header().Get("Accept-Ranges"))
	}
	if rec.Body.String() != string(content) {
		t.Errorf("body length = %d, want %d", rec.Body.Len(), len(content))
	}
}

func TestMedia_RangeRequest(t *testing.T) {
	h, authSvc, root := newTestHandler(t)

	videoPath := filepath.Join(root, "test.mp4")
	content := []byte("0123456789ABCDEF")
	os.WriteFile(videoPath, content, 0644)

	user := &model.User{ID: "u1", Email: "a@x.com", Name: "A", Role: "user"}
	token, _ := authSvc.SignJWT(user)

	handler := authSvc.Middleware(http.HandlerFunc(h.ServeHTTP))

	req := httptest.NewRequest("GET", "/media/stream?path="+videoPath, nil)
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Range", "bytes=0-9")
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusPartialContent {
		t.Errorf("status = %d, want 206", rec.Code)
	}
	if rec.Body.String() != "0123456789" {
		t.Errorf("body = %q", rec.Body.String())
	}
}

func TestMedia_NoAuth(t *testing.T) {
	h, authSvc, _ := newTestHandler(t)
	handler := authSvc.Middleware(http.HandlerFunc(h.ServeHTTP))

	req := httptest.NewRequest("GET", "/media/stream?path=/test.mp4", nil)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusUnauthorized {
		t.Errorf("status = %d, want 401", rec.Code)
	}
}

func TestMedia_MissingPath(t *testing.T) {
	h, authSvc, _ := newTestHandler(t)

	user := &model.User{ID: "u1", Email: "a@x.com", Name: "A", Role: "user"}
	token, _ := authSvc.SignJWT(user)

	handler := authSvc.Middleware(http.HandlerFunc(h.ServeHTTP))

	req := httptest.NewRequest("GET", "/media/stream", nil)
	req.Header.Set("Authorization", "Bearer "+token)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusBadRequest {
		t.Errorf("status = %d, want 400", rec.Code)
	}
}

func TestMedia_FileNotFound(t *testing.T) {
	h, authSvc, root := newTestHandler(t)

	user := &model.User{ID: "u1", Email: "a@x.com", Name: "A", Role: "user"}
	token, _ := authSvc.SignJWT(user)

	handler := authSvc.Middleware(http.HandlerFunc(h.ServeHTTP))

	req := httptest.NewRequest("GET", "/media/stream?path="+filepath.Join(root, "nonexistent.mp4"), nil)
	req.Header.Set("Authorization", "Bearer "+token)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusNotFound {
		t.Errorf("status = %d, want 404", rec.Code)
	}
}
