package commands

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/juliuswwj/wagent/cli/internal/api"
	"github.com/juliuswwj/wagent/cli/internal/config"
	"github.com/juliuswwj/wagent/cli/internal/output"
	"github.com/juliuswwj/wagent/cli/internal/ws"
	"github.com/spf13/cobra"
)

func NewHistoryCmd(getCfg func() *config.Config, printer *output.Printer) *cobra.Command {
	var limit, offset int

	cmd := &cobra.Command{
		Use:   "history <channel-id>",
		Short: "Show message history for a channel",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			cfg := getCfg()
			ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
			defer cancel()

			conn, err := ws.Dial(ctx, cfg.Server, cfg.Token)
			if err != nil {
				return err
			}
			defer conn.Close()

			payload, _ := json.Marshal(ws.ChatHistoryRequest{
				Limit:  limit,
				Offset: offset,
			})
			msg := &ws.Message{
				Type:      "chat",
				Action:    "history",
				ChannelID: args[0],
				Payload:   payload,
			}

			resp, err := conn.Request(ctx, msg)
			if err != nil {
				return err
			}

			if resp.Type == "system" && resp.Action == "error" {
				var errP ws.SystemErrorPayload
				json.Unmarshal(resp.Payload, &errP)
				return fmt.Errorf("server error (%d): %s", errP.Code, errP.Message)
			}

			var hist ws.ChatHistoryPayload
			if err := json.Unmarshal(resp.Payload, &hist); err != nil {
				return fmt.Errorf("decode history: %w", err)
			}

			if len(hist.Messages) == 0 {
				printer.Dim("No messages")
				return nil
			}

			printer.Dim("Total messages: %d", hist.Total)
			fmt.Println()

			for _, raw := range hist.Messages {
				var m api.Message
				json.Unmarshal(raw, &m)
				ts := time.Unix(m.CreatedAt, 0).Format("15:04:05")
				sender := m.Sender
				if sender == "agent" {
					printer.Info("[%s] %s:", ts, sender)
					printer.StreamChunk(m.Content)
				} else {
					printer.Bold("[%s] %s:", ts, sender)
					fmt.Print(m.Content)
				}
				fmt.Println()
				fmt.Println()
			}
			return nil
		},
	}

	cmd.Flags().IntVar(&limit, "limit", 50, "max messages to fetch")
	cmd.Flags().IntVar(&offset, "offset", 0, "pagination offset")
	return cmd
}
