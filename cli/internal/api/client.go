package api

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
)

// Model types (mirroring server JSON wire format)

type User struct {
	ID        string `json:"id"`
	Email     string `json:"email"`
	Name      string `json:"name"`
	AvatarURL string `json:"avatar_url"`
	Role      string `json:"role"`
	CreatedAt int64  `json:"created_at"`
}

type Channel struct {
	ID          string       `json:"id"`
	Name        string       `json:"name"`
	AgentConfig *AgentConfig `json:"agent_config,omitempty"`
	OwnerID     string       `json:"owner_id"`
	CreatedAt   int64        `json:"created_at"`
}

type AgentConfig struct {
	SystemPrompt string    `json:"system_prompt"`
	MCPTools     []MCPTool `json:"mcp_tools"`
	LLMName      string    `json:"llm_name"`
}

type MCPTool struct {
	Name      string   `json:"name"`
	Transport string   `json:"transport"`
	Command   string   `json:"command,omitempty"`
	Args      []string `json:"args,omitempty"`
	Socket    string   `json:"socket,omitempty"`
	URL       string   `json:"url,omitempty"`
}

type Message struct {
	ID          string `json:"id"`
	ChannelID   string `json:"channel_id"`
	Sender      string `json:"sender"`
	ContentType string `json:"content_type"`
	Content     string `json:"content"`
	CreatedAt   int64  `json:"created_at"`
}

// Client is the REST API client.

type Client struct {
	BaseURL    string
	Token      string
	HTTPClient *http.Client
}

func New(baseURL, token string) *Client {
	return &Client{
		BaseURL:    strings.TrimRight(baseURL, "/"),
		Token:      token,
		HTTPClient: &http.Client{},
	}
}

func (c *Client) do(ctx context.Context, method, path string, body io.Reader) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, method, c.BaseURL+path, body)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+c.Token)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	return c.HTTPClient.Do(req)
}

func (c *Client) Health(ctx context.Context) error {
	resp, err := c.do(ctx, "GET", "/health", nil)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return fmt.Errorf("health check failed: HTTP %d", resp.StatusCode)
	}
	return nil
}

func (c *Client) Me(ctx context.Context) (*User, error) {
	resp, err := c.do(ctx, "GET", "/api/me", nil)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return nil, fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	var u User
	return &u, json.NewDecoder(resp.Body).Decode(&u)
}

func (c *Client) ListChannels(ctx context.Context) ([]Channel, error) {
	resp, err := c.do(ctx, "GET", "/api/channels", nil)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return nil, fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	var channels []Channel
	return channels, json.NewDecoder(resp.Body).Decode(&channels)
}

func (c *Client) GetChannel(ctx context.Context, id string) (*Channel, error) {
	resp, err := c.do(ctx, "GET", "/api/channels/"+id, nil)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return nil, fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	var ch Channel
	return &ch, json.NewDecoder(resp.Body).Decode(&ch)
}

type CreateChannelInput struct {
	Name        string       `json:"name"`
	AgentConfig *AgentConfig `json:"agent_config,omitempty"`
}

func (c *Client) CreateChannel(ctx context.Context, input *CreateChannelInput) (*Channel, error) {
	data, _ := json.Marshal(input)
	resp, err := c.do(ctx, "POST", "/api/channels", strings.NewReader(string(data)))
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 201 {
		body, _ := io.ReadAll(resp.Body)
		return nil, fmt.Errorf("HTTP %d: %s", resp.StatusCode, string(body))
	}
	var ch Channel
	return &ch, json.NewDecoder(resp.Body).Decode(&ch)
}

func (c *Client) AddMember(ctx context.Context, channelID, userID, role string) error {
	data, _ := json.Marshal(map[string]string{"user_id": userID, "role": role})
	resp, err := c.do(ctx, "POST", "/api/channels/"+channelID+"/members", strings.NewReader(string(data)))
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 204 {
		body, _ := io.ReadAll(resp.Body)
		return fmt.Errorf("HTTP %d: %s", resp.StatusCode, string(body))
	}
	return nil
}

func (c *Client) Download(ctx context.Context, remotePath string, w io.Writer) error {
	u := c.BaseURL + "/media/stream?path=" + url.QueryEscape(remotePath)
	req, err := http.NewRequestWithContext(ctx, "GET", u, nil)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+c.Token)
	resp, err := c.HTTPClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		body, _ := io.ReadAll(resp.Body)
		return fmt.Errorf("HTTP %d: %s", resp.StatusCode, string(body))
	}
	_, err = io.Copy(w, resp.Body)
	return err
}
