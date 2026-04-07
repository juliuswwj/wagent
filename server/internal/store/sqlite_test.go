package store

import (
	"context"
	"fmt"
	"path/filepath"
	"testing"

	"github.com/anthropics/wagent/internal/model"
)

func newTestStore(t *testing.T) *Store {
	t.Helper()
	dbPath := filepath.Join(t.TempDir(), "test.db")
	s, err := New(dbPath)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	t.Cleanup(func() { s.Close() })
	return s
}

// --- User tests ---

func TestUpsertAndGetUser(t *testing.T) {
	s := newTestStore(t)
	ctx := context.Background()

	u := &model.User{
		ID:    "u1",
		Email: "alice@example.com",
		Name:  "Alice",
		Role:  "user",
	}
	if err := s.UpsertUser(ctx, u); err != nil {
		t.Fatalf("UpsertUser: %v", err)
	}
	if u.CreatedAt == 0 {
		t.Error("CreatedAt should be auto-set")
	}

	got, err := s.GetUser(ctx, "u1")
	if err != nil {
		t.Fatalf("GetUser: %v", err)
	}
	if got == nil {
		t.Fatal("GetUser returned nil")
	}
	if got.Email != "alice@example.com" {
		t.Errorf("Email = %q, want %q", got.Email, "alice@example.com")
	}
	if got.Name != "Alice" {
		t.Errorf("Name = %q, want %q", got.Name, "Alice")
	}
}

func TestGetUserByEmail(t *testing.T) {
	s := newTestStore(t)
	ctx := context.Background()

	s.UpsertUser(ctx, &model.User{ID: "u1", Email: "bob@example.com", Name: "Bob", Role: "admin"})

	got, err := s.GetUserByEmail(ctx, "bob@example.com")
	if err != nil {
		t.Fatalf("GetUserByEmail: %v", err)
	}
	if got == nil || got.ID != "u1" {
		t.Errorf("GetUserByEmail = %+v, want user u1", got)
	}
}

func TestGetUserByEmail_NotFound(t *testing.T) {
	s := newTestStore(t)
	ctx := context.Background()

	got, err := s.GetUserByEmail(ctx, "nobody@example.com")
	if err != nil {
		t.Fatalf("GetUserByEmail: %v", err)
	}
	if got != nil {
		t.Errorf("expected nil, got %+v", got)
	}
}

func TestUpsertUser_Update(t *testing.T) {
	s := newTestStore(t)
	ctx := context.Background()

	s.UpsertUser(ctx, &model.User{ID: "u1", Email: "a@x.com", Name: "Old", Role: "user"})
	s.UpsertUser(ctx, &model.User{ID: "u1", Email: "a@x.com", Name: "New", Role: "admin"})

	got, _ := s.GetUser(ctx, "u1")
	if got.Name != "New" {
		t.Errorf("Name = %q, want %q after upsert", got.Name, "New")
	}
}

// --- Channel tests ---

func TestCreateAndGetChannel(t *testing.T) {
	s := newTestStore(t)
	ctx := context.Background()

	s.UpsertUser(ctx, &model.User{ID: "u1", Email: "a@x.com", Name: "A", Role: "user"})

	ch := &model.Channel{
		ID:      "ch1",
		Name:    "General",
		OwnerID: "u1",
		AgentConfig: &model.AgentConfig{
			SystemPrompt: "You are a helpful assistant.",
			LLMName:      "Claude",
		},
	}
	if err := s.CreateChannel(ctx, ch); err != nil {
		t.Fatalf("CreateChannel: %v", err)
	}
	if ch.CreatedAt == 0 {
		t.Error("CreatedAt should be auto-set")
	}

	got, err := s.GetChannel(ctx, "ch1")
	if err != nil {
		t.Fatalf("GetChannel: %v", err)
	}
	if got == nil {
		t.Fatal("GetChannel returned nil")
	}
	if got.Name != "General" {
		t.Errorf("Name = %q, want %q", got.Name, "General")
	}
	if got.AgentConfig == nil {
		t.Fatal("AgentConfig is nil")
	}
	if got.AgentConfig.SystemPrompt != "You are a helpful assistant." {
		t.Errorf("SystemPrompt = %q", got.AgentConfig.SystemPrompt)
	}
	if got.AgentConfig.LLMName != "Claude" {
		t.Errorf("LLMName = %q", got.AgentConfig.LLMName)
	}
}

func TestGetChannel_NotFound(t *testing.T) {
	s := newTestStore(t)
	ctx := context.Background()

	got, err := s.GetChannel(ctx, "nonexistent")
	if err != nil {
		t.Fatalf("GetChannel: %v", err)
	}
	if got != nil {
		t.Errorf("expected nil, got %+v", got)
	}
}

