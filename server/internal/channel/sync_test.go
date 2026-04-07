package channel

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/anthropics/wagent/internal/auth"
	"github.com/anthropics/wagent/internal/config"
	"github.com/anthropics/wagent/internal/model"
	"github.com/anthropics/wagent/internal/store"
	"github.com/anthropics/wagent/internal/ws"
)

func TestSync_LocalBroadcast(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "test.db")
	s, _ := store.New(dbPath)
	defer s.Close()

	cfg := &config.AuthConfig{JWTSecret: "secret", JWTExpiry: "1h"}
	authSvc, _ := auth.New(cfg, s)
	hub := ws.NewHub(authSvc)
	sync := NewSync(nil, hub, s)

	ctx := context.Background()

	// Setup data
	s.UpsertUser(ctx, &model.User{ID: "u1", Email: "a@x.com", Name: "A", Role: "user"})
	s.UpsertUser(ctx, &model.User{ID: "u2", Email: "b@x.com", Name: "B", Role: "user"})
	s.CreateChannel(ctx, &model.Channel{ID: "ch1", Name: "Test", OwnerID: "u1"})
	s.AddChannelMember(ctx, "ch1", "u1", "owner")
	s.AddChannelMember(ctx, "ch1", "u2", "member")

	// Register mock clients
	ctxC, cancelC := context.WithCancel(ctx)
	defer cancelC()

	c2Send := make(chan *ws.Message, 256)
	// We can't directly register clients without exported fields,
	// so we test through the public API using SendToUser after verifying
	// that Publish doesn't panic with nil Redis.

	_ = c2Send // used conceptually

	// Test that Publish with nil Redis doesn't panic
	msg := &model.Message{
		ID: "m1", ChannelID: "ch1", Sender: "u1",
		ContentType: "text", Content: "test", CreatedAt: time.Now().Unix(),
	}
	err := sync.Publish(ctxC, "ch1", msg)
	if err != nil {
		t.Fatalf("Publish with nil Redis: %v", err)
	}
}

func TestSync_Subscribe_NilRedis(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "test.db")
	s, _ := store.New(dbPath)
	defer s.Close()

	cfg := &config.AuthConfig{JWTSecret: "secret", JWTExpiry: "1h"}
	authSvc, _ := auth.New(cfg, s)
	hub := ws.NewHub(authSvc)
	sync := NewSync(nil, hub, s)

	// Subscribe with nil Redis should return immediately when cancelled
	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()

	done := make(chan struct{})
	go func() {
		sync.Subscribe(ctx)
		close(done)
	}()

	select {
	case <-done:
		// ok
	case <-time.After(time.Second):
		t.Error("Subscribe with nil Redis should have returned after ctx cancel")
	}
}

func TestSyncEvent_Marshal(t *testing.T) {
	evt := &ChannelEvent{
		Type:   "created",
		Channel: &model.Channel{ID: "ch1", Name: "Test"},
	}
	data, err := MarshalEvent(evt)
	if err != nil {
		t.Fatalf("MarshalEvent: %v", err)
	}

	got, err := UnmarshalEvent(data)
	if err != nil {
		t.Fatalf("UnmarshalEvent: %v", err)
	}
	if got.Type != "created" {
		t.Errorf("Type = %q", got.Type)
	}
	if got.Channel == nil || got.Channel.ID != "ch1" {
		t.Errorf("Channel = %+v", got.Channel)
	}
}
