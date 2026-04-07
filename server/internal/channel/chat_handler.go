package channel

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/anthropics/wagent/internal/agent"
	"github.com/anthropics/wagent/internal/model"
	"github.com/anthropics/wagent/internal/store"
	"github.com/anthropics/wagent/internal/ws"
	"github.com/google/uuid"
)

// ChatHandler processes WebSocket chat messages.
type ChatHandler struct {
	store       *store.Store
	service     *Service
	hub         *ws.Hub
	agentRunner *agent.Runner
	onMsg       func(channelID string, msg *model.Message) // hook for sync broadcast
}

// NewChatHandler creates a chat message handler.
func NewChatHandler(s *store.Store, svc *Service, hub *ws.Hub, runner *agent.Runner) *ChatHandler {
	return &ChatHandler{
		store:       s,
		service:     svc,
		hub:         hub,
		agentRunner: runner,
	}
}

// SetOnMessage sets a callback invoked when a new message is saved.
func (h *ChatHandler) SetOnMessage(fn func(channelID string, msg *model.Message)) {
	h.onMsg = fn
}

// Handle processes incoming chat-type WebSocket messages.
func (h *ChatHandler) Handle(client *ws.Client, msg *ws.Message) error {
	switch msg.Action {
	case "send":
		return h.handleSend(client, msg)
	case "history":
		return h.handleHistory(client, msg)
	default:
		return fmt.Errorf("unknown chat action: %s", msg.Action)
	}
}

func (h *ChatHandler) handleSend(client *ws.Client, msg *ws.Message) error {
	if msg.ChannelID == "" {
		return fmt.Errorf("channel_id is required")
	}

	// Check membership
	member, err := h.store.GetChannelMember(client.Ctx(), msg.ChannelID, client.UserID)
	if err != nil {
		return err
	}
	if member == nil {
		return fmt.Errorf("not a member of channel %s", msg.ChannelID)
	}
	if member.Role == "viewer" {
		return fmt.Errorf("viewers cannot send messages")
	}

	// Parse payload
	var payload ws.ChatSendPayload
	if err := json.Unmarshal(msg.Payload, &payload); err != nil {
		return fmt.Errorf("invalid chat payload: %w", err)
	}
	if payload.Content == "" {
		return fmt.Errorf("content is required")
	}
	if payload.ContentType == "" {
		payload.ContentType = "text"
	}

	// Persist user message
	dbMsg := &model.Message{
		ID:          uuid.New().String(),
		ChannelID:   msg.ChannelID,
		Sender:      client.UserID,
		ContentType: payload.ContentType,
		Content:     payload.Content,
		CreatedAt:   time.Now().Unix(),
	}
	if err := h.store.SaveMessage(client.Ctx(), dbMsg); err != nil {
		return fmt.Errorf("save message: %w", err)
	}

	// ACK user message back
	ackPayload, _ := json.Marshal(ws.ChatReplyPayload{
		Sender:      client.UserID,
		ContentType: dbMsg.ContentType,
		Content:     dbMsg.Content,
		Streaming:   false,
		Done:        true,
	})
	client.Send(&ws.Message{
		ID:        dbMsg.ID,
		Type:      "chat",
		Action:    "reply",
		ChannelID: msg.ChannelID,
		Payload:   ackPayload,
		Ts:        dbMsg.CreatedAt,
	})

	// Sync user message to other devices/members
	if h.onMsg != nil {
		h.onMsg(msg.ChannelID, dbMsg)
	}

	// If channel has agent config, trigger agent loop asynchronously
	ch, err := h.store.GetChannel(client.Ctx(), msg.ChannelID)
	if err != nil {
		return err
	}
	if ch != nil && ch.AgentConfig != nil && h.agentRunner != nil {
		go h.runAgent(client, ch, payload.Content)
	}

	return nil
}

