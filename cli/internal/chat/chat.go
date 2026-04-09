package chat

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"sync"

	"github.com/juliuswwj/wagent/cli/internal/output"
	"github.com/juliuswwj/wagent/cli/internal/ws"
	"github.com/google/uuid"
)

type Session struct {
	channelID string
	conn      *ws.Conn
	printer   *output.Printer
	mu        sync.Mutex
	streaming bool // true while agent is streaming
}

func NewSession(channelID string, conn *ws.Conn, printer *output.Printer) *Session {
	return &Session{
		channelID: channelID,
		conn:      conn,
		printer:   printer,
	}
}

func (s *Session) Run(ctx context.Context) error {
	// Set stream handler for incoming messages
	s.conn.StreamHandler = s.handleMessage

	s.printer.Info("Connected to channel %s", s.channelID)
	s.printer.Dim("Type messages and press Enter. Ctrl+D to exit.")
	fmt.Println()

	scanner := bufio.NewScanner(os.Stdin)
	for {
		// Show prompt when not streaming
		s.mu.Lock()
		isStreaming := s.streaming
		s.mu.Unlock()
		if !isStreaming {
			fmt.Print("> ")
		}

		if !scanner.Scan() {
			break
		}
		text := strings.TrimSpace(scanner.Text())
		if text == "" {
			continue
		}

		payload, _ := json.Marshal(ws.ChatSendPayload{
			ContentType: "text",
			Content:     text,
		})
		msg := &ws.Message{
			ID:        uuid.New().String(),
			Type:      "chat",
			Action:    "send",
			ChannelID: s.channelID,
			Payload:   payload,
		}

		s.mu.Lock()
		s.streaming = true
		s.mu.Unlock()

		if err := s.conn.Send(msg); err != nil {
			s.printer.Error("send error: %v", err)
			s.mu.Lock()
			s.streaming = false
			s.mu.Unlock()
		}
	}
	fmt.Println()
	return nil
}

func (s *Session) handleMessage(msg *ws.Message) {
	switch {
	case msg.Type == "chat" && msg.Action == "reply":
		var reply ws.ChatReplyPayload
		if err := json.Unmarshal(msg.Payload, &reply); err != nil {
			return
		}
		// Skip echoed user messages (sender matches user, not agent)
		if reply.Sender != "agent" && !reply.Streaming {
			return
		}
		if reply.Streaming && !reply.Done {
			s.printer.StreamChunk(reply.Content)
		} else if reply.Done {
			if reply.Content != "" {
				s.printer.StreamChunk(reply.Content)
			}
			fmt.Println()
			fmt.Println()
			s.mu.Lock()
			s.streaming = false
			s.mu.Unlock()
		}

	case msg.Type == "system" && msg.Action == "error":
		var errPayload ws.SystemErrorPayload
		if err := json.Unmarshal(msg.Payload, &errPayload); err != nil {
			return
		}
		s.printer.Error("Server error (%d): %s", errPayload.Code, errPayload.Message)
		s.mu.Lock()
		s.streaming = false
		s.mu.Unlock()
	}
}
