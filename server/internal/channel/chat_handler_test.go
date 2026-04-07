package channel

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/anthropics/wagent/internal/auth"
	"github.com/anthropics/wagent/internal/config"
	"github.com/anthropics/wagent/internal/model"
	"github.com/anthropics/wagent/internal/store"
	"github.com/anthropics/wagent/internal/ws"
	"nhooyr.io/websocket"
	"nhooyr.io/websocket/wsjson"
)

type testEnv struct {
	store   *store.Store
	authSvc *auth.Service
	hub     *ws.Hub
	svc     *Service
	chat    *ChatHandler
	sync    *Sync
}

func newTestEnv(t *testing.T) *testEnv {
	t.Helper()
	dbPath := filepath.Join(t.TempDir(), "test.db")
	s, err := store.New(dbPath)
	if err != nil {
		t.Fatalf("store.New: %v", err)
	}
	t.Cleanup(func() { s.Close() })

	cfg := &config.AuthConfig{
		Google:    config.GoogleOAuthConfig{ClientID: "test", ClientSecret: "test", RedirectURL: "http://localhost/cb"},
		JWTSecret: "test-secret-key-32bytes-long!!!",
		JWTExpiry: "1h",
	}
	authSvc, _ := auth.New(cfg, s)
	hub := ws.NewHub(authSvc)
	svc := NewService(s)
	chat := NewChatHandler(s, svc, hub, nil) // nil agent runner for tests
	sync := NewSync(nil, hub, s) // nil Redis = local-only

	chat.SetOnMessage(func(channelID string, msg *model.Message) {
		sync.Publish(context.Background(), channelID, msg)
	})

	hub.RegisterHandler("chat", chat.Handle)

	// Seed users
	s.UpsertUser(context.Background(), &model.User{ID: "u1", Email: "alice@x.com", Name: "Alice", Role: "user"})
	s.UpsertUser(context.Background(), &model.User{ID: "u2", Email: "bob@x.com", Name: "Bob", Role: "user"})

	return &testEnv{store: s, authSvc: authSvc, hub: hub, svc: svc, chat: chat, sync: sync}
}

func (e *testEnv) connectWS(t *testing.T, server *httptest.Server, userID string) (*websocket.Conn, context.CancelFunc) {
	t.Helper()

	user := &model.User{ID: userID, Email: userID + "@x.com", Name: userID, Role: "user"}
	token, _ := e.authSvc.SignJWT(user)
	wsURL := "ws" + strings.TrimPrefix(server.URL, "http") + "?token=" + token

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	conn, _, err := websocket.Dial(ctx, wsURL, nil)
	if err != nil {
		cancel()
		t.Fatalf("Dial: %v", err)
	}
	return conn, cancel
}

func TestChatHandler_SendAndReceive(t *testing.T) {
	env := newTestEnv(t)

	// Create channel with u1 as owner
	ch, _ := env.svc.Create(context.Background(), "u1", &CreateInput{Name: "Test"})

	server := httptest.NewServer(http.HandlerFunc(env.hub.ServeHTTP))
	defer server.Close()

	conn, cancel := env.connectWS(t, server, "u1")
	defer cancel()
	defer conn.Close(websocket.StatusNormalClosure, "")

	// Send a chat message
	payload, _ := json.Marshal(ws.ChatSendPayload{ContentType: "text", Content: "hello world"})
	sendMsg := ws.Message{
		ID:        "m1",
		Type:      "chat",
		Action:    "send",
		ChannelID: ch.ID,
		Payload:   payload,
		Ts:        time.Now().Unix(),
	}

	ctx := context.Background()
	if err := wsjson.Write(ctx, conn, sendMsg); err != nil {
		t.Fatalf("Write: %v", err)
	}

	// Should receive the reply (ACK)
	var reply ws.Message
	if err := wsjson.Read(ctx, conn, &reply); err != nil {
		t.Fatalf("Read: %v", err)
	}
	if reply.Type != "chat" || reply.Action != "reply" {
		t.Errorf("reply type=%q action=%q", reply.Type, reply.Action)
	}
	if reply.ChannelID != ch.ID {
		t.Errorf("reply channel_id = %q, want %q", reply.ChannelID, ch.ID)
	}

	var replyPayload ws.ChatReplyPayload
	json.Unmarshal(reply.Payload, &replyPayload)
	if replyPayload.Content != "hello world" {
		t.Errorf("content = %q", replyPayload.Content)
	}
	if replyPayload.Sender != "u1" {
		t.Errorf("sender = %q", replyPayload.Sender)
	}

	// Verify persisted in DB
	msgs, _ := env.store.ListMessages(context.Background(), ch.ID, 10, 0)
	if len(msgs) != 1 {
		t.Fatalf("persisted messages = %d, want 1", len(msgs))
	}
	if msgs[0].Content != "hello world" {
		t.Errorf("persisted content = %q", msgs[0].Content)
	}
}

