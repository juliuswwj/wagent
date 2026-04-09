package commands

import (
	"context"
	"fmt"
	"time"

	"github.com/juliuswwj/wagent/cli/internal/api"
	"github.com/juliuswwj/wagent/cli/internal/output"
	"github.com/spf13/cobra"
)

func NewChannelCmd(getAPI func() *api.Client, printer *output.Printer) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "channel",
		Short: "Manage channels",
	}

	// list
	listCmd := &cobra.Command{
		Use:   "list",
		Short: "List channels",
		RunE: func(cmd *cobra.Command, args []string) error {
			channels, err := getAPI().ListChannels(context.Background())
			if err != nil {
				return err
			}
			var rows [][]string
			for _, ch := range channels {
				llm := ""
				if ch.AgentConfig != nil {
					llm = ch.AgentConfig.LLMName
				}
				rows = append(rows, []string{
					ch.ID, ch.Name, ch.OwnerID, llm,
					time.Unix(ch.CreatedAt, 0).Format("2006-01-02 15:04"),
				})
			}
			printer.Table([]string{"ID", "Name", "Owner", "LLM", "Created"}, rows)
			return nil
		},
	}

	// create
	createCmd := &cobra.Command{
		Use:   "create",
		Short: "Create a channel",
		RunE: func(cmd *cobra.Command, args []string) error {
			name, _ := cmd.Flags().GetString("name")
			if name == "" {
				return fmt.Errorf("--name is required")
			}
			input := &api.CreateChannelInput{Name: name}

			llm, _ := cmd.Flags().GetString("llm")
			prompt, _ := cmd.Flags().GetString("system-prompt")
			if llm != "" || prompt != "" {
				input.AgentConfig = &api.AgentConfig{
					LLMName:      llm,
					SystemPrompt: prompt,
				}
			}

			ch, err := getAPI().CreateChannel(context.Background(), input)
			if err != nil {
				return err
			}
			printer.Success("Created channel: %s (%s)", ch.Name, ch.ID)
			return nil
		},
	}
	createCmd.Flags().String("name", "", "channel name")
	createCmd.Flags().String("llm", "", "LLM provider name")
	createCmd.Flags().String("system-prompt", "", "agent system prompt")

	// info
	infoCmd := &cobra.Command{
		Use:   "info <channel-id>",
		Short: "Show channel details",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			ch, err := getAPI().GetChannel(context.Background(), args[0])
			if err != nil {
				return err
			}
			printer.JSON(ch)
			return nil
		},
	}

	// add-member
	addMemberCmd := &cobra.Command{
		Use:   "add-member <channel-id>",
		Short: "Add a member to a channel",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			userID, _ := cmd.Flags().GetString("user-id")
			role, _ := cmd.Flags().GetString("role")
			if userID == "" {
				return fmt.Errorf("--user-id is required")
			}
			if role == "" {
				role = "member"
			}
			if err := getAPI().AddMember(context.Background(), args[0], userID, role); err != nil {
				return err
			}
			printer.Success("Added user %s as %s", userID, role)
			return nil
		},
	}
	addMemberCmd.Flags().String("user-id", "", "user ID to add")
	addMemberCmd.Flags().String("role", "member", "member role")

	cmd.AddCommand(listCmd, createCmd, infoCmd, addMemberCmd)
	return cmd
}
