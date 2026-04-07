package mcp

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net/http"
	"sync"
)

// HTTPTransport communicates with an MCP server via HTTP POST (Streamable HTTP).
type HTTPTransport struct {
	url      string
	client   *http.Client
	mu       sync.Mutex
	lastResp []byte
}

// NewHTTPTransport creates an HTTP transport for MCP.
func NewHTTPTransport(url string) *HTTPTransport {
	return &HTTPTransport{
		url:    url,
		client: &http.Client{},
	}
}

func (t *HTTPTransport) Send(ctx context.Context, data []byte) error {
	t.mu.Lock()
	defer t.mu.Unlock()

	req, err := http.NewRequestWithContext(ctx, "POST", t.url, bytes.NewReader(data))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")

	resp, err := t.client.Do(req)
	if err != nil {
		return fmt.Errorf("http post: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(resp.Body)
		return fmt.Errorf("http %d: %s", resp.StatusCode, string(body))
	}

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return fmt.Errorf("read body: %w", err)
	}
	t.lastResp = body
	return nil
}

func (t *HTTPTransport) Receive(_ context.Context) ([]byte, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.lastResp == nil {
		return nil, fmt.Errorf("no response available")
	}
	data := t.lastResp
	t.lastResp = nil
	return data, nil
}

func (t *HTTPTransport) Close() error {
	return nil
}
