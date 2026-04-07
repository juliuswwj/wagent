package ws

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/anthropics/wagent/internal/config"
	"github.com/anthropics/wagent/internal/auth"
	"github.com/anthropics/wagent/internal/model"
	"github.com/anthropics/wagent/internal/store"
	"nhooyr.io/websocket"
	"nhooyr.io/websocket/wsjson"
)

func newTestHub(t *testing.T) (*Hub, *auth.Service) {
	t.Helper()
	dbPath := filepath.Join(t.TempDir(), "test.db")
	s, err := store.New(dbPath)
	if err != nil {
		t.Fatalf("store.New: %v", err)
	}
	t.Cleanup(func() { s.Close() })

	cfg := &config.AuthConfig{
		Google: config.GoogleOAuthConfig{
			ClientID:     "test",
			ClientSecret: "test",
			RedirectURL:  "http://localhost/callback",
		},
		JWTSecret: "test-secret-key-32bytes-long!!!",
		JWTExpiry: "1h",
	}
	authSvc, _ := auth.New(cfg, s)
	hub := NewHub(authSvc)
	return hub, authSvc
}

func TestHub_RegisterHandler(t *testing.T) {
	hub, _ := newTestHub(t)

	hub.RegisterHandler("test", func(c *Client, msg *Message) error {
		return nil
	})

	if _, ok := hub.handlers["test"]; !ok {
		t.Error("handler not registered")
	}
}

func TestHub_RegisterUnregister(t *testing.T) {
	hub, _ := newTestHub(t)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	client := &Client{
		ID:     "c1",
		UserID: "u1",
		User:   &model.User{ID: "u1", Email: "a@x.com"},
		hub:    hub,
		send:   make(chan *Message, 256),
		ctx:    ctx,
		cancel: cancel,
	}

	hub.register(client)

	hub.mu.RLock()
	if _, ok := hub.clients["c1"]; !ok {
		t.Error("client not in clients map")
	}
	if _, ok := hub.users["u1"]["c1"]; !ok {
		t.Error("client not in users map")
	}
	hub.mu.RUnlock()

	hub.unregister(client)

	hub.mu.RLock()
	if _, ok := hub.clients["c1"]; ok {
		t.Error("client still in clients map after unregister")
	}
	if _, ok := hub.users["u1"]; ok {
		t.Error("user map not cleaned up")
	}
	hub.mu.RUnlock()
}

