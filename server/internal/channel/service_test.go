package channel

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/anthropics/wagent/internal/model"
	"github.com/anthropics/wagent/internal/store"
)

func newTestService(t *testing.T) (*Service, *store.Store) {
	t.Helper()
	dbPath := filepath.Join(t.TempDir(), "test.db")
	s, err := store.New(dbPath)
	if err != nil {
		t.Fatalf("store.New: %v", err)
	}
	t.Cleanup(func() { s.Close() })

	// Seed a user
	s.UpsertUser(context.Background(), &model.User{ID: "u1", Email: "alice@x.com", Name: "Alice", Role: "user"})
	s.UpsertUser(context.Background(), &model.User{ID: "u2", Email: "bob@x.com", Name: "Bob", Role: "user"})

	return NewService(s), s
}

func TestCreate_Success(t *testing.T) {
	svc, _ := newTestService(t)
	ctx := context.Background()

	ch, err := svc.Create(ctx, "u1", &CreateInput{
		Name: "General",
		AgentConfig: &model.AgentConfig{
			SystemPrompt: "You are helpful.",
			LLMName:      "Claude",
		},
	})
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	if ch.ID == "" {
		t.Error("channel ID should be set")
	}
	if ch.Name != "General" {
		t.Errorf("Name = %q", ch.Name)
	}
	if ch.OwnerID != "u1" {
		t.Errorf("OwnerID = %q", ch.OwnerID)
	}
	if ch.AgentConfig == nil || ch.AgentConfig.SystemPrompt != "You are helpful." {
		t.Errorf("AgentConfig = %+v", ch.AgentConfig)
	}
}

func TestCreate_EmptyName(t *testing.T) {
	svc, _ := newTestService(t)
	ctx := context.Background()

	_, err := svc.Create(ctx, "u1", &CreateInput{Name: ""})
	if err == nil {
		t.Fatal("expected error for empty name")
	}
}

func TestCreate_OwnerAutoMember(t *testing.T) {
	svc, s := newTestService(t)
	ctx := context.Background()

	ch, _ := svc.Create(ctx, "u1", &CreateInput{Name: "Test"})

	member, err := s.GetChannelMember(ctx, ch.ID, "u1")
	if err != nil {
		t.Fatalf("GetChannelMember: %v", err)
	}
	if member == nil {
		t.Fatal("owner should be auto-added as member")
	}
	if member.Role != "owner" {
		t.Errorf("Role = %q, want owner", member.Role)
	}
}

func TestGet_AsMember(t *testing.T) {
	svc, _ := newTestService(t)
	ctx := context.Background()

	ch, _ := svc.Create(ctx, "u1", &CreateInput{Name: "Test"})

	got, err := svc.Get(ctx, "u1", ch.ID)
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	if got == nil || got.ID != ch.ID {
		t.Errorf("Get returned %+v", got)
	}
}

func TestGet_AccessDenied(t *testing.T) {
	svc, _ := newTestService(t)
	ctx := context.Background()

	ch, _ := svc.Create(ctx, "u1", &CreateInput{Name: "Private"})

	_, err := svc.Get(ctx, "u2", ch.ID)
	if err == nil {
		t.Fatal("expected access denied for non-member")
	}
}

func TestList(t *testing.T) {
	svc, _ := newTestService(t)
	ctx := context.Background()

	svc.Create(ctx, "u1", &CreateInput{Name: "Chan1"})
	svc.Create(ctx, "u1", &CreateInput{Name: "Chan2"})
	svc.Create(ctx, "u2", &CreateInput{Name: "Chan3"})

	channels, err := svc.List(ctx, "u1")
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	if len(channels) != 2 {
		t.Errorf("len = %d, want 2", len(channels))
	}
}

func TestList_Empty(t *testing.T) {
	svc, _ := newTestService(t)
	ctx := context.Background()

	channels, err := svc.List(ctx, "u1")
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	if len(channels) != 0 {
		t.Errorf("len = %d, want 0", len(channels))
	}
}

func TestAddMember_AsOwner(t *testing.T) {
	svc, s := newTestService(t)
	ctx := context.Background()

	ch, _ := svc.Create(ctx, "u1", &CreateInput{Name: "Test"})

	err := svc.AddMember(ctx, "u1", ch.ID, "u2", "member")
	if err != nil {
		t.Fatalf("AddMember: %v", err)
	}

	member, _ := s.GetChannelMember(ctx, ch.ID, "u2")
	if member == nil {
		t.Fatal("u2 should be a member")
	}
	if member.Role != "member" {
		t.Errorf("Role = %q", member.Role)
	}
}

func TestAddMember_AsNonOwner(t *testing.T) {
	svc, _ := newTestService(t)
	ctx := context.Background()

	ch, _ := svc.Create(ctx, "u1", &CreateInput{Name: "Test"})
	svc.AddMember(ctx, "u1", ch.ID, "u2", "member")

	// u2 (member, not owner) tries to add someone — should fail
	err := svc.AddMember(ctx, "u2", ch.ID, "u1", "member")
	if err == nil {
		t.Fatal("expected error for non-owner adding member")
	}
}

func TestAddMember_DefaultRole(t *testing.T) {
	svc, s := newTestService(t)
	ctx := context.Background()

	ch, _ := svc.Create(ctx, "u1", &CreateInput{Name: "Test"})

	svc.AddMember(ctx, "u1", ch.ID, "u2", "")

	member, _ := s.GetChannelMember(ctx, ch.ID, "u2")
	if member == nil || member.Role != "member" {
		t.Errorf("default role should be 'member', got %+v", member)
	}
}

func TestGetMember(t *testing.T) {
	svc, _ := newTestService(t)
	ctx := context.Background()

	ch, _ := svc.Create(ctx, "u1", &CreateInput{Name: "Test"})

	member, err := svc.GetMember(ctx, ch.ID, "u1")
	if err != nil {
		t.Fatalf("GetMember: %v", err)
	}
	if member == nil || member.Role != "owner" {
		t.Errorf("member = %+v", member)
	}

	// Non-member
	member, err = svc.GetMember(ctx, ch.ID, "u2")
	if err != nil {
		t.Fatalf("GetMember: %v", err)
	}
	if member != nil {
		t.Errorf("expected nil for non-member, got %+v", member)
	}
}
