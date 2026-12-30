package cli

import (
	"fmt"

	"github.com/mochenya/feedsync/internal/update"
	"github.com/spf13/cobra"
)

func (a *command) updateCmd() *cobra.Command {
	var check bool
	c := sub("update", "Update feedsync from GitHub Releases", 0, func(cmd *cobra.Command, _ []string) error {
		result, err := update.Run(cmd.Context(), version, check)
		if err != nil {
			return err
		}
		if a.quiet && a.format == "table" {
			return nil
		}
		msg := fmt.Sprintf("No update available (installed %s, latest %s)", result.Current, result.Latest)
		switch result.Status {
		case "available":
			msg = fmt.Sprintf("feedsync %s -> %s available", result.Current, result.Latest)
		case "updated":
			msg = fmt.Sprintf("Updated feedsync %s -> %s", result.Current, result.Latest)
		}
		return a.emit(result, msg)
	})
	c.Flags().BoolVar(&check, "check", false, "Check for updates without installing")
	return c
}
