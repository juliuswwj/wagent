package ws

import (
	"encoding/json"
	"testing"
)

func TestMessage_JSON_RoundTrip(t *testing.T) {
	payload, _ := json.Marshal(ChatSendPayload{
		ContentType: "text",
		Content:     "hello world",
	})
	msg := Message{
		ID:        "msg-001",
		Type:      "chat",
		Action:    "send",
		ChannelID: "ch-001",
		Payload:   payload,
		Ts:        1700000000,
	}

	data, err := json.Marshal(msg)
	if err != nil {
		t.Fatalf("Marshal: %v", err)
	}

	var got Message
	if err := json.Unmarshal(data, &got); err != nil {
		t.Fatalf("Unmarshal: %v", err)
	}

	if got.ID != msg.ID {
		t.Errorf("ID = %q, want %q", got.ID, msg.ID)
	}
	if got.Type != msg.Type {
		t.Errorf("Type = %q, want %q", got.Type, msg.Type)
	}
	if got.Action != msg.Action {
		t.Errorf("Action = %q, want %q", got.Action, msg.Action)
	}
	if got.ChannelID != msg.ChannelID {
		t.Errorf("ChannelID = %q, want %q", got.ChannelID, msg.ChannelID)
	}
	if got.Ts != msg.Ts {
		t.Errorf("Ts = %d, want %d", got.Ts, msg.Ts)
	}

	var gotPayload ChatSendPayload
	if err := json.Unmarshal(got.Payload, &gotPayload); err != nil {
		t.Fatalf("Unmarshal payload: %v", err)
	}
	if gotPayload.Content != "hello world" {
		t.Errorf("Content = %q", gotPayload.Content)
	}
}

func TestMessage_OmitEmptyFields(t *testing.T) {
	msg := Message{
		ID:   "msg-001",
		Type: "system",
		Ts:   1700000000,
	}
	data, _ := json.Marshal(msg)
	var raw map[string]interface{}
	json.Unmarshal(data, &raw)

	if _, ok := raw["channel_id"]; ok {
		t.Error("channel_id should be omitted when empty")
	}
	if _, ok := raw["payload"]; ok {
		t.Error("payload should be omitted when nil")
	}
}

func TestChatReplyPayload_Streaming(t *testing.T) {
	p := ChatReplyPayload{
		Sender:      "agent",
		ContentType: "text",
		Content:     "thinking...",
		Streaming:   true,
		Done:        false,
	}
	data, _ := json.Marshal(p)
	var got ChatReplyPayload
	json.Unmarshal(data, &got)

	if !got.Streaming {
		t.Error("Streaming should be true")
	}
	if got.Done {
		t.Error("Done should be false")
	}
	if got.Sender != "agent" {
		t.Errorf("Sender = %q", got.Sender)
	}
}

func TestFileBrowsePayload_JSON(t *testing.T) {
	p := FileBrowsePayload{
		Path: "/data/docs",
		Entries: []FileInfo{
			{Name: "readme.md", Path: "/data/docs/readme.md", IsDir: false, Size: 1024, ModTime: 1700000000},
			{Name: "images", Path: "/data/docs/images", IsDir: true, Size: 0, ModTime: 1700000000},
		},
	}
	data, err := json.Marshal(p)
	if err != nil {
		t.Fatalf("Marshal: %v", err)
	}

	var got FileBrowsePayload
	if err := json.Unmarshal(data, &got); err != nil {
		t.Fatalf("Unmarshal: %v", err)
	}
	if len(got.Entries) != 2 {
		t.Fatalf("len(Entries) = %d", len(got.Entries))
	}
	if got.Entries[0].Name != "readme.md" || got.Entries[0].IsDir {
		t.Errorf("entry[0] = %+v", got.Entries[0])
	}
	if got.Entries[1].Name != "images" || !got.Entries[1].IsDir {
		t.Errorf("entry[1] = %+v", got.Entries[1])
	}
}

func TestFileProgressPayload_JSON(t *testing.T) {
	p := FileProgressPayload{
		RequestID: "req-001",
		Progress:  0.75,
		Done:      false,
	}
	data, _ := json.Marshal(p)
	var got FileProgressPayload
	json.Unmarshal(data, &got)

	if got.Progress != 0.75 {
		t.Errorf("Progress = %f", got.Progress)
	}
	if got.Done {
		t.Error("Done should be false")
	}
}

func TestSystemErrorPayload_JSON(t *testing.T) {
	p := SystemErrorPayload{Code: 404, Message: "not found"}
	data, _ := json.Marshal(p)
	var got SystemErrorPayload
	json.Unmarshal(data, &got)

	if got.Code != 404 {
		t.Errorf("Code = %d", got.Code)
	}
	if got.Message != "not found" {
		t.Errorf("Message = %q", got.Message)
	}
}

func TestSystemSyncPayload_JSON(t *testing.T) {
	innerData, _ := json.Marshal(map[string]string{"id": "ch1", "name": "General"})
	p := SystemSyncPayload{
		Entity: "channel",
		Action: "created",
		Data:   innerData,
	}
	data, _ := json.Marshal(p)
	var got SystemSyncPayload
	json.Unmarshal(data, &got)

	if got.Entity != "channel" {
		t.Errorf("Entity = %q", got.Entity)
	}
	if got.Action != "created" {
		t.Errorf("Action = %q", got.Action)
	}

	var inner map[string]string
	json.Unmarshal(got.Data, &inner)
	if inner["id"] != "ch1" {
		t.Errorf("inner id = %q", inner["id"])
	}
}

func TestFileReadPayload_JSON(t *testing.T) {
	p := FileReadPayload{
		Path:   "/data/test.txt",
		Data:   "SGVsbG8=",
		Offset: 0,
		Total:  5,
		Done:   true,
	}
	data, _ := json.Marshal(p)
	var got FileReadPayload
	json.Unmarshal(data, &got)

	if got.Path != "/data/test.txt" {
		t.Errorf("Path = %q", got.Path)
	}
	if !got.Done {
		t.Error("Done should be true")
	}
	if got.Total != 5 {
		t.Errorf("Total = %d", got.Total)
	}
}

func TestFileMoveRequest_JSON(t *testing.T) {
	r := FileMoveRequest{
		Paths:   []string{"/a/1.txt", "/a/2.txt"},
		DestDir: "/b",
	}
	data, _ := json.Marshal(r)
	var got FileMoveRequest
	json.Unmarshal(data, &got)

	if len(got.Paths) != 2 {
		t.Fatalf("len(Paths) = %d", len(got.Paths))
	}
	if got.DestDir != "/b" {
		t.Errorf("DestDir = %q", got.DestDir)
	}
}
