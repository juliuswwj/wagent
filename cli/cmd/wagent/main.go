package main

import (
	"fmt"
	"os"

	"github.com/juliuswwj/wagent/cli/internal/api"
	"github.com/juliuswwj/wagent/cli/internal/commands"
	"github.com/juliuswwj/wagent/cli/internal/config"
	"github.com/juliuswwj/wagent/cli/internal/output"
	"github.com/spf13/cobra"
)

func main() {
	var (
		cfgPath string
		cfg     *config.Config
		noColor bool
	)

	printer := output.NewPrinter(false)

	root := &cobra.Command{
		Use:   "wagent",
		Short: "WAgent CLI client",
		PersistentPreRunE: func(cmd *cobra.Command, args []string) error {
			printer = output.NewPrinter(noColor)
			var err error
			cfg, err = config.Load(cfgPath)
			if err != nil {
				return fmt.Errorf("load config: %w", err)
			}
			// Flag overrides
			if s, _ := cmd.Flags().GetString("server"); s != "" {
				cfg.Server = s
			}
			if t, _ := cmd.Flags().GetString("token"); t != "" {
				cfg.Token = t
			}
			return nil
		},
		SilenceUsage: true,
	}

	root.PersistentFlags().StringVar(&cfgPath, "config", config.DefaultPath(), "config file path")
	root.PersistentFlags().String("server", "", "server URL (overrides config)")
	root.PersistentFlags().String("token", "", "JWT token (overrides config)")
	root.PersistentFlags().BoolVar(&noColor, "no-color", false, "disable color output")

	getCfg := func() *config.Config { return cfg }
	getAPI := func() *api.Client { return api.New(cfg.Server, cfg.Token) }

	root.AddCommand(
		commands.NewLoginCmd(&cfg, &cfgPath, printer),
		commands.NewMeCmd(getAPI, printer),
		commands.NewChannelCmd(getAPI, printer),
		commands.NewChatCmd(getCfg, printer),
		commands.NewHistoryCmd(getCfg, printer),
		commands.NewFileCmd(getCfg, printer),
		commands.NewDownloadCmd(getAPI, printer),
		commands.NewUploadCmd(getCfg, printer),
	)

	if err := root.Execute(); err != nil {
		os.Exit(1)
	}
}
