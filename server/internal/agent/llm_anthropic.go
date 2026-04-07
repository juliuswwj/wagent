package agent

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
)

// AnthropicLLM implements the LLM interface for the Anthropic Messages API.
type AnthropicLLM struct {
	baseURL string
	apiKey  string
	model   string
	client  *http.Client
}

// NewAnthropicLLM creates an Anthropic Claude LLM client.
func NewAnthropicLLM(baseURL, apiKey, model string) *AnthropicLLM {
	if !strings.HasSuffix(baseURL, "/") {
		baseURL += "/"
	}
	return &AnthropicLLM{
		baseURL: baseURL,
		apiKey:  apiKey,
		model:   model,
		client:  &http.Client{},
	}
}

// --- Anthropic request/response types ---

type anthRequest struct {
	Model     string        `json:"model"`
	MaxTokens int           `json:"max_tokens"`
	System    string        `json:"system,omitempty"`
	Messages  []anthMessage `json:"messages"`
	Tools     []anthTool    `json:"tools,omitempty"`
	Stream    bool          `json:"stream,omitempty"`
}

type anthMessage struct {
	Role    string        `json:"role"`
	Content []anthContent `json:"content"`
}

type anthContent struct {
	Type      string `json:"type"` // text, tool_use, tool_result
	Text      string `json:"text,omitempty"`
	ID        string `json:"id,omitempty"`         // tool_use id
	Name      string `json:"name,omitempty"`       // tool name
	Input     any    `json:"input,omitempty"`      // tool_use input
	ToolUseID string `json:"tool_use_id,omitempty"` // for tool_result
	Content   string `json:"content,omitempty"`     // tool_result content (reuse field)
}

type anthTool struct {
	Name        string `json:"name"`
	Description string `json:"description"`
	InputSchema any    `json:"input_schema"`
}

type anthResponse struct {
	Content    []anthContent `json:"content"`
	StopReason string        `json:"stop_reason"`
	Error      *anthError    `json:"error,omitempty"`
}

type anthError struct {
	Type    string `json:"type"`
	Message string `json:"message"`
}

// SSE event types
type anthSSEEvent struct {
	Type  string          `json:"type"`
	Delta json.RawMessage `json:"delta,omitempty"`
	Index int             `json:"index,omitempty"`
}

type anthContentDelta struct {
	Type string `json:"type"`
	Text string `json:"text,omitempty"`
}

// --- Implementation ---

func (a *AnthropicLLM) Chat(ctx context.Context, messages []ChatMessage, tools []ToolDef) (*ChatMessage, error) {
	reqBody := a.buildRequest(messages, tools, false)

	body, err := a.doRequest(ctx, reqBody)
	if err != nil {
		return nil, err
	}
	defer body.Close()

	var resp anthResponse
	if err := json.NewDecoder(body).Decode(&resp); err != nil {
		return nil, fmt.Errorf("decode response: %w", err)
	}
	if resp.Error != nil {
		return nil, fmt.Errorf("anthropic error: %s", resp.Error.Message)
	}

	return a.convertResponse(&resp), nil
}

func (a *AnthropicLLM) ChatStream(ctx context.Context, messages []ChatMessage, tools []ToolDef) (<-chan StreamChunk, error) {
	reqBody := a.buildRequest(messages, tools, true)

	body, err := a.doRequest(ctx, reqBody)
	if err != nil {
		return nil, err
	}

	ch := make(chan StreamChunk, 64)
	go func() {
		defer close(ch)
		defer body.Close()
		a.readSSE(body, ch)
	}()
	return ch, nil
}

func (a *AnthropicLLM) buildRequest(messages []ChatMessage, tools []ToolDef, stream bool) *anthRequest {
	req := &anthRequest{
		Model:     a.model,
		MaxTokens: 4096,
		Stream:    stream,
	}

	// Extract system message
	var anthMsgs []anthMessage
	for _, m := range messages {
		if m.Role == RoleSystem {
			req.System = m.Content
			continue
		}

		var contents []anthContent
		switch m.Role {
		case RoleAssistant:
			if m.Content != "" {
				contents = append(contents, anthContent{Type: "text", Text: m.Content})
			}
			for _, tc := range m.ToolCalls {
				var input any
				json.Unmarshal([]byte(tc.Arguments), &input)
				contents = append(contents, anthContent{
					Type:  "tool_use",
					ID:    tc.ID,
					Name:  tc.Name,
					Input: input,
				})
			}
		case RoleTool:
			contents = append(contents, anthContent{
				Type:      "tool_result",
				ToolUseID: m.ToolCallID,
				Text:      m.Content,
			})
		default: // user
			contents = append(contents, anthContent{Type: "text", Text: m.Content})
		}

		if len(contents) > 0 {
			anthMsgs = append(anthMsgs, anthMessage{Role: m.Role, Content: contents})
		}
	}

	// Anthropic requires tool_result messages to have role "user"
	for i := range anthMsgs {
		if len(anthMsgs[i].Content) > 0 && anthMsgs[i].Content[0].Type == "tool_result" {
			anthMsgs[i].Role = "user"
		}
	}

	req.Messages = anthMsgs

	for _, t := range tools {
		req.Tools = append(req.Tools, anthTool{
			Name:        t.Name,
			Description: t.Description,
			InputSchema: t.InputSchema,
		})
	}
	return req
}