func TestChannelWithNilAgentConfig(t *testing.T) {
	s := newTestStore(t)
	ctx := context.Background()

	s.UpsertUser(ctx, &model.User{ID: "u1", Email: "a@x.com", Name: "A", Role: "user"})
	s.CreateChannel(ctx, &model.Channel{ID: "ch1", Name: "NoAgent", OwnerID: "u1"})

	got, _ := s.GetChannel(ctx, "ch1")
	// AgentConfig should be nil when stored as "null"
	if got.AgentConfig != nil && got.AgentConfig.SystemPrompt != "" {
		t.Errorf("expected nil/empty AgentConfig, got %+v", got.AgentConfig)
	}
}

// --- Channel Members ---

func TestAddAndGetChannelMember(t *testing.T) {
	s := newTestStore(t)
	ctx := context.Background()

	s.UpsertUser(ctx, &model.User{ID: "u1", Email: "a@x.com", Name: "A", Role: "user"})
	s.CreateChannel(ctx, &model.Channel{ID: "ch1", Name: "Test", OwnerID: "u1"})

	if err := s.AddChannelMember(ctx, "ch1", "u1", "owner"); err != nil {
		t.Fatalf("AddChannelMember: %v", err)
	}

	cm, err := s.GetChannelMember(ctx, "ch1", "u1")
	if err != nil {
		t.Fatalf("GetChannelMember: %v", err)
	}
	if cm == nil {
		t.Fatal("GetChannelMember returned nil")
	}
	if cm.Role != "owner" {
		t.Errorf("Role = %q, want %q", cm.Role, "owner")
	}
}

func TestGetChannelMember_NotFound(t *testing.T) {
	s := newTestStore(t)
	ctx := context.Background()

	cm, err := s.GetChannelMember(ctx, "ch1", "u1")
	if err != nil {
		t.Fatalf("GetChannelMember: %v", err)
	}
	if cm != nil {
		t.Errorf("expected nil, got %+v", cm)
	}
}

func TestAddChannelMember_Duplicate(t *testing.T) {
	s := newTestStore(t)
	ctx := context.Background()

	s.UpsertUser(ctx, &model.User{ID: "u1", Email: "a@x.com", Name: "A", Role: "user"})
	s.CreateChannel(ctx, &model.Channel{ID: "ch1", Name: "Test", OwnerID: "u1"})
	s.AddChannelMember(ctx, "ch1", "u1", "owner")

	// Should not error on duplicate (INSERT OR IGNORE)
	if err := s.AddChannelMember(ctx, "ch1", "u1", "member"); err != nil {
		t.Fatalf("duplicate AddChannelMember: %v", err)
	}
}

// --- ListUserChannels ---

func TestListUserChannels(t *testing.T) {
	s := newTestStore(t)
	ctx := context.Background()

	s.UpsertUser(ctx, &model.User{ID: "u1", Email: "a@x.com", Name: "A", Role: "user"})
	s.UpsertUser(ctx, &model.User{ID: "u2", Email: "b@x.com", Name: "B", Role: "user"})

	s.CreateChannel(ctx, &model.Channel{ID: "ch1", Name: "Chan1", OwnerID: "u1", CreatedAt: 100})
	s.CreateChannel(ctx, &model.Channel{ID: "ch2", Name: "Chan2", OwnerID: "u1", CreatedAt: 200})
	s.CreateChannel(ctx, &model.Channel{ID: "ch3", Name: "Chan3", OwnerID: "u2", CreatedAt: 300})

	s.AddChannelMember(ctx, "ch1", "u1", "owner")
	s.AddChannelMember(ctx, "ch2", "u1", "owner")
	s.AddChannelMember(ctx, "ch3", "u2", "owner")
	s.AddChannelMember(ctx, "ch3", "u1", "member")

	channels, err := s.ListUserChannels(ctx, "u1")
	if err != nil {
		t.Fatalf("ListUserChannels: %v", err)
	}
	if len(channels) != 3 {
		t.Fatalf("len = %d, want 3", len(channels))
	}
	// Should be ordered by created_at DESC
	if channels[0].ID != "ch3" {
		t.Errorf("first channel = %q, want ch3 (newest)", channels[0].ID)
	}
}

func TestListUserChannels_Empty(t *testing.T) {
	s := newTestStore(t)
	ctx := context.Background()

	channels, err := s.ListUserChannels(ctx, "nobody")
	if err != nil {
		t.Fatalf("ListUserChannels: %v", err)
	}
	if len(channels) != 0 {
		t.Errorf("len = %d, want 0", len(channels))
	}
}

// --- Message tests ---

