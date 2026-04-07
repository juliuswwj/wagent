package mcp

import (
	"bufio"
	"context"
	"fmt"
	"net"
	"sync"
)

// UnixTransport communicates with an MCP server via a Unix domain socket.
type UnixTransport struct {
	conn   net.Conn
	reader *bufio.Reader
	mu     sync.Mutex
}

// NewUnixTransport connects to an MCP server at the given socket path.
func NewUnixTransport(ctx context.Context, socketPath string) (*UnixTransport, error) {
	var d net.Dialer
	conn, err := d.DialContext(ctx, "unix", socketPath)
	if err != nil {
		return nil, fmt.Errorf("connect unix %s: %w", socketPath, err)
	}
	return &UnixTransport{
		conn:   conn,
		reader: bufio.NewReader(conn),
	}, nil
}

func (t *UnixTransport) Send(_ context.Context, data []byte) error {
	t.mu.Lock()
	defer t.mu.Unlock()
	_, err := fmt.Fprintf(t.conn, "%s\n", data)
	return err
}

func (t *UnixTransport) Receive(_ context.Context) ([]byte, error) {
	line, err := t.reader.ReadBytes('\n')
	if err != nil {
		return nil, err
	}
	return line, nil
}

func (t *UnixTransport) Close() error {
	return t.conn.Close()
}
