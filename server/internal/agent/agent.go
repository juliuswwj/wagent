package agent

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"strings"

	"github.com/anthropics/wagent/internal/mcp"
	"github.com/anthropics/wagent/internal/model"
)

const maxToolLoops = 10

// StreamCallback is called for each piece of streaming agent output.
type StreamCallback func(content string, done bool)

// Runner executes agent loops for channels.
type Runner struct {
	llmRegistry *LLMRegistry
	mcpManager  *mcp.Manager
}

// NewRunner creates an agent runner.
func NewRunner(registry *LLMRegistry, mcpMgr *mcp.Manager) *Runner {
	return &Runner{
		llmRegistry: registry,
		mcpManager:  mcpMgr,
	}
}

// Run executes the agent loop for a channel: builds context, calls LLM,
// executes any tool calls, loops until a final text response.
// The callback is invoked with streaming text chunks.
func (r *Runner) Run(ctx context.Context, agentCfg *model.AgentConfig, history []ChatMessage, userMsg string, cb StreamCallback) (string, error) {
	if agentCfg == nil {
		return "", fmt.Errorf("no agent config")
	}

	llm, err := r.llmRegistry.Get(agentCfg.LLMName)
	if err != nil {
		return "", fmt.Errorf("get LLM: %w", err)
	}

	// Build conversation messages
	var messages []ChatMessage
	if agentCfg.SystemPrompt != "" {
		messages = append(messages, ChatMessage{Role: RoleSystem, Content: agentCfg.SystemPrompt})
	}
	messages = append(messages, history...)
	messages = append(messages, ChatMessage{Role: RoleUser, Content: userMsg})

	// Collect available tools from MCP servers
	tools, toolClients, err := r.collectTools(ctx, agentCfg.MCPTools)
	if err != nil {
		log.Printf("agent: collect tools warning: %v", err)
		// Continue without tools
	}

	// Agent loop
	for i := 0; i < maxToolLoops; i++ {
		var response *ChatMessage

		if cb != nil && i == 0 {
			// Stream the first LLM call
			response, err = r.streamCall(ctx, llm, messages, tools, cb)
		} else {
			// Non-streamed for tool loop iterations
			response, err = llm.Chat(ctx, messages, tools)
		}
		if err != nil {
			return "", fmt.Errorf("LLM call: %w", err)
		}

		// If no tool calls, we're done
		if len(response.ToolCalls) == 0 {
			if cb != nil && i > 0 {
				// Stream the final text after tool calls
				cb(response.Content, true)
			}
			return response.Content, nil
		}

		// Add assistant message with tool calls
		messages = append(messages, *response)

		// Execute each tool call
		for _, tc := range response.ToolCalls {
			result, execErr := r.executeTool(ctx, tc, toolClients)

			toolContent := result
			if execErr != nil {
				toolContent = fmt.Sprintf("Error: %v", execErr)
			}

			messages = append(messages, ChatMessage{
				Role:       RoleTool,
				Content:    toolContent,
				ToolCallID: tc.ID,
			})
		}
	}

	return "", fmt.Errorf("agent loop exceeded max iterations (%d)", maxToolLoops)
}

// streamCall streams the LLM response and accumulates the result.
func (r *Runner) streamCall(ctx context.Context, llm LLM, messages []ChatMessage, tools []ToolDef, cb StreamCallback) (*ChatMessage, error) {
	ch, err := llm.ChatStream(ctx, messages, tools)
	if err != nil {
		// Fallback to non-streaming
		return llm.Chat(ctx, messages, tools)
	}

	var contentBuf strings.Builder
	var toolCalls []ToolCall

	for chunk := range ch {
		if chunk.Content != "" {
			contentBuf.WriteString(chunk.Content)
			cb(chunk.Content, false)
		}
		if len(chunk.ToolCalls) > 0 {
			toolCalls = append(toolCalls, chunk.ToolCalls...)
		}
		if chunk.Done {
			break
		}
	}

	if len(toolCalls) == 0 {
		cb("", true)
	}

	return &ChatMessage{
		Role:      RoleAssistant,
		Content:   contentBuf.String(),
		ToolCalls: toolCalls,
	}, nil
}

// collectTools connects to MCP servers and lists their tools.
func (r *Runner) collectTools(ctx context.Context, mcpTools []model.MCPTool) ([]ToolDef, map[string]*mcp.Client, error) {
	var tools []ToolDef
	clients := make(map[string]*mcp.Client)

	for _, mt := range mcpTools {
		client, err := r.mcpManager.Connect(ctx, mt)
		if err != nil {
			return tools, clients, fmt.Errorf("connect MCP %s: %w", mt.Name, err)
		}

		mcpToolList, err := client.ListTools(ctx)
		if err != nil {
			return tools, clients, fmt.Errorf("list tools %s: %w", mt.Name, err)
		}

		for _, t := range mcpToolList {
			tools = append(tools, ToolDef{
				Name:        t.Name,
				Description: t.Description,
				InputSchema: t.InputSchema,
			})
			clients[t.Name] = client
		}
	}
	return tools, clients, nil
}

// executeTool calls an MCP tool and returns the text result.
func (r *Runner) executeTool(ctx context.Context, tc ToolCall, clients map[string]*mcp.Client) (string, error) {
	client, ok := clients[tc.Name]
	if !ok {
		return "", fmt.Errorf("no MCP client for tool: %s", tc.Name)
	}

	var args map[string]any
	if tc.Arguments != "" {
		if err := json.Unmarshal([]byte(tc.Arguments), &args); err != nil {
			return "", fmt.Errorf("parse tool args: %w", err)
		}
	}

	result, err := client.CallTool(ctx, tc.Name, args)
	if err != nil {
		return "", err
	}

	// Concatenate text content blocks
	var sb strings.Builder
	for _, block := range result.Content {
		if block.Type == "text" {
			sb.WriteString(block.Text)
		}
	}

	if result.IsError {
		return sb.String(), fmt.Errorf("tool error: %s", sb.String())
	}
	return sb.String(), nil
}
