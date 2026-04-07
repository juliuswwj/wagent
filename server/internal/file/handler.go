package file

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"time"

	"github.com/anthropics/wagent/internal/ws"
)

// Handler processes file-type WebSocket messages.
type Handler struct {
	service *Service
}

// NewHandler creates a file message handler.
func NewHandler(svc *Service) *Handler {
	return &Handler{service: svc}
}

// Handle routes file actions.
func (h *Handler) Handle(client *ws.Client, msg *ws.Message) error {
	switch msg.Action {
	case "browse":
		return h.handleBrowse(client, msg)
	case "rename":
		return h.handleRename(client, msg)
	case "move":
		return h.handleMove(client, msg)
	case "delete":
		return h.handleDelete(client, msg)
	case "read":
		return h.handleRead(client, msg)
	case "write":
		return h.handleWrite(client, msg)
	case "roots":
		return h.handleRoots(client, msg)
	default:
		return fmt.Errorf("unknown file action: %s", msg.Action)
	}
}

func (h *Handler) handleRoots(client *ws.Client, msg *ws.Message) error {
	roots, err := h.service.ListRoots(client.Ctx(), client.UserID)
	if err != nil {
		return err
	}
	payload, _ := json.Marshal(roots)
	client.Send(&ws.Message{
		ID:      msg.ID,
		Type:    "file",
		Action:  "roots",
		Payload: payload,
		Ts:      time.Now().Unix(),
	})
	return nil
}

func (h *Handler) handleBrowse(client *ws.Client, msg *ws.Message) error {
	var req ws.FileBrowseRequest
	if err := json.Unmarshal(msg.Payload, &req); err != nil {
		return fmt.Errorf("invalid browse request: %w", err)
	}

	entries, err := h.service.Browse(client.Ctx(), client.UserID, req.Path)
	if err != nil {
		return err
	}

	// Convert to ws.FileInfo
	var wsEntries []ws.FileInfo
	for _, e := range entries {
		wsEntries = append(wsEntries, ws.FileInfo{
			Name:    e.Name,
			Path:    e.Path,
			IsDir:   e.IsDir,
			Size:    e.Size,
			ModTime: e.ModTime,
		})
	}

	payload, _ := json.Marshal(ws.FileBrowsePayload{
		Path:    req.Path,
		Entries: wsEntries,
	})
	client.Send(&ws.Message{
		ID:      msg.ID,
		Type:    "file",
		Action:  "browse",
		Payload: payload,
		Ts:      time.Now().Unix(),
	})
	return nil
}

func (h *Handler) handleRename(client *ws.Client, msg *ws.Message) error {
	var req ws.FileRenameRequest
	if err := json.Unmarshal(msg.Payload, &req); err != nil {
		return fmt.Errorf("invalid rename request: %w", err)
	}
	if err := h.service.Rename(client.Ctx(), client.UserID, req.Path, req.NewName); err != nil {
		return err
	}
	h.sendAck(client, msg.ID)
	return nil
}

func (h *Handler) handleMove(client *ws.Client, msg *ws.Message) error {
	var req ws.FileMoveRequest
	if err := json.Unmarshal(msg.Payload, &req); err != nil {
		return fmt.Errorf("invalid move request: %w", err)
	}
	if err := h.service.Move(client.Ctx(), client.UserID, req.Paths, req.DestDir); err != nil {
		return err
	}
	h.sendAck(client, msg.ID)
	return nil
}

func (h *Handler) handleDelete(client *ws.Client, msg *ws.Message) error {
	var req ws.FileDeleteRequest
	if err := json.Unmarshal(msg.Payload, &req); err != nil {
		return fmt.Errorf("invalid delete request: %w", err)
	}
	if err := h.service.Delete(client.Ctx(), client.UserID, req.Paths); err != nil {
		return err
	}
	h.sendAck(client, msg.ID)
	return nil
}

func (h *Handler) handleRead(client *ws.Client, msg *ws.Message) error {
	var req ws.FileReadRequest
	if err := json.Unmarshal(msg.Payload, &req); err != nil {
		return fmt.Errorf("invalid read request: %w", err)
	}

	offset := req.Offset
	chunkSize := req.Limit
	if chunkSize <= 0 {
		chunkSize = 1 << 20 // 1MB default
	}

	// Read in chunks, sending progress
	for {
		data, totalSize, err := h.service.ReadFile(client.Ctx(), client.UserID, req.Path, offset, chunkSize)
		if err != nil {
			return err
		}

		done := offset+int64(len(data)) >= totalSize || len(data) == 0

		// Encode data: base64 for binary, plain for text
		var encoded string
		if IsTextFile(req.Path) {
			encoded = string(data)
		} else {
			encoded = base64.StdEncoding.EncodeToString(data)
		}

		payload, _ := json.Marshal(ws.FileReadPayload{
			Path:   req.Path,
			Data:   encoded,
			Offset: offset,
			Total:  totalSize,
			Done:   done,
		})
		client.Send(&ws.Message{
			ID:      msg.ID,
			Type:    "file",
			Action:  "read",
			Payload: payload,
			Ts:      time.Now().Unix(),
		})

		if done {
			break
		}
		offset += int64(len(data))
	}
	return nil
}

func (h *Handler) handleWrite(client *ws.Client, msg *ws.Message) error {
	var req ws.FileWriteRequest
	if err := json.Unmarshal(msg.Payload, &req); err != nil {
		return fmt.Errorf("invalid write request: %w", err)
	}

	// Decode data
	var data []byte
	if IsTextFile(req.Path) {
		data = []byte(req.Data)
	} else {
		var err error
		data, err = base64.StdEncoding.DecodeString(req.Data)
		if err != nil {
			return fmt.Errorf("invalid base64 data: %w", err)
		}
	}

	// First chunk creates/truncates, subsequent chunks append
	append_ := !req.Done && req.Data != ""

	if err := h.service.WriteFile(client.Ctx(), client.UserID, req.Path, data, append_); err != nil {
		return err
	}

	// Send progress
	payload, _ := json.Marshal(ws.FileProgressPayload{
		RequestID: msg.ID,
		Progress:  1.0,
		Done:      req.Done,
	})
	client.Send(&ws.Message{
		ID:      msg.ID,
		Type:    "file",
		Action:  "progress",
		Payload: payload,
		Ts:      time.Now().Unix(),
	})
	return nil
}

func (h *Handler) sendAck(client *ws.Client, reqID string) {
	client.Send(&ws.Message{
		ID:   reqID,
		Type: "ack",
		Ts:   time.Now().Unix(),
	})
}

