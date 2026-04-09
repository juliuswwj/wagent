package commands

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/juliuswwj/wagent/cli/internal/config"
	"github.com/juliuswwj/wagent/cli/internal/output"
	"github.com/juliuswwj/wagent/cli/internal/ws"
	"github.com/spf13/cobra"
)

func NewFileCmd(getCfg func() *config.Config, printer *output.Printer) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "file",
		Short: "File operations",
	}

	dialWS := func(ctx context.Context) (*ws.Conn, error) {
		cfg := getCfg()
		return ws.Dial(ctx, cfg.Server, cfg.Token)
	}

	// roots
	rootsCmd := &cobra.Command{
		Use:   "roots",
		Short: "List file root directories",
		RunE: func(cmd *cobra.Command, args []string) error {
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			conn, err := dialWS(ctx)
			if err != nil {
				return err
			}
			defer conn.Close()

			resp, err := conn.Request(ctx, &ws.Message{
				Type:   "file",
				Action: "roots",
			})
			if err != nil {
				return err
			}
			if resp.Type == "system" {
				return sysErr(resp)
			}
			// Roots payload is an array directly
			var roots []struct {
				Name string `json:"name"`
				Path string `json:"path"`
			}
			json.Unmarshal(resp.Payload, &roots)
			var rows [][]string
			for _, r := range roots {
				rows = append(rows, []string{r.Name, r.Path})
			}
			printer.Table([]string{"Name", "Path"}, rows)
			return nil
		},
	}

	// ls
	lsCmd := &cobra.Command{
		Use:   "ls <path>",
		Short: "List directory contents",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			conn, err := dialWS(ctx)
			if err != nil {
				return err
			}
			defer conn.Close()

			payload, _ := json.Marshal(ws.FileBrowseRequest{Path: args[0]})
			resp, err := conn.Request(ctx, &ws.Message{
				Type:    "file",
				Action:  "browse",
				Payload: payload,
			})
			if err != nil {
				return err
			}
			if resp.Type == "system" {
				return sysErr(resp)
			}
			var browse ws.FileBrowsePayload
			json.Unmarshal(resp.Payload, &browse)

			var rows [][]string
			for _, e := range browse.Entries {
				typ := "file"
				if e.IsDir {
					typ = "dir"
				}
				size := fmt.Sprintf("%d", e.Size)
				mod := time.Unix(e.ModTime, 0).Format("2006-01-02 15:04")
				rows = append(rows, []string{typ, e.Name, size, mod, e.Path})
			}
			printer.Table([]string{"Type", "Name", "Size", "Modified", "Path"}, rows)
			return nil
		},
	}

	// cat
	catCmd := &cobra.Command{
		Use:   "cat <path>",
		Short: "Read and display file contents",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			defer cancel()
			conn, err := dialWS(ctx)
			if err != nil {
				return err
			}
			defer conn.Close()

			payload, _ := json.Marshal(ws.FileReadRequest{Path: args[0]})
			return conn.RequestMulti(ctx, &ws.Message{
				Type:    "file",
				Action:  "read",
				Payload: payload,
			}, func(msg *ws.Message) bool {
				if msg.Type == "system" {
					printer.Error("%s", string(msg.Payload))
					return false
				}
				var rp ws.FileReadPayload
				json.Unmarshal(msg.Payload, &rp)
				fmt.Print(rp.Data)
				return !rp.Done
			})
		},
	}

	// rename
	renameCmd := &cobra.Command{
		Use:   "rename <path> <new-name>",
		Short: "Rename a file or directory",
		Args:  cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			conn, err := dialWS(ctx)
			if err != nil {
				return err
			}
			defer conn.Close()

			payload, _ := json.Marshal(ws.FileRenameRequest{Path: args[0], NewName: args[1]})
			resp, err := conn.Request(ctx, &ws.Message{
				Type:    "file",
				Action:  "rename",
				Payload: payload,
			})
			if err != nil {
				return err
			}
			if resp.Type == "system" {
				return sysErr(resp)
			}
			printer.Success("Renamed %s → %s", args[0], args[1])
			return nil
		},
	}

	// mv
	mvCmd := &cobra.Command{
		Use:   "mv <paths...> <dest-dir>",
		Short: "Move files to a directory",
		Args:  cobra.MinimumNArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			conn, err := dialWS(ctx)
			if err != nil {
				return err
			}
			defer conn.Close()

			paths := args[:len(args)-1]
			dest := args[len(args)-1]
			payload, _ := json.Marshal(ws.FileMoveRequest{Paths: paths, DestDir: dest})
			resp, err := conn.Request(ctx, &ws.Message{
				Type:    "file",
				Action:  "move",
				Payload: payload,
			})
			if err != nil {
				return err
			}
			if resp.Type == "system" {
				return sysErr(resp)
			}
			printer.Success("Moved %d file(s) to %s", len(paths), dest)
			return nil
		},
	}

	// rm
	rmCmd := &cobra.Command{
		Use:   "rm <paths...>",
		Short: "Delete files or directories",
		Args:  cobra.MinimumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			conn, err := dialWS(ctx)
			if err != nil {
				return err
			}
			defer conn.Close()

			payload, _ := json.Marshal(ws.FileDeleteRequest{Paths: args})
			resp, err := conn.Request(ctx, &ws.Message{
				Type:    "file",
				Action:  "delete",
				Payload: payload,
			})
			if err != nil {
				return err
			}
			if resp.Type == "system" {
				return sysErr(resp)
			}
			printer.Success("Deleted %d item(s)", len(args))
			return nil
		},
	}

	cmd.AddCommand(rootsCmd, lsCmd, catCmd, renameCmd, mvCmd, rmCmd)
	return cmd
}

func sysErr(msg *ws.Message) error {
	var ep ws.SystemErrorPayload
	json.Unmarshal(msg.Payload, &ep)
	return fmt.Errorf("server error (%d): %s", ep.Code, ep.Message)
}
