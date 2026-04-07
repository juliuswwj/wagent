package channel

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/anthropics/wagent/internal/model"
	"github.com/anthropics/wagent/internal/store"
	"github.com/google/uuid"
)

// Service manages channel lifecycle and membership.
type Service struct {
	store *store.Store
}

// NewService creates a channel service.
func NewService(s *store.Store) *Service {
	return &Service{store: s}
}

// CreateInput holds parameters for creating a channel.
type CreateInput struct {
	Name         string            `json:"name"`
	AgentConfig  *model.AgentConfig `json:"agent_config,omitempty"`
}

// Create creates a new channel and adds the creator as owner.
func (s *Service) Create(ctx context.Context, ownerID string, input *CreateInput) (*model.Channel, error) {
	if input.Name == "" {
		return nil, fmt.Errorf("channel name is required")
	}

	ch := &model.Channel{
		ID:          uuid.New().String(),
		Name:        input.Name,
		AgentConfig: input.AgentConfig,
		OwnerID:     ownerID,
	}
	if err := s.store.CreateChannel(ctx, ch); err != nil {
		return nil, fmt.Errorf("create channel: %w", err)
	}
	if err := s.store.AddChannelMember(ctx, ch.ID, ownerID, "owner"); err != nil {
		return nil, fmt.Errorf("add owner member: %w", err)
	}
	return ch, nil
}

// Get returns a channel by ID, checking that the user is a member.
func (s *Service) Get(ctx context.Context, userID, channelID string) (*model.Channel, error) {
	member, err := s.store.GetChannelMember(ctx, channelID, userID)
	if err != nil {
		return nil, err
	}
	if member == nil {
		return nil, fmt.Errorf("access denied")
	}
	return s.store.GetChannel(ctx, channelID)
}

// List returns all channels the user belongs to.
func (s *Service) List(ctx context.Context, userID string) ([]*model.Channel, error) {
	return s.store.ListUserChannels(ctx, userID)
}

// AddMember adds a user to a channel. Only the channel owner can add members.
func (s *Service) AddMember(ctx context.Context, requesterID, channelID, userID, role string) error {
	member, err := s.store.GetChannelMember(ctx, channelID, requesterID)
	if err != nil {
		return err
	}
	if member == nil || member.Role != "owner" {
		return fmt.Errorf("only channel owner can add members")
	}
	if role == "" {
		role = "member"
	}
	return s.store.AddChannelMember(ctx, channelID, userID, role)
}

// GetMember returns the membership info for a user in a channel.
func (s *Service) GetMember(ctx context.Context, channelID, userID string) (*model.ChannelMember, error) {
	return s.store.GetChannelMember(ctx, channelID, userID)
}

// ChannelEvent represents a channel lifecycle event for sync broadcast.
type ChannelEvent struct {
	Type    string         `json:"type"`    // created, updated, deleted, member_added
	Channel *model.Channel `json:"channel,omitempty"`
	UserID  string         `json:"user_id,omitempty"`
}

// MarshalEvent serializes a channel event for Redis pubsub.
func MarshalEvent(evt *ChannelEvent) ([]byte, error) {
	return json.Marshal(evt)
}

// UnmarshalEvent deserializes a channel event.
func UnmarshalEvent(data []byte) (*ChannelEvent, error) {
	var evt ChannelEvent
	err := json.Unmarshal(data, &evt)
	return &evt, err
}
