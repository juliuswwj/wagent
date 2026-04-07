package mcp

import (
	"context"
	"fmt"
	"log"
	"sync"

	"github.com/anthropics/wagent/internal/model"
)

// Manager manages multiple MCP client connections.
type Manager struct {
	mu      sync.RWMutex
	clients map[string]*Client // keyed by tool config name
}

// NewManager creates a new MCP manager.
func NewManager() *Manager {
	return &Manager{
		clients: make(map[string]*Client),
	}
}

// Connect establishes a connection to an MCP server based on the tool config.
func (m *Manager) Connect(ctx context.Context, tool model.MCPTool) (*Client, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	// Return existing connection if available
	if c, ok := m.clients[tool.Name]; ok {
		return c, nil
	}

	var transport Transport
	var err error

	switch tool.Transport {
	case "stdio":
		transport, err = NewStdioTransport(ctx, tool.Command, tool.Args)
	case "unix":
		transport, err = NewUnixTransport(ctx, tool.Socket)
	case "http":
		transport = NewHTTPTransport(tool.URL)
	default:
		return nil, fmt.Errorf("unknown transport: %s", tool.Transport)
	}
	if err != nil {
		return nil, fmt.Errorf("create transport: %w", err)
	}

	client := NewClient(transport)
	if err := client.Initialize(ctx); err != nil {
		client.Close()
		return nil, fmt.Errorf("initialize: %w", err)
	}

	m.clients[tool.Name] = client
	return client, nil
}

// Get returns an existing client by name.
func (m *Manager) Get(name string) (*Client, bool) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	c, ok := m.clients[name]
	return c, ok
}

// CloseAll closes all managed MCP connections.
func (m *Manager) CloseAll() {
	m.mu.Lock()
	defer m.mu.Unlock()
	for name, c := range m.clients {
		if err := c.Close(); err != nil {
			log.Printf("close MCP %s: %v", name, err)
		}
	}
	m.clients = make(map[string]*Client)
}
