package commands

import (
	"context"

	"github.com/juliuswwj/wagent/cli/internal/chat"
	"github.com/juliuswwj/wagent/cli/internal/config"
	"github.com/juliuswwj/wagent/cli/internal/output"
	"github.com/juliuswwj/wagent/cli/internal/ws"
	"github.com/spf13/cobra"
)

func NewChatCmd(getCfg func() *config.Config, printer *output.Printer) *cobra.Command {
	return &cobra.Command{
		Use:   "chat <channel-id>",
		Short: "Interactive chat with a channel",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			cfg := getCfg()
			ctx := context.Background()
			conn, err := ws.Dial(ctx, cfg.Server, cfg.Token)
			if err != nil {
				return err
			}
			defer conn.Close()

			session := chat.NewSession(args[0], conn, printer)
			return session.Run(ctx)
		},
	}
}