// runAgent executes the agent loop and streams the response.
func (h *ChatHandler) runAgent(client *ws.Client, ch *model.Channel, userMsg string) {
	ctx := context.Background()

	// Load recent message history for context
	history, err := h.loadHistory(ctx, ch.ID, 20)
	if err != nil {
		h.sendAgentError(client, ch.ID, err)
		return
	}

	agentMsgID := uuid.New().String()

	// Stream callback sends chunks to client
	streamCB := func(content string, done bool) {
		payload, _ := json.Marshal(ws.ChatReplyPayload{
			Sender:      "agent",
			ContentType: "text",
			Content:     content,
			Streaming:   !done,
			Done:        done,
		})
		client.Send(&ws.Message{
			ID:        agentMsgID,
			Type:      "chat",
			Action:    "reply",
			ChannelID: ch.ID,
			Payload:   payload,
			Ts:        time.Now().Unix(),
		})
	}

	// Run agent loop
	finalContent, err := h.agentRunner.Run(ctx, ch.AgentConfig, history, userMsg, streamCB)
	if err != nil {
		h.sendAgentError(client, ch.ID, err)
		return
	}

	// Persist agent response
	agentMsg := &model.Message{
		ID:          agentMsgID,
		ChannelID:   ch.ID,
		Sender:      "agent",
		ContentType: "text",
		Content:     finalContent,
		CreatedAt:   time.Now().Unix(),
	}
	h.store.SaveMessage(ctx, agentMsg)

	// Sync agent message to other devices
	if h.onMsg != nil {
		h.onMsg(ch.ID, agentMsg)
	}
}

// loadHistory loads recent messages and converts to agent ChatMessage format.
func (h *ChatHandler) loadHistory(ctx context.Context, channelID string, limit int) ([]agent.ChatMessage, error) {
	msgs, err := h.store.ListMessages(ctx, channelID, limit, 0)
	if err != nil {
		return nil, err
	}

	// Messages come in DESC order, reverse them
	var chatMsgs []agent.ChatMessage
	for i := len(msgs) - 1; i >= 0; i-- {
		m := msgs[i]
		role := agent.RoleUser
		if m.Sender == "agent" {
			role = agent.RoleAssistant
		}
		chatMsgs = append(chatMsgs, agent.ChatMessage{
			Role:    role,
			Content: m.Content,
		})
	}
	// Remove the last user message (it will be passed separately)
	if len(chatMsgs) > 0 {
		chatMsgs = chatMsgs[:len(chatMsgs)-1]
	}
	return chatMsgs, nil
}

func (h *ChatHandler) sendAgentError(client *ws.Client, channelID string, err error) {
	payload, _ := json.Marshal(ws.SystemErrorPayload{
		Code:    500,
		Message: fmt.Sprintf("agent error: %v", err),
	})
	client.Send(&ws.Message{
		ID:        uuid.New().String(),
		Type:      "system",
		Action:    "error",
		ChannelID: channelID,
		Payload:   payload,
		Ts:        time.Now().Unix(),
	})
}

func (h *ChatHandler) handleHistory(client *ws.Client, msg *ws.Message) error {
	if msg.ChannelID == "" {
		return fmt.Errorf("channel_id is required")
	}

	member, err := h.store.GetChannelMember(client.Ctx(), msg.ChannelID, client.UserID)
	if err != nil {
		return err
	}
	if member == nil {
		return fmt.Errorf("not a member of channel %s", msg.ChannelID)
	}

	var req ws.ChatHistoryRequest
	if msg.Payload != nil {
		json.Unmarshal(msg.Payload, &req)
	}
	if req.Limit <= 0 {
		req.Limit = 50
	}

	messages, err := h.store.ListMessages(client.Ctx(), msg.ChannelID, req.Limit, req.Offset)
	if err != nil {
		return fmt.Errorf("list messages: %w", err)
	}

	var msgJSONs []json.RawMessage
	for _, m := range messages {
		data, _ := json.Marshal(m)
		msgJSONs = append(msgJSONs, data)
	}

	respPayload, _ := json.Marshal(ws.ChatHistoryPayload{
		Messages: msgJSONs,
		Total:    len(msgJSONs),
	})
	client.Send(&ws.Message{
		ID:        msg.ID,
		Type:      "chat",
		Action:    "history",
		ChannelID: msg.ChannelID,
		Payload:   respPayload,
		Ts:        time.Now().Unix(),
	})
	return nil
}

// BroadcastToChannel sends a message to all online members of a channel.
func (h *ChatHandler) BroadcastToChannel(ctx context.Context, channelID string, msg *ws.Message, excludeUserID string) {
	members, err := h.store.ListChannelMembers(ctx, channelID)
	if err != nil {
		return
	}
	for _, m := range members {
		if m.UserID == excludeUserID {
			continue
		}
		h.hub.SendToUser(m.UserID, msg)
	}
}
