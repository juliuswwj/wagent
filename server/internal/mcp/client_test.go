package mcp

import (
	"context"
	"encoding/json"
	"testing"
)

// mockTransport is a test transport that returns canned responses.
type mockTransport struct {
	responses [][]byte
	respIdx   int
	sent      [][]byte
}

func (m *mockTransport) Send(_ context.Context, data []byte) error {
	m.sent = append(m.sent, append([]byte{}, data...))
	return nil
}

func (m *mockTransport) Receive(_ context.Context) ([]byte, error) {
	if m.respIdx >= len(m.responses) {
		return []byte(`{"jsonrpc":"2.0","id":0,"result":{}}`), nil
	}
	data := m.responses[m.respIdx]
	m.respIdx++
	return data, nil
}

func (m *mockTransport) Close() error { return nil }

func TestClient_Initialize(t *testing.T) {
	transport := &mockTransport{
		responses: [][]byte{
			mustJSON(t, jsonRPCResponse{
				JSONRPC: "2.0", ID: 1,
				Result: mustRawJSON(t, map[string]any{"protocolVersion": "2024-11-05"}),
			}),
		},
	}

	client := NewClient(transport)
	err := client.Initialize(context.Background())
	if err != nil {
		t.Fatalf("Initialize: %v", err)
	}

	// Should have sent 2 messages: initialize request + initialized notification
	if len(transport.sent) != 2 {
		t.Fatalf("sent %d messages, want 2", len(transport.sent))
	}

	// First should be initialize method
	var req jsonRPCRequest
	json.Unmarshal(transport.sent[0], &req)
	if req.Method != "initialize" {
		t.Errorf("first method = %q, want initialize", req.Method)
	}

	// Second should be initialized notification
	json.Unmarshal(transport.sent[1], &req)
	if req.Method != "notifications/initialized" {
		t.Errorf("second method = %q, want notifications/initialized", req.Method)
	}
}

func TestClient_ListTools(t *testing.T) {
	transport := &mockTransport{
		responses: [][]byte{
			mustJSON(t, jsonRPCResponse{
				JSONRPC: "2.0", ID: 1,
				Result: mustRawJSON(t, map[string]any{
					"tools": []map[string]any{
						{"name": "read_file", "description": "Read a file", "inputSchema": map[string]any{"type": "object"}},
						{"name": "write_file", "description": "Write a file", "inputSchema": map[string]any{"type": "object"}},
					},
				}),
			}),
		},
	}

	client := NewClient(transport)
	tools, err := client.ListTools(context.Background())
	if err != nil {
		t.Fatalf("ListTools: %v", err)
	}
	if len(tools) != 2 {
		t.Fatalf("tools count = %d, want 2", len(tools))
	}
	if tools[0].Name != "read_file" {
		t.Errorf("tools[0].Name = %q", tools[0].Name)
	}
	if tools[1].Name != "write_file" {
		t.Errorf("tools[1].Name = %q", tools[1].Name)
	}
}

func TestClient_CallTool(t *testing.T) {
	transport := &mockTransport{
		responses: [][]byte{
			mustJSON(t, jsonRPCResponse{
				JSONRPC: "2.0", ID: 1,
				Result: mustRawJSON(t, map[string]any{
					"content": []map[string]any{
						{"type": "text", "text": "file contents here"},
					},
				}),
			}),
		},
	}

	client := NewClient(transport)
	result, err := client.CallTool(context.Background(), "read_file", map[string]any{"path": "/test.txt"})
	if err != nil {
		t.Fatalf("CallTool: %v", err)
	}
	if len(result.Content) != 1 {
		t.Fatalf("content blocks = %d", len(result.Content))
	}
	if result.Content[0].Text != "file contents here" {
		t.Errorf("text = %q", result.Content[0].Text)
	}
	if result.IsError {
		t.Error("should not be error")
	}

	// Verify sent request
	var req jsonRPCRequest
	json.Unmarshal(transport.sent[0], &req)
	if req.Method != "tools/call" {
		t.Errorf("method = %q", req.Method)
	}
}

func TestClient_CallTool_Error(t *testing.T) {
	transport := &mockTransport{
		responses: [][]byte{
			mustJSON(t, jsonRPCResponse{
				JSONRPC: "2.0", ID: 1,
				Error: &jsonRPCError{Code: -32600, Message: "invalid tool"},
			}),
		},
	}

	client := NewClient(transport)
	_, err := client.CallTool(context.Background(), "bad_tool", nil)
	if err == nil {
		t.Fatal("expected error")
	}
	if !contains(err.Error(), "invalid tool") {
		t.Errorf("error = %v", err)
	}
}

func TestClient_CallTool_NilArgs(t *testing.T) {
	transport := &mockTransport{
		responses: [][]byte{
			mustJSON(t, jsonRPCResponse{
				JSONRPC: "2.0", ID: 1,
				Result: mustRawJSON(t, map[string]any{
					"content": []map[string]any{
						{"type": "text", "text": "ok"},
					},
				}),
			}),
		},
	}

	client := NewClient(transport)
	result, err := client.CallTool(context.Background(), "ping", nil)
	if err != nil {
		t.Fatalf("CallTool: %v", err)
	}
	if result.Content[0].Text != "ok" {
		t.Errorf("text = %q", result.Content[0].Text)
	}
}

func TestClient_Close(t *testing.T) {
	transport := &mockTransport{}
	client := NewClient(transport)
	if err := client.Close(); err != nil {
		t.Errorf("Close: %v", err)
	}
}

func TestClient_IDIncrement(t *testing.T) {
	transport := &mockTransport{
		responses: [][]byte{
			[]byte(`{"jsonrpc":"2.0","id":1,"result":{"tools":[]}}`),
			[]byte(`{"jsonrpc":"2.0","id":2,"result":{"tools":[]}}`),
		},
	}

	client := NewClient(transport)
	client.ListTools(context.Background())
	client.ListTools(context.Background())

	if len(transport.sent) != 2 {
		t.Fatalf("sent = %d", len(transport.sent))
	}

	var req1, req2 jsonRPCRequest
	json.Unmarshal(transport.sent[0], &req1)
	json.Unmarshal(transport.sent[1], &req2)
	if req1.ID >= req2.ID {
		t.Errorf("IDs should increment: %d, %d", req1.ID, req2.ID)
	}
}

func TestToolResult_IsError(t *testing.T) {
	transport := &mockTransport{
		responses: [][]byte{
			mustJSON(t, jsonRPCResponse{
				JSONRPC: "2.0", ID: 1,
				Result: mustRawJSON(t, map[string]any{
					"content": []map[string]any{
						{"type": "text", "text": "permission denied"},
					},
					"isError": true,
				}),
			}),
		},
	}

	client := NewClient(transport)
	result, err := client.CallTool(context.Background(), "read_file", map[string]any{"path": "/secret"})
	if err != nil {
		t.Fatalf("CallTool: %v", err)
	}
	if !result.IsError {
		t.Error("expected IsError = true")
	}
}

// helpers

func mustJSON(t *testing.T, v any) []byte {
	t.Helper()
	data, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func mustRawJSON(t *testing.T, v any) json.RawMessage {
	t.Helper()
	data, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return json.RawMessage(data)
}

func contains(s, sub string) bool {
	return len(s) >= len(sub) && searchStr(s, sub)
}

func searchStr(s, sub string) bool {
	for i := 0; i <= len(s)-len(sub); i++ {
		if s[i:i+len(sub)] == sub {
			return true
		}
	}
	return false
}