func (a *AnthropicLLM) doRequest(ctx context.Context, reqBody *anthRequest) (io.ReadCloser, error) {
	data, err := json.Marshal(reqBody)
	if err != nil {
		return nil, fmt.Errorf("marshal request: %w", err)
	}

	url := a.baseURL + "v1/messages"
	req, err := http.NewRequestWithContext(ctx, "POST", url, bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("x-api-key", a.apiKey)
	req.Header.Set("anthropic-version", "2023-06-01")

	resp, err := a.client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("http request: %w", err)
	}
	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		return nil, fmt.Errorf("http %d: %s", resp.StatusCode, string(body))
	}
	return resp.Body, nil
}

func (a *AnthropicLLM) readSSE(body io.Reader, ch chan<- StreamChunk) {
	scanner := bufio.NewScanner(body)
	var toolCalls []ToolCall
	var currentToolJSON strings.Builder
	var currentToolID, currentToolName string

	for scanner.Scan() {
		line := scanner.Text()
		if !strings.HasPrefix(line, "data: ") {
			// Check for event type lines
			if strings.HasPrefix(line, "event: ") {
				evtType := strings.TrimPrefix(line, "event: ")
				if evtType == "message_stop" {
					ch <- StreamChunk{Done: true, ToolCalls: toolCalls}
					return
				}
			}
			continue
		}
		data := strings.TrimPrefix(line, "data: ")

		var evt anthSSEEvent
		if err := json.Unmarshal([]byte(data), &evt); err != nil {
			continue
		}

		switch evt.Type {
		case "content_block_start":
			// Check if it's a tool_use block
			var block struct {
				ContentBlock anthContent `json:"content_block"`
			}
			json.Unmarshal([]byte(data), &block)
			if block.ContentBlock.Type == "tool_use" {
				currentToolID = block.ContentBlock.ID
				currentToolName = block.ContentBlock.Name
				currentToolJSON.Reset()
			}

		case "content_block_delta":
			var delta struct {
				Delta anthContentDelta `json:"delta"`
			}
			json.Unmarshal([]byte(data), &delta)
			if delta.Delta.Type == "text_delta" && delta.Delta.Text != "" {
				ch <- StreamChunk{Content: delta.Delta.Text}
			} else if delta.Delta.Type == "input_json_delta" {
				// Accumulate tool input JSON
				var jsonDelta struct {
					Delta struct {
						PartialJSON string `json:"partial_json"`
					} `json:"delta"`
				}
				json.Unmarshal([]byte(data), &jsonDelta)
				currentToolJSON.WriteString(jsonDelta.Delta.PartialJSON)
			}

		case "content_block_stop":
			if currentToolID != "" {
				toolCalls = append(toolCalls, ToolCall{
					ID:        currentToolID,
					Name:      currentToolName,
					Arguments: currentToolJSON.String(),
				})
				currentToolID = ""
				currentToolName = ""
			}

		case "message_delta":
			// Check stop reason
			var msgDelta struct {
				Delta struct {
					StopReason string `json:"stop_reason"`
				} `json:"delta"`
			}
			json.Unmarshal([]byte(data), &msgDelta)
			if msgDelta.Delta.StopReason != "" {
				ch <- StreamChunk{Done: true, ToolCalls: toolCalls}
				return
			}
		}
	}
	ch <- StreamChunk{Done: true, ToolCalls: toolCalls}
}

func (a *AnthropicLLM) convertResponse(resp *anthResponse) *ChatMessage {
	msg := &ChatMessage{Role: RoleAssistant}
	for _, c := range resp.Content {
		switch c.Type {
		case "text":
			msg.Content += c.Text
		case "tool_use":
			args, _ := json.Marshal(c.Input)
			msg.ToolCalls = append(msg.ToolCalls, ToolCall{
				ID:        c.ID,
				Name:      c.Name,
				Arguments: string(args),
			})
		}
	}
	return msg
}