func TestChatHandler_History(t *testing.T) {
	env := newTestEnv(t)
	ctx := context.Background()

	ch, _ := env.svc.Create(ctx, "u1", &CreateInput{Name: "Test"})

	// Seed messages
	for i := 0; i < 5; i++ {
		env.store.SaveMessage(ctx, &model.Message{
			ID: "msg-" + string(rune('a'+i)), ChannelID: ch.ID,
			Sender: "u1", ContentType: "text", Content: "msg " + string(rune('a'+i)),
			CreatedAt: int64(100 + i),
		})
	}

	server := httptest.NewServer(http.HandlerFunc(env.hub.ServeHTTP))
	defer server.Close()

	conn, cancel := env.connectWS(t, server, "u1")
	defer cancel()
	defer conn.Close(websocket.StatusNormalClosure, "")

	// Request history
	histPayload, _ := json.Marshal(ws.ChatHistoryRequest{Limit: 3, Offset: 0})
	histMsg := ws.Message{
		ID:        "h1",
		Type:      "chat",
		Action:    "history",
		ChannelID: ch.ID,
		Payload:   histPayload,
		Ts:        time.Now().Unix(),
	}
	wsjson.Write(ctx, conn, histMsg)

	var reply ws.Message
	wsjson.Read(ctx, conn, &reply)

	if reply.Action != "history" {
		t.Errorf("action = %q, want history", reply.Action)
	}

	var histReply ws.ChatHistoryPayload
	json.Unmarshal(reply.Payload, &histReply)
	if histReply.Total != 3 {
		t.Errorf("total = %d, want 3", histReply.Total)
	}
}

func TestChatHandler_NonMemberCannotSend(t *testing.T) {
	env := newTestEnv(t)
	ctx := context.Background()

	ch, _ := env.svc.Create(ctx, "u1", &CreateInput{Name: "Private"})

	server := httptest.NewServer(http.HandlerFunc(env.hub.ServeHTTP))
	defer server.Close()

	// Connect as u2 (not a member)
	conn, cancel := env.connectWS(t, server, "u2")
	defer cancel()
	defer conn.Close(websocket.StatusNormalClosure, "")

	payload, _ := json.Marshal(ws.ChatSendPayload{ContentType: "text", Content: "hi"})
	sendMsg := ws.Message{
		ID: "m1", Type: "chat", Action: "send", ChannelID: ch.ID,
		Payload: payload, Ts: time.Now().Unix(),
	}
	wsjson.Write(ctx, conn, sendMsg)

	// Should receive error
	var reply ws.Message
	wsjson.Read(ctx, conn, &reply)
	if reply.Type != "system" || reply.Action != "error" {
		t.Errorf("expected system/error, got %q/%q", reply.Type, reply.Action)
	}
}

func TestChatHandler_ViewerCannotSend(t *testing.T) {
	env := newTestEnv(t)
	ctx := context.Background()

	ch, _ := env.svc.Create(ctx, "u1", &CreateInput{Name: "Test"})
	env.svc.AddMember(ctx, "u1", ch.ID, "u2", "viewer")

	server := httptest.NewServer(http.HandlerFunc(env.hub.ServeHTTP))
	defer server.Close()

	conn, cancel := env.connectWS(t, server, "u2")
	defer cancel()
	defer conn.Close(websocket.StatusNormalClosure, "")

	payload, _ := json.Marshal(ws.ChatSendPayload{ContentType: "text", Content: "hi"})
	sendMsg := ws.Message{
		ID: "m1", Type: "chat", Action: "send", ChannelID: ch.ID,
		Payload: payload, Ts: time.Now().Unix(),
	}
	wsjson.Write(ctx, conn, sendMsg)

	var reply ws.Message
	wsjson.Read(ctx, conn, &reply)
	if reply.Type != "system" || reply.Action != "error" {
		t.Errorf("viewer should get error, got %q/%q", reply.Type, reply.Action)
	}
}