func TestSaveAndListMessages(t *testing.T) {
	s := newTestStore(t)
	ctx := context.Background()

	s.UpsertUser(ctx, &model.User{ID: "u1", Email: "a@x.com", Name: "A", Role: "user"})
	s.CreateChannel(ctx, &model.Channel{ID: "ch1", Name: "Test", OwnerID: "u1"})

	msgs := []*model.Message{
		{ID: "m1", ChannelID: "ch1", Sender: "u1", ContentType: "text", Content: "hello", CreatedAt: 100},
		{ID: "m2", ChannelID: "ch1", Sender: "agent", ContentType: "text", Content: "hi there", CreatedAt: 200},
		{ID: "m3", ChannelID: "ch1", Sender: "u1", ContentType: "image", Content: "data:image/png;base64,...", CreatedAt: 300},
	}
	for _, m := range msgs {
		if err := s.SaveMessage(ctx, m); err != nil {
			t.Fatalf("SaveMessage(%s): %v", m.ID, err)
		}
	}

	// List with default limit
	got, err := s.ListMessages(ctx, "ch1", 0, 0)
	if err != nil {
		t.Fatalf("ListMessages: %v", err)
	}
	if len(got) != 3 {
		t.Fatalf("len = %d, want 3", len(got))
	}
	// Should be ordered DESC by created_at
	if got[0].ID != "m3" {
		t.Errorf("first message = %q, want m3 (newest)", got[0].ID)
	}
}

func TestListMessages_LimitOffset(t *testing.T) {
	s := newTestStore(t)
	ctx := context.Background()

	s.UpsertUser(ctx, &model.User{ID: "u1", Email: "a@x.com", Name: "A", Role: "user"})
	s.CreateChannel(ctx, &model.Channel{ID: "ch1", Name: "Test", OwnerID: "u1"})

	for i := 0; i < 10; i++ {
		s.SaveMessage(ctx, &model.Message{
			ID: fmt.Sprintf("m%d", i), ChannelID: "ch1", Sender: "u1",
			ContentType: "text", Content: fmt.Sprintf("msg %d", i), CreatedAt: int64(i),
		})
	}

	got, err := s.ListMessages(ctx, "ch1", 3, 0)
	if err != nil {
		t.Fatalf("ListMessages: %v", err)
	}
	if len(got) != 3 {
		t.Fatalf("len = %d, want 3", len(got))
	}

	got2, err := s.ListMessages(ctx, "ch1", 3, 3)
	if err != nil {
		t.Fatalf("ListMessages offset: %v", err)
	}
	if len(got2) != 3 {
		t.Fatalf("len = %d, want 3", len(got2))
	}
	if got[0].ID == got2[0].ID {
		t.Error("offset should return different messages")
	}
}

func TestSaveMessage_AutoTimestamp(t *testing.T) {
	s := newTestStore(t)
	ctx := context.Background()

	s.UpsertUser(ctx, &model.User{ID: "u1", Email: "a@x.com", Name: "A", Role: "user"})
	s.CreateChannel(ctx, &model.Channel{ID: "ch1", Name: "Test", OwnerID: "u1"})

	m := &model.Message{ID: "m1", ChannelID: "ch1", Sender: "u1", ContentType: "text", Content: "test"}
	s.SaveMessage(ctx, m)
	if m.CreatedAt == 0 {
		t.Error("CreatedAt should be auto-set")
	}
}

// --- File Permissions ---

func TestGetFilePermissions(t *testing.T) {
	s := newTestStore(t)
	ctx := context.Background()

	s.UpsertUser(ctx, &model.User{ID: "u1", Email: "a@x.com", Name: "A", Role: "user"})

	// Insert permissions directly
	s.db.ExecContext(ctx,
		`INSERT INTO file_permissions (user_id, path_prefix, actions) VALUES (?, ?, ?)`,
		"u1", "/data/docs", `["read","write"]`,
	)
	s.db.ExecContext(ctx,
		`INSERT INTO file_permissions (user_id, path_prefix, actions) VALUES (?, ?, ?)`,
		"u1", "/data/media", `["read"]`,
	)

	perms, err := s.GetFilePermissions(ctx, "u1")
	if err != nil {
		t.Fatalf("GetFilePermissions: %v", err)
	}
	if len(perms) != 2 {
		t.Fatalf("len = %d, want 2", len(perms))
	}
	if perms[0].PathPrefix != "/data/docs" {
		t.Errorf("PathPrefix = %q", perms[0].PathPrefix)
	}
	if len(perms[0].Actions) != 2 {
		t.Errorf("Actions = %v, want [read, write]", perms[0].Actions)
	}
}

func TestGetFilePermissions_Empty(t *testing.T) {
	s := newTestStore(t)
	ctx := context.Background()

	perms, err := s.GetFilePermissions(ctx, "nobody")
	if err != nil {
		t.Fatalf("GetFilePermissions: %v", err)
	}
	if len(perms) != 0 {
		t.Errorf("len = %d, want 0", len(perms))
	}
}

// --- Migration idempotency ---

func TestMigrate_Idempotent(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "test.db")
	s1, err := New(dbPath)
	if err != nil {
		t.Fatalf("first New: %v", err)
	}
	s1.Close()

	// Opening again should not fail (CREATE IF NOT EXISTS)
	s2, err := New(dbPath)
	if err != nil {
		t.Fatalf("second New: %v", err)
	}
	s2.Close()
}
