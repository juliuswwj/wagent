package channel

import (
	"context"
	"encoding/json"
	"fmt"
	"log"

	"github.com/anthropics/wagent/internal/model"
	"github.com/anthropics/wagent/internal/store"
	"github.com/anthropics/wagent/internal/ws"
	"github.com/redis/go-redis/v9"
)

const redisChatChannel = "wagent:chat"

// SyncEvent is the Redis pubsub wire format.
type SyncEvent struct {
	ChannelID    string         `json:"channel_id"`
	SenderUserID string         `json:"sender_user_id"`
	Message      *model.Message `json:"message"`
}

// Sync handles multi-device message synchronization via Redis pubsub.
type Sync struct {
	rdb   *redis.Client
	hub   *ws.Hub
	store *store.Store
}

// NewSync creates a sync service. If rdb is nil, sync is a no-op (single-instance mode).
func NewSync(rdb *redis.Client, hub *ws.Hub, store *store.Store) *Sync {
	return &Sync{rdb: rdb, hub: hub, store: store}
}

// Publish publishes a new message event to Redis so other instances and
// other devices of the same user can receive it.
func (s *Sync) Publish(ctx context.Context, channelID string, msg *model.Message) error {
	if s.rdb == nil {
		// No Redis — do local-only broadcast
		s.localBroadcast(ctx, channelID, msg)
		return nil
	}

	evt := SyncEvent{
		ChannelID:    channelID,
		SenderUserID: msg.Sender,
		Message:      msg,
	}
	data, err := json.Marshal(evt)
	if err != nil {
		return fmt.Errorf("marshal sync event: %w", err)
	}
	return s.rdb.Publish(ctx, redisChatChannel, string(data)).Err()
}

// Subscribe starts listening for sync events from Redis and dispatches
// them to the appropriate WebSocket clients. Blocks until ctx is cancelled.
func (s *Sync) Subscribe(ctx context.Context) {
	if s.rdb == nil {
		// No Redis — nothing to subscribe to
		<-ctx.Done()
		return
	}

	sub := s.rdb.Subscribe(ctx, redisChatChannel)
	defer sub.Close()

	ch := sub.Channel()
	for {
		select {
		case <-ctx.Done():
			return
		case redisMsg, ok := <-ch:
			if !ok {
				return
			}
			var evt SyncEvent
			if err := json.Unmarshal([]byte(redisMsg.Payload), &evt); err != nil {
				log.Printf("sync: unmarshal error: %v", err)
				continue
			}
			s.dispatch(ctx, &evt)
		}
	}
}

// dispatch sends the message to all channel members' connected devices,
// excluding the sender's device that originated the message (they already got the ACK).
func (s *Sync) dispatch(ctx context.Context, evt *SyncEvent) {
	members, err := s.store.ListChannelMembers(ctx, evt.ChannelID)
	if err != nil {
		log.Printf("sync: list members for %s: %v", evt.ChannelID, err)
		return
	}

	replyPayload, _ := json.Marshal(ws.ChatReplyPayload{
		Sender:      evt.Message.Sender,
		ContentType: evt.Message.ContentType,
		Content:     evt.Message.Content,
		Streaming:   false,
		Done:        true,
	})
	wsMsg := &ws.Message{
		ID:        evt.Message.ID,
		Type:      "chat",
		Action:    "reply",
		ChannelID: evt.ChannelID,
		Payload:   replyPayload,
		Ts:        evt.Message.CreatedAt,
	}

	for _, m := range members {
		// The sender already received the ACK directly; but their OTHER devices
		// should still get the message. We send to all user devices — the original
		// client will see a duplicate which the client can deduplicate by message ID.
		h := s.hub
		h.SendToUser(m.UserID, wsMsg)
	}
}

// localBroadcast is used when Redis is not available — broadcast to
// all channel members via the local hub only.
func (s *Sync) localBroadcast(ctx context.Context, channelID string, msg *model.Message) {
	members, err := s.store.ListChannelMembers(ctx, channelID)
	if err != nil {
		log.Printf("sync: list members: %v", err)
		return
	}

	replyPayload, _ := json.Marshal(ws.ChatReplyPayload{
		Sender:      msg.Sender,
		ContentType: msg.ContentType,
		Content:     msg.Content,
		Streaming:   false,
		Done:        true,
	})
	wsMsg := &ws.Message{
		ID:        msg.ID,
		Type:      "chat",
		Action:    "reply",
		ChannelID: channelID,
		Payload:   replyPayload,
		Ts:        msg.CreatedAt,
	}

	for _, m := range members {
		if m.UserID == msg.Sender {
			continue // sender already got ACK
		}
		s.hub.SendToUser(m.UserID, wsMsg)
	}
}
