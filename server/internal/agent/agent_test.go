package agent

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/anthropics/wagent/internal/mcp"
	"github.com/anthropics/wagent/internal/model"
)

// --- Mock LLM ---

type mockLLM struct {
	responses []ChatMessage // queue of responses to return
	callIdx   int
	calls     [][]ChatMessage // recorded input messages
}

func (m *mockLLM) Chat(_ context.Context, messages []ChatMessage, _ []ToolDef) (*ChatMessage, error) {
	m.calls = append(m.calls, messages)
	if m.callIdx >= len(m.responses) {
		return &ChatMessage{Role: RoleAssistant, Content: "default response"}, nil
	}
	resp := m.responses[m.callIdx]
	m.callIdx++
	return &resp, nil
}

func (m *mockLLM) ChatStream(_ context.Context, messages []ChatMessage, tools []ToolDef) (<-chan StreamChunk, error) {
	// Delegate to Chat and convert to streaming
	resp, err := m.Chat(context.Background(), messages, tools)
	if err != nil {
		return nil, err
	}
	ch := make(chan StreamChunk, 2)
	go func() {
		defer close(ch)
		if resp.Content != "" {
			ch <- StreamChunk{Content: resp.Content}
		}
		ch <- StreamChunk{Done: true, ToolCalls: resp.ToolCalls}
	}()
	return ch, nil
}

// --- Mock MCP Transport ---

type mockMCPTransport struct {
	responses [][]byte
	respIdx   int
	sent      [][]byte
}

func (m *mockMCPTransport) Send(_ context.Context, data []byte) error {
	m.sent = append(m.sent, data)
	return nil
}

func (m *mockMCPTransport) Receive(_ context.Context) ([]byte, error) {
	if m.respIdx >= len(m.responses) {
		return []byte(`{"jsonrpc":"2.0","id":0,"result":{}}`), nil
	}
	data := m.responses[m.respIdx]
	m.respIdx++
	return data, nil
}

func (m *mockMCPTransport) Close() error { return nil }

// --- Tests ---

func TestRunner_SimpleResponse(t *testing.T) {
	mock := &mockLLM{
		responses: []ChatMessage{
			{Role: RoleAssistant, Content: "Hello! I'm an assistant."},
		},
	}

	registry := &LLMRegistry{providers: map[string]LLM{"test": mock}}
	mcpMgr := mcp.NewManager()
	runner := NewRunner(registry, mcpMgr)

	cfg := &model.AgentConfig{
		SystemPrompt: "You are helpful.",
		LLMName:      "test",
	}

	var chunks []string
	result, err := runner.Run(context.Background(), cfg, nil, "Hi", func(content string, done bool) {
		chunks = append(chunks, content)
	})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if result != "Hello! I'm an assistant." {
		t.Errorf("result = %q", result)
	}
	if len(chunks) == 0 {
		t.Error("expected streaming chunks")
	}

	// Verify messages sent to LLM
	if len(mock.calls) != 1 {
		t.Fatalf("LLM calls = %d", len(mock.calls))
	}
	msgs := mock.calls[0]
	if msgs[0].Role != RoleSystem || msgs[0].Content != "You are helpful." {
		t.Errorf("system msg = %+v", msgs[0])
	}
	if msgs[1].Role != RoleUser || msgs[1].Content != "Hi" {
		t.Errorf("user msg = %+v", msgs[1])
	}
}

func TestRunner_WithHistory(t *testing.T) {
	mock := &mockLLM{
		responses: []ChatMessage{
			{Role: RoleAssistant, Content: "I remember our chat!"},
		},
	}

	registry := &LLMRegistry{providers: map[string]LLM{"test": mock}}
	runner := NewRunner(registry, mcp.NewManager())

	history := []ChatMessage{
		{Role: RoleUser, Content: "What's 2+2?"},
		{Role: RoleAssistant, Content: "4"},
	}

	cfg := &model.AgentConfig{LLMName: "test", SystemPrompt: "Be helpful"}
	result, err := runner.Run(context.Background(), cfg, history, "Remember that?", nil)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if result != "I remember our chat!" {
		t.Errorf("result = %q", result)
	}

	// Messages should be: system, history[0], history[1], new user msg
	msgs := mock.calls[0]
	if len(msgs) != 4 {
		t.Fatalf("message count = %d, want 4", len(msgs))
	}
	if msgs[2].Content != "4" {
		t.Errorf("history assistant msg = %q", msgs[2].Content)
	}
	if msgs[3].Content != "Remember that?" {
		t.Errorf("user msg = %q", msgs[3].Content)
	}
}

