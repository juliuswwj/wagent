package commands

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/juliuswwj/wagent/cli/internal/config"
	"github.com/juliuswwj/wagent/cli/internal/output"
	"github.com/juliuswwj/wagent/cli/internal/ws"
	"github.com/spf13/cobra"
)

const chunkSize = 1 << 20 // 1MB

func NewUploadCmd(getCfg func() *config.Config, printer *output.Printer) *cobra.Command {
	return &cobra.Command{
		Use:   "upload <local-path> <remote-path>",
		Short: "Upload a file via WebSocket",
		Args:  cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			localPath := args[0]
			remotePath := args[1]

			f, err := os.Open(localPath)
			if err != nil {
				return fmt.Errorf("open local file: %w", err)
			}
			defer f.Close()

			info, _ := f.Stat()
			isText := isTextFile(localPath)

			cfg := getCfg()
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
			defer cancel()

			conn, err := ws.Dial(ctx, cfg.Server, cfg.Token)
			if err != nil {
				return err
			}
			defer conn.Close()

			printer.Info("Uploading %s → %s (%d bytes)", localPath, remotePath, info.Size())

			// Read all chunks first to know which is last.
			// Server logic: Done=true → create/truncate, Done=false → append.
			// For correct behavior:
			//   - Single chunk file: send with Done=true (create + write all data)
			//   - Multi chunk file: first chunk Done=true (create/truncate), rest Done=false (append)
			buf := make([]byte, chunkSize)
			sent := int64(0)
			chunkNum := 0
			for {
				n, readErr := f.Read(buf)
				if n > 0 {
					var data string
					if isText {
						data = string(buf[:n])
					} else {
						data = base64.StdEncoding.EncodeToString(buf[:n])
					}
					sent += int64(n)
					chunkNum++

					// First chunk: Done=true to create/truncate the file
					// Subsequent chunks: Done=false to append
					done := (chunkNum == 1)

					payload, _ := json.Marshal(ws.FileWriteRequest{
						Path: remotePath,
						Data: data,
						Done: done,
					})
					resp, err := conn.Request(ctx, &ws.Message{
						Type:    "file",
						Action:  "write",
						Payload: payload,
					})
					if err != nil {
						return fmt.Errorf("write chunk: %w", err)
					}
					if resp.Type == "system" {
						return sysErr(resp)
					}

					pct := float64(sent) / float64(info.Size()) * 100
					printer.Dim("  %d/%d bytes (%.0f%%)", sent, info.Size(), pct)
				}
				if readErr == io.EOF {
					break
				}
				if readErr != nil {
					return fmt.Errorf("read file: %w", readErr)
				}
			}

			printer.Success("Upload complete: %d bytes", sent)
			return nil
		},
	}
}

var textExts = map[string]bool{
	".txt": true, ".md": true, ".json": true, ".yaml": true, ".yml": true,
	".xml": true, ".html": true, ".css": true, ".js": true, ".ts": true,
	".go": true, ".py": true, ".rs": true, ".java": true, ".c": true,
	".h": true, ".cpp": true, ".sh": true, ".bash": true, ".toml": true,
	".ini": true, ".cfg": true, ".conf": true, ".log": true, ".csv": true,
	".dart": true, ".swift": true, ".kt": true, ".rb": true, ".php": true,
	".sql": true, ".env": true,
}

func isTextFile(name string) bool {
	ext := strings.ToLower(filepath.Ext(name))
	return textExts[ext]
}
