package model

// User represents an authenticated user.
type User struct {
	ID        string `json:"id"`
	Email     string `json:"email"`
	Name      string `json:"name"`
	AvatarURL string `json:"avatar_url"`
	Role      string `json:"role"` // admin, user, viewer
	CreatedAt int64  `json:"created_at"`
}

// Channel represents an agent conversation channel.
type Channel struct {
	ID          string       `json:"id"`
	Name        string       `json:"name"`
	AgentConfig *AgentConfig `json:"agent_config,omitempty"`
	OwnerID     string       `json:"owner_id"`
	CreatedAt   int64        `json:"created_at"`
}

// AgentConfig holds per-channel agent settings.
type AgentConfig struct {
	SystemPrompt string      `json:"system_prompt"`
	MCPTools     []MCPTool   `json:"mcp_tools"`
	LLMName      string      `json:"llm_name"` // references config LLM by name
}

// MCPTool describes an MCP server connection.
type MCPTool struct {
	Name      string `json:"name"`
	Transport string `json:"transport"` // stdio, unix, http
	Command   string `json:"command,omitempty"`   // for stdio
	Args      []string `json:"args,omitempty"`    // for stdio
	Socket    string `json:"socket,omitempty"`    // for unix
	URL       string `json:"url,omitempty"`       // for http
}

// ChannelMember links a user to a channel with a role.
type ChannelMember struct {
	ChannelID string `json:"channel_id"`
	UserID    string `json:"user_id"`
	Role      string `json:"role"` // owner, member, viewer
}

// Message represents a chat message in a channel.
type Message struct {
	ID          string `json:"id"`
	ChannelID   string `json:"channel_id"`
	Sender      string `json:"sender"` // user_id or "agent"
	ContentType string `json:"content_type"` // text, image, video, file
	Content     string `json:"content"`
	CreatedAt   int64  `json:"created_at"`
}

// FilePermission defines a user's access to a filesystem path prefix.
type FilePermission struct {
	ID         int64    `json:"id"`
	UserID     string   `json:"user_id"`
	PathPrefix string   `json:"path_prefix"`
	Actions    []string `json:"actions"` // read, write, delete
}
