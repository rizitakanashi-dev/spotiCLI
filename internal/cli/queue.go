package cli

import (
	"encoding/json"
	"github.com/rizi/spoticli/internal/config"
	"github.com/spf13/cobra"
)

func queueCommand(load func() (config.Config, error)) *cobra.Command {
	var resume, retry bool
	var cancel, remove string
	cmd := &cobra.Command{Use: "queue", Short: "Inspect or resume the persisted queue", Args: cobra.NoArgs}
	cmd.Flags().BoolVar(&resume, "resume", false, "Process pending items")
	cmd.Flags().BoolVar(&retry, "retry", false, "Retry failed, unavailable and cancelled items")
	cmd.Flags().StringVar(&cancel, "cancel", "", "Cancel item ID, or all")
	cmd.Flags().StringVar(&remove, "remove", "", "Remove item ID")
	cmd.RunE = func(cmd *cobra.Command, args []string) error {
		c, err := load()
		if err != nil {
			return err
		}
		a, err := openApp(c)
		if err != nil {
			return err
		}
		defer a.close()
		if cancel != "" {
			id := cancel
			if id == "all" {
				id = ""
			}
			if err = a.queue.Cancel(id); err != nil {
				return err
			}
		}
		if remove != "" {
			if err = a.queue.Remove(remove); err != nil {
				return err
			}
		}
		if retry {
			if err = a.queue.Retry(); err != nil {
				return err
			}
		}
		if resume || retry {
			a.queue.Start(cmd.Context())
			return waitQueue(cmd.Context(), a.queue, cmd.OutOrStdout())
		}
		enc := json.NewEncoder(cmd.OutOrStdout())
		enc.SetIndent("", "  ")
		return enc.Encode(a.queue.Snapshot())
	}
	return cmd
}