func TestRunner_ToolCallLoop(t *testing.T) {
	mock := &mockLLM{
		responses: []ChatMessage{
			// First response: request a tool call
			{
				Role: RoleAssistant,
				ToolCalls: []ToolCall{
					{ID: "tc1", Name: "get_weather", Arguments: `{"city":"London"}`},
				},
			},
			// Second response: final answer using tool result
			{
				Role:    RoleAssistant,
				Content: "The weather in London is sunny, 22°C.",
			},
		},
	}

	// Setup mock MCP that provides the get_weather tool
	transport := &mockMCPTransport{
		responses: [][]byte{
			// Response to initialize
			[]byte(`{"jsonrpc":"2.0","id":1,"result":{"protocolVersion":"2024-11-05"}}`),
			// Response to tools/list
			mustJSON(t, map[string]any{
				"jsonrpc": "2.0", "id": 2,
				"result": map[string]any{
					"tools": []map[string]any{
						{"name": "get_weather", "description": "Get weather", "inputSchema": map[string]any{"type": "object"}},
					},
				},
			}),
			// Response to tools/call
			mustJSON(t, map[string]any{
				"jsonrpc": "2.0", "id": 3,
				"result": map[string]any{
					"content": []map[string]any{
						{"type": "text", "text": "Sunny, 22°C in London"},
					},
				},
			}),
		},
	}

	mcpMgr := mcp.NewManager()
	// Manually inject a client with mock transport
	mcpClient := mcp.NewClient(transport)

	registry := &LLMRegistry{providers: map[string]LLM{"test": mock}}
	runner := NewRunner(registry, mcpMgr)

	// We need to pre-connect the MCP tool. Use a wrapper approach.
	// Since Manager.Connect starts transports, we'll test the agent
	// with a config that has no MCP tools but manually verify the loop logic.

	// For the tool call test, bypass MCP manager and test the core loop directly.
	_ = mcpClient

	// Test without actual MCP (tool call will fail gracefully)
	cfg := &model.AgentConfig{LLMName: "test", SystemPrompt: "Be helpful"}

	result, err := runner.Run(context.Background(), cfg, nil, "What's the weather?", nil)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}

	// Without MCP tools, the LLM's tool call should trigger executeTool which fails,
	// and the error gets fed back as a tool result. The second LLM call returns the answer.
	if len(mock.calls) != 2 {
		t.Fatalf("LLM calls = %d, want 2 (initial + after tool result)", len(mock.calls))
	}

	// The second call should contain tool result message
	secondCall := mock.calls[1]
	found := false
	for _, m := range secondCall {
		if m.Role == RoleTool {
			found = true
			if !strings.Contains(m.Content, "Error") && !strings.Contains(m.Content, "no MCP client") {
				t.Errorf("tool result should contain error, got %q", m.Content)
			}
		}
	}
	if !found {
		t.Error("second call should contain tool result message")
	}

	if result != "The weather in London is sunny, 22°C." {
		t.Errorf("result = %q", result)
	}
}

func TestRunner_NilAgentConfig(t *testing.T) {
	registry := &LLMRegistry{providers: map[string]LLM{}}
	runner := NewRunner(registry, mcp.NewManager())

	_, err := runner.Run(context.Background(), nil, nil, "hi", nil)
	if err == nil {
		t.Fatal("expected error for nil agent config")
	}
}

func TestRunner_UnknownLLM(t *testing.T) {
	registry := &LLMRegistry{providers: map[string]LLM{}}
	runner := NewRunner(registry, mcp.NewManager())

	cfg := &model.AgentConfig{LLMName: "nonexistent"}
	_, err := runner.Run(context.Background(), cfg, nil, "hi", nil)
	if err == nil {
		t.Fatal("expected error for unknown LLM")
	}
}

func TestRunner_NoStreamCallback(t *testing.T) {
	mock := &mockLLM{
		responses: []ChatMessage{
			{Role: RoleAssistant, Content: "Response without streaming"},
		},
	}
	registry := &LLMRegistry{providers: map[string]LLM{"test": mock}}
	runner := NewRunner(registry, mcp.NewManager())

	cfg := &model.AgentConfig{LLMName: "test"}
	result, err := runner.Run(context.Background(), cfg, nil, "hi", nil)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if result != "Response without streaming" {
		t.Errorf("result = %q", result)
	}
}

func TestLLMRegistry(t *testing.T) {
	registry := NewLLMRegistry(nil)
	if len(registry.Names()) != 0 {
		t.Errorf("empty registry should have no names")
	}

	mock := &mockLLM{}
	registry.Register("test", mock)

	llm, err := registry.Get("test")
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	if llm != mock {
		t.Error("Get returned wrong LLM")
	}

	_, err = registry.Get("nonexistent")
	if err == nil {
		t.Error("expected error for nonexistent LLM")
	}

	names := registry.Names()
	if len(names) != 1 || names[0] != "test" {
		t.Errorf("Names = %v", names)
	}
}

func TestStreamChunk_Serialization(t *testing.T) {
	chunk := StreamChunk{
		Content: "hello",
		ToolCalls: []ToolCall{
			{ID: "tc1", Name: "test", Arguments: "{}"},
		},
		Done: true,
	}
	data, _ := json.Marshal(chunk)
	var got StreamChunk
	json.Unmarshal(data, &got)
	if got.Content != "hello" || !got.Done || len(got.ToolCalls) != 1 {
		t.Errorf("got %+v", got)
	}
}

func mustJSON(t *testing.T, v any) []byte {
	t.Helper()
	data, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return data
}
