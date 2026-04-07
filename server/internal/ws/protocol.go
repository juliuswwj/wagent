package ws

import "encoding/json"

// Message is the wire format for all WebSocket communication.
type Message struct {
	ID        string          `json:"id"`
	Type      string          `json:"type"`    // chat, file, system, ack
	Action    string          `json:"action"`  // send, reply, browse, rename, move, delete, read, write, ...
	ChannelID string          `json:"channel_id,omitempty"`
	Payload   json.RawMessage `json:"payload,omitempty"`
	Ts        int64           `json:"ts"`
}

// Chat payloads

type ChatSendPayload struct {
	ContentType string `json:"content_type"` // text, image, video
	Content     string `json:"content"`
}

type ChatReplyPayload struct {
	Sender      string `json:"sender"` // agent
	ContentType string `json:"content_type"`
	Content     string `json:"content"`
	Streaming   bool   `json:"streaming"`
	Done        bool   `json:"done"`
}

type ChatHistoryRequest struct {
	Limit  int `json:"limit"`
	Offset int `json:"offset"`
}

type ChatHistoryPayload struct {
	Messages []json.RawMessage `json:"messages"`
	Total    int               `json:"total"`
}

// File payloads

type FileBrowseRequest struct {
	Path string `json:"path"`
}

type FileBrowsePayload struct {
	Path    string     `json:"path"`
	Entries []FileInfo `json:"entries"`
}

type FileInfo struct {
	Name    string `json:"name"`
	Path    string `json:"path"`
	IsDir   bool   `json:"is_dir"`
	Size    int64  `json:"size"`
	ModTime int64  `json:"mod_time"`
}

type FileRenameRequest struct {
	Path    string `json:"path"`
	NewName string `json:"new_name"`
}

type FileMoveRequest struct {
	Paths   []string `json:"paths"`
	DestDir string   `json:"dest_dir"`
}

type FileDeleteRequest struct {
	Paths []string `json:"paths"`
}

type FileReadRequest struct {
	Path   string `json:"path"`
	Offset int64  `json:"offset"`
	Limit  int64  `json:"limit"` // 0 = entire file
}

type FileReadPayload struct {
	Path    string `json:"path"`
	Data    string `json:"data"` // base64 for binary, plain for text
	Offset  int64  `json:"offset"`
	Total   int64  `json:"total"`
	Done    bool   `json:"done"`
}

type FileWriteRequest struct {
	Path string `json:"path"`
	Data string `json:"data"`
	Done bool   `json:"done"`
}

type FileProgressPayload struct {
	RequestID string  `json:"request_id"`
	Progress  float64 `json:"progress"` // 0.0 - 1.0
	Done      bool    `json:"done"`
}

// System payloads

type SystemErrorPayload struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

type SystemSyncPayload struct {
	Entity   string          `json:"entity"` // channel, message
	Action   string          `json:"action"` // created, updated, deleted
	Data     json.RawMessage `json:"data"`
}
