package ws

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"nhooyr.io/websocket"
)

// Conn manages a WebSocket connection with request-response correlation and streaming.
type Conn struct {
	conn    *websocket.Conn
	ctx     context.Context
	cancel  context.CancelFunc
	pending map[string]chan *Message
	mu      sync.Mutex

	// StreamHandler is called for unsolicited messages (e.g., agent streaming replies).
	StreamHandler func(*Message)

	done chan struct{}
}

// Dial connects to the WAgent WebSocket endpoint.
func Dial(ctx context.Context, serverURL, token string) (*Conn, error) {
	wsURL := strings.Replace(serverURL, "http://", "ws://", 1)
	wsURL = strings.Replace(wsURL, "https://", "wss://", 1)
	wsURL = strings.TrimRight(wsURL, "/") + "/ws?token=" + token

	ws, _, err := websocket.Dial(ctx, wsURL, &websocket.DialOptions{
		HTTPHeader: http.Header{},
	})
	if err != nil {
		return nil, fmt.Errorf("ws dial: %w", err)
	}
	ws.SetReadLimit(10 * 1024 * 1024) // 10MB

	connCtx, cancel := context.WithCancel(ctx)
	c := &Conn{
		conn:    ws,
		ctx:     connCtx,
		cancel:  cancel,
		pending: make(map[string]chan *Message),
		done:    make(chan struct{}),
	}
	go c.readLoop()
	return c, nil
}

func (c *Conn) readLoop() {
	defer close(c.done)
	for {
		_, data, err := c.conn.Read(c.ctx)
		if err != nil {
			return
		}
		var msg Message
		if err := json.Unmarshal(data, &msg); err != nil {
			continue
		}
		c.mu.Lock()
		ch, ok := c.pending[msg.ID]
		c.mu.Unlock()

		if ok {
			select {
			case ch <- &msg:
			default:
			}
		} else if c.StreamHandler != nil {
			c.StreamHandler(&msg)
		}
	}
}

// Send sends a message without waiting for a response.
func (c *Conn) Send(msg *Message) error {
	if msg.ID == "" {
		msg.ID = uuid.New().String()
	}
	if msg.Ts == 0 {
		msg.Ts = time.Now().Unix()
	}
	data, err := json.Marshal(msg)
	if err != nil {
		return err
	}
	return c.conn.Write(c.ctx, websocket.MessageText, data)
}

// Request sends a message and waits for a single response matched by message ID.
func (c *Conn) Request(ctx context.Context, msg *Message) (*Message, error) {
	if msg.ID == "" {
		msg.ID = uuid.New().String()
	}
	ch := make(chan *Message, 8)
	c.mu.Lock()
	c.pending[msg.ID] = ch
	c.mu.Unlock()
	defer func() {
		c.mu.Lock()
		delete(c.pending, msg.ID)
		c.mu.Unlock()
	}()

	if err := c.Send(msg); err != nil {
		return nil, err
	}
	select {
	case resp := <-ch:
		return resp, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	case <-c.done:
		return nil, fmt.Errorf("connection closed")
	}
}

// RequestMulti sends a message and calls cb for each response until cb returns false or Done is received.
// Used for chunked reads and similar multi-response patterns.
func (c *Conn) RequestMulti(ctx context.Context, msg *Message, cb func(*Message) bool) error {
	if msg.ID == "" {
		msg.ID = uuid.New().String()
	}
	ch := make(chan *Message, 16)
	c.mu.Lock()
	c.pending[msg.ID] = ch
	c.mu.Unlock()
	defer func() {
		c.mu.Lock()
		delete(c.pending, msg.ID)
		c.mu.Unlock()
	}()

	if err := c.Send(msg); err != nil {
		return err
	}
	for {
		select {
		case resp := <-ch:
			if !cb(resp) {
				return nil
			}
		case <-ctx.Done():
			return ctx.Err()
		case <-c.done:
			return fmt.Errorf("connection closed")
		}
	}
}

// SendAndCollect sends a message and collects responses for chat streaming.
// It calls streamCB for each chunk, and returns the complete message when done.
func (c *Conn) SendChat(ctx context.Context, msg *Message, streamCB func(string)) error {
	if msg.ID == "" {
		msg.ID = uuid.New().String()
	}

	if err := c.Send(msg); err != nil {
		return err
	}
	// Streaming responses are handled by StreamHandler set externally
	return nil
}

func (c *Conn) Close() error {
	c.cancel()
	return c.conn.Close(websocket.StatusNormalClosure, "bye")
}
