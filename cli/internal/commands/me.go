package commands

import (
	"context"
	"fmt"

	"github.com/juliuswwj/wagent/cli/internal/api"
	"github.com/juliuswwj/wagent/cli/internal/output"
	"github.com/spf13/cobra"
)

func NewMeCmd(getAPI func() *api.Client, printer *output.Printer) *cobra.Command {
	return &cobra.Command{
		Use:   "me",
		Short: "Show current user info",
		RunE: func(cmd *cobra.Command, args []string) error {
			client := getAPI()
			if client.BaseURL == "" {
				return fmt.Errorf("server URL not configured, run 'wagent login' first")
			}
			user, err := client.Me(context.Background())
			if err != nil {
				return err
			}
			printer.Table(
				[]string{"Field", "Value"},
				[][]string{
					{"ID", user.ID},
					{"Email", user.Email},
					{"Name", user.Name},
					{"Role", user.Role},
				},
			)
			return nil
		},
	}
}