func TestChatHandler_EmptyContent(t *testing.T) {
	env := newTestEnv(t)
	ctx := context.Background()

	ch, _ := env.svc.Create(ctx, "u1", &CreateInput{Name: "Test"})

	server := httptest.NewServer(http.HandlerFunc(env.hub.ServeHTTP))
	defer server.Close()

	conn, cancel := env.connectWS(t, server, "u1")
	defer cancel()
	defer conn.Close(websocket.StatusNormalClosure, "")

	payload, _ := json.Marshal(ws.ChatSendPayload{ContentType: "text", Content: ""})
	sendMsg := ws.Message{
		ID: "m1", Type: "chat", Action: "send", ChannelID: ch.ID,
		Payload: payload, Ts: time.Now().Unix(),
	}
	wsjson.Write(ctx, conn, sendMsg)

	var reply ws.Message
	wsjson.Read(ctx, conn, &reply)
	if reply.Type != "system" || reply.Action != "error" {
		t.Errorf("empty content should get error, got %q/%q", reply.Type, reply.Action)
	}
}

func TestChatHandler_MissingChannelID(t *testing.T) {
	env := newTestEnv(t)

	server := httptest.NewServer(http.HandlerFunc(env.hub.ServeHTTP))
	defer server.Close()

	conn, cancel := env.connectWS(t, server, "u1")
	defer cancel()
	defer conn.Close(websocket.StatusNormalClosure, "")

	payload, _ := json.Marshal(ws.ChatSendPayload{ContentType: "text", Content: "hi"})
	sendMsg := ws.Message{
		ID: "m1", Type: "chat", Action: "send",
		Payload: payload, Ts: time.Now().Unix(),
	}
	ctx := context.Background()
	wsjson.Write(ctx, conn, sendMsg)

	var reply ws.Message
	wsjson.Read(ctx, conn, &reply)
	if reply.Type != "system" || reply.Action != "error" {
		t.Errorf("missing channel_id should get error, got %q/%q", reply.Type, reply.Action)
	}
}

func TestChatHandler_UnknownAction(t *testing.T) {
	env := newTestEnv(t)

	server := httptest.NewServer(http.HandlerFunc(env.hub.ServeHTTP))
	defer server.Close()

	conn, cancel := env.connectWS(t, server, "u1")
	defer cancel()
	defer conn.Close(websocket.StatusNormalClosure, "")

	msg := ws.Message{ID: "m1", Type: "chat", Action: "unknown", Ts: time.Now().Unix()}
	ctx := context.Background()
	wsjson.Write(ctx, conn, msg)

	var reply ws.Message
	wsjson.Read(ctx, conn, &reply)
	if reply.Type != "system" || reply.Action != "error" {
		t.Errorf("unknown action should get error, got %q/%q", reply.Type, reply.Action)
	}
}

func TestMultiDevice_Sync(t *testing.T) {
	env := newTestEnv(t)
	ctx := context.Background()

	ch, _ := env.svc.Create(ctx, "u1", &CreateInput{Name: "Shared"})
	env.svc.AddMember(ctx, "u1", ch.ID, "u2", "member")

	server := httptest.NewServer(http.HandlerFunc(env.hub.ServeHTTP))
	defer server.Close()

	// Connect both users
	conn1, cancel1 := env.connectWS(t, server, "u1")
	defer cancel1()
	defer conn1.Close(websocket.StatusNormalClosure, "")

	conn2, cancel2 := env.connectWS(t, server, "u2")
	defer cancel2()
	defer conn2.Close(websocket.StatusNormalClosure, "")

	// u1 sends a message
	payload, _ := json.Marshal(ws.ChatSendPayload{ContentType: "text", Content: "hello u2"})
	sendMsg := ws.Message{
		ID: "m1", Type: "chat", Action: "send", ChannelID: ch.ID,
		Payload: payload, Ts: time.Now().Unix(),
	}
	wsjson.Write(ctx, conn1, sendMsg)

	// u1 receives ACK
	var ack ws.Message
	wsjson.Read(ctx, conn1, &ack)
	if ack.Type != "chat" || ack.Action != "reply" {
		t.Errorf("u1 should get ACK, got %q/%q", ack.Type, ack.Action)
	}

	// u2 should receive the broadcast (via local sync since no Redis)
	var broadcast ws.Message
	readCtx, readCancel := context.WithTimeout(ctx, 2*time.Second)
	defer readCancel()
	if err := wsjson.Read(readCtx, conn2, &broadcast); err != nil {
		t.Fatalf("u2 did not receive broadcast: %v", err)
	}
	if broadcast.Type != "chat" || broadcast.Action != "reply" {
		t.Errorf("u2 broadcast type=%q action=%q", broadcast.Type, broadcast.Action)
	}
	var bp ws.ChatReplyPayload
	json.Unmarshal(broadcast.Payload, &bp)
	if bp.Content != "hello u2" {
		t.Errorf("broadcast content = %q", bp.Content)
	}
	if bp.Sender != "u1" {
		t.Errorf("broadcast sender = %q", bp.Sender)
	}
}