func TestHub_MultipleClientsPerUser(t *testing.T) {
	hub, _ := newTestHub(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	c1 := &Client{ID: "c1", UserID: "u1", User: &model.User{ID: "u1", Email: "a@x.com"}, hub: hub, send: make(chan *Message, 256), ctx: ctx, cancel: cancel}
	c2 := &Client{ID: "c2", UserID: "u1", User: &model.User{ID: "u1", Email: "a@x.com"}, hub: hub, send: make(chan *Message, 256), ctx: ctx, cancel: cancel}

	hub.register(c1)
	hub.register(c2)

	hub.mu.RLock()
	if len(hub.users["u1"]) != 2 {
		t.Errorf("user clients = %d, want 2", len(hub.users["u1"]))
	}
	hub.mu.RUnlock()

	// Unregister one, the other should remain
	hub.unregister(c1)
	hub.mu.RLock()
	if len(hub.users["u1"]) != 1 {
		t.Errorf("user clients after unregister = %d, want 1", len(hub.users["u1"]))
	}
	hub.mu.RUnlock()
}

func TestHub_SendToUser(t *testing.T) {
	hub, _ := newTestHub(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	c1 := &Client{ID: "c1", UserID: "u1", User: &model.User{ID: "u1", Email: "a@x.com"}, hub: hub, send: make(chan *Message, 256), ctx: ctx, cancel: cancel}
	c2 := &Client{ID: "c2", UserID: "u1", User: &model.User{ID: "u1", Email: "a@x.com"}, hub: hub, send: make(chan *Message, 256), ctx: ctx, cancel: cancel}

	hub.register(c1)
	hub.register(c2)

	msg := &Message{ID: "m1", Type: "chat", Action: "reply", Ts: time.Now().Unix()}
	hub.SendToUser("u1", msg)

	// Both clients should receive the message
	select {
	case got := <-c1.send:
		if got.ID != "m1" {
			t.Errorf("c1 got ID = %q", got.ID)
		}
	case <-time.After(100 * time.Millisecond):
		t.Error("c1 did not receive message")
	}

	select {
	case got := <-c2.send:
		if got.ID != "m1" {
			t.Errorf("c2 got ID = %q", got.ID)
		}
	case <-time.After(100 * time.Millisecond):
		t.Error("c2 did not receive message")
	}
}

func TestHub_SendToClient(t *testing.T) {
	hub, _ := newTestHub(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	c1 := &Client{ID: "c1", UserID: "u1", User: &model.User{ID: "u1", Email: "a@x.com"}, hub: hub, send: make(chan *Message, 256), ctx: ctx, cancel: cancel}
	c2 := &Client{ID: "c2", UserID: "u2", User: &model.User{ID: "u2", Email: "b@x.com"}, hub: hub, send: make(chan *Message, 256), ctx: ctx, cancel: cancel}

	hub.register(c1)
	hub.register(c2)

	msg := &Message{ID: "m1", Type: "system", Ts: time.Now().Unix()}
	hub.SendToClient("c1", msg)

	select {
	case got := <-c1.send:
		if got.ID != "m1" {
			t.Errorf("got ID = %q", got.ID)
		}
	case <-time.After(100 * time.Millisecond):
		t.Error("c1 did not receive message")
	}

	// c2 should NOT receive
	select {
	case <-c2.send:
		t.Error("c2 should not receive message")
	case <-time.After(50 * time.Millisecond):
		// ok
	}
}

func TestHub_SendToClient_NotFound(t *testing.T) {
	hub, _ := newTestHub(t)
	// Should not panic
	hub.SendToClient("nonexistent", &Message{ID: "m1"})
}

func TestHub_SendToUser_NotFound(t *testing.T) {
	hub, _ := newTestHub(t)
	// Should not panic
	hub.SendToUser("nonexistent", &Message{ID: "m1"})
}

func TestClient_Send(t *testing.T) {
	hub, _ := newTestHub(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	c := &Client{ID: "c1", UserID: "u1", User: &model.User{ID: "u1"}, hub: hub, send: make(chan *Message, 256), ctx: ctx, cancel: cancel}

	msg := &Message{ID: "m1", Type: "test"}
	c.Send(msg)

	select {
	case got := <-c.send:
		if got.ID != "m1" {
			t.Errorf("got ID = %q", got.ID)
		}
	case <-time.After(100 * time.Millisecond):
		t.Error("did not receive message")
	}
}

func TestClient_Send_FullBuffer(t *testing.T) {
	hub, _ := newTestHub(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	c := &Client{ID: "c1", UserID: "u1", User: &model.User{ID: "u1"}, hub: hub, send: make(chan *Message, 1), ctx: ctx, cancel: cancel}

	// Fill the buffer
	c.Send(&Message{ID: "m1"})
	// This should not block (drop silently)
	c.Send(&Message{ID: "m2"})

	got := <-c.send
	if got.ID != "m1" {
		t.Errorf("got ID = %q, want m1", got.ID)
	}
}

// --- Integration test with real WebSocket ---

func TestHub_WebSocket_Integration(t *testing.T) {
	hub, authSvc := newTestHub(t)

	// Register a chat handler that echoes back
	hub.RegisterHandler("chat", func(c *Client, msg *Message) error {
		reply := &Message{
			ID:        msg.ID + "-reply",
			Type:      "chat",
			Action:    "reply",
			ChannelID: msg.ChannelID,
			Payload:   msg.Payload,
			Ts:        time.Now().Unix(),
		}
		c.Send(reply)
		return nil
	})

	server := httptest.NewServer(http.HandlerFunc(hub.ServeHTTP))
	defer server.Close()

	user := &model.User{ID: "u1", Email: "test@x.com", Name: "Test", Role: "user"}
	token, _ := authSvc.SignJWT(user)

	wsURL := "ws" + strings.TrimPrefix(server.URL, "http") + "?token=" + token

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	conn, _, err := websocket.Dial(ctx, wsURL, nil)
	if err != nil {
		t.Fatalf("Dial: %v", err)
	}
	defer conn.Close(websocket.StatusNormalClosure, "")

	// Send a chat message
	payload, _ := json.Marshal(ChatSendPayload{ContentType: "text", Content: "hello"})
	sendMsg := Message{
		ID:        "msg-001",
		Type:      "chat",
		Action:    "send",
		ChannelID: "ch1",
		Payload:   payload,
		Ts:        time.Now().Unix(),
	}
	if err := wsjson.Write(ctx, conn, sendMsg); err != nil {
		t.Fatalf("Write: %v", err)
	}

	// Read reply
	var reply Message
	if err := wsjson.Read(ctx, conn, &reply); err != nil {
		t.Fatalf("Read: %v", err)
	}
	if reply.ID != "msg-001-reply" {
		t.Errorf("reply.ID = %q, want msg-001-reply", reply.ID)
	}
	if reply.Type != "chat" {
		t.Errorf("reply.Type = %q", reply.Type)
	}
	if reply.Action != "reply" {
		t.Errorf("reply.Action = %q", reply.Action)
	}
}

func TestHub_WebSocket_NoToken(t *testing.T) {
	hub, _ := newTestHub(t)

	server := httptest.NewServer(http.HandlerFunc(hub.ServeHTTP))
	defer server.Close()

	// Try connecting without token — should get HTTP 401
	resp, err := http.Get(server.URL)
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized {
		t.Errorf("status = %d, want 401", resp.StatusCode)
	}
}

func TestHub_WebSocket_InvalidToken(t *testing.T) {
	hub, _ := newTestHub(t)

	server := httptest.NewServer(http.HandlerFunc(hub.ServeHTTP))
	defer server.Close()

	resp, err := http.Get(server.URL + "?token=bad-token")
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized {
		t.Errorf("status = %d, want 401", resp.StatusCode)
	}
}

func TestHub_WebSocket_UnknownMessageType(t *testing.T) {
	hub, authSvc := newTestHub(t)

	server := httptest.NewServer(http.HandlerFunc(hub.ServeHTTP))
	defer server.Close()

	user := &model.User{ID: "u1", Email: "test@x.com", Name: "Test", Role: "user"}
	token, _ := authSvc.SignJWT(user)

	wsURL := "ws" + strings.TrimPrefix(server.URL, "http") + "?token=" + token

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	conn, _, err := websocket.Dial(ctx, wsURL, nil)
	if err != nil {
		t.Fatalf("Dial: %v", err)
	}
	defer conn.Close(websocket.StatusNormalClosure, "")

	// Send unknown type
	msg := Message{ID: "m1", Type: "unknown", Ts: time.Now().Unix()}
	wsjson.Write(ctx, conn, msg)

	// Should receive error
	var reply Message
	if err := wsjson.Read(ctx, conn, &reply); err != nil {
		t.Fatalf("Read: %v", err)
	}
	if reply.Type != "system" || reply.Action != "error" {
		t.Errorf("reply = type:%q action:%q, want system/error", reply.Type, reply.Action)
	}

	var errPayload SystemErrorPayload
	json.Unmarshal(reply.Payload, &errPayload)
	if errPayload.Code != 400 {
		t.Errorf("error code = %d, want 400", errPayload.Code)
	}
}
