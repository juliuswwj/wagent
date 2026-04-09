package commands

import (
	"context"
	"fmt"

	"github.com/juliuswwj/wagent/cli/internal/api"
	"github.com/juliuswwj/wagent/cli/internal/config"
	"github.com/juliuswwj/wagent/cli/internal/output"
	"github.com/spf13/cobra"
)

func NewLoginCmd(cfg **config.Config, cfgPath *string, printer *output.Printer) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "login",
		Short: "Set server URL and JWT token",
		RunE: func(cmd *cobra.Command, args []string) error {
			server, _ := cmd.Flags().GetString("server")
			token, _ := cmd.Flags().GetString("token")

			if server == "" && (*cfg).Server == "" {
				return fmt.Errorf("--server is required")
			}
			if token == "" && (*cfg).Token == "" {
				return fmt.Errorf("--token is required")
			}
			if server != "" {
				(*cfg).Server = server
			}
			if token != "" {
				(*cfg).Token = token
			}

			// Verify connection
			client := api.New((*cfg).Server, (*cfg).Token)
			if err := client.Health(context.Background()); err != nil {
				return fmt.Errorf("cannot reach server: %w", err)
			}
			user, err := client.Me(context.Background())
			if err != nil {
				return fmt.Errorf("invalid token: %w", err)
			}

			if err := (*cfg).Save(*cfgPath); err != nil {
				return fmt.Errorf("save config: %w", err)
			}

			printer.Success("Logged in as %s (%s)", user.Name, user.Email)
			printer.Dim("Config saved to %s", *cfgPath)
			return nil
		},
	}
	return cmd
}
