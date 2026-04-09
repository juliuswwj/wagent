package commands

import (
	"context"
	"fmt"
	"os"
	"path/filepath"

	"github.com/juliuswwj/wagent/cli/internal/api"
	"github.com/juliuswwj/wagent/cli/internal/output"
	"github.com/spf13/cobra"
)

func NewDownloadCmd(getAPI func() *api.Client, printer *output.Printer) *cobra.Command {
	return &cobra.Command{
		Use:   "download <remote-path> [local-path]",
		Short: "Download a file via HTTP media streaming",
		Args:  cobra.RangeArgs(1, 2),
		RunE: func(cmd *cobra.Command, args []string) error {
			remotePath := args[0]
			localPath := filepath.Base(remotePath)
			if len(args) > 1 {
				localPath = args[1]
			}

			f, err := os.Create(localPath)
			if err != nil {
				return fmt.Errorf("create local file: %w", err)
			}
			defer f.Close()

			printer.Info("Downloading %s → %s", remotePath, localPath)
			if err := getAPI().Download(context.Background(), remotePath, f); err != nil {
				os.Remove(localPath)
				return err
			}

			info, _ := f.Stat()
			printer.Success("Downloaded %d bytes", info.Size())
			return nil
		},
	}
}
