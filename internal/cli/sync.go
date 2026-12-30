package cli

import (
	"fmt"
	"time"

	"github.com/mochenya/feedsync/internal/app"
	"github.com/mochenya/feedsync/internal/config"
	"github.com/mochenya/feedsync/internal/model"
	"github.com/spf13/cobra"
)

func selectors(cmd *cobra.Command, sel *model.Selector) {
	cmd.Flags().StringArrayVar(&sel.Feeds, "feed", nil, "Select a feed by name (repeatable)")
	cmd.Flags().StringArrayVar(&sel.Groups, "group", nil, "Select a group by name (repeatable)")
}

func (a *command) syncCmd() *cobra.Command {
	var opt app.Options
	var sel model.Selector
	var timeout time.Duration
	var concurrency int
	cmd := sub("sync", "Synchronize selected feeds or all active feeds", 0, func(cmd *cobra.Command, _ []string) error {
		if !cmd.Flags().Changed("wait") {
			opt.Wait = time.Duration(a.cfg.Sync.LockTimeout)
		}
		if cmd.Flags().Changed("timeout") {
			a.cfg.Sync.CommandTimeout = config.Duration(timeout)
		}
		if cmd.Flags().Changed("concurrency") {
			a.cfg.Sync.Concurrency = concurrency
		}
		if a.cfg.Sync.Concurrency < 1 || opt.Wait < 0 || timeout < 0 {
			return invalid("expected positive concurrency and nonnegative timeouts")
		}
		return a.runSync(cmd, sel, opt)
	})
	selectors(cmd, &sel)
	f := cmd.Flags()
	f.BoolVar(&opt.Force, "force", false, "Bypass freshness and local failure backoff")
	f.BoolVar(&opt.Refresh, "refresh", false, "Fetch unconditionally and reparse")
	f.DurationVar(&opt.Wait, "wait", 10*time.Second, "Maximum wait for another sync of the same feed")
	f.DurationVar(&timeout, "timeout", 0, "Overall batch timeout (0 disables)")
	f.IntVar(&concurrency, "concurrency", 8, "Maximum concurrent requests")
	return cmd
}

func (a *command) runSync(cmd *cobra.Command, sel model.Selector, opt app.Options) error {
	feeds, err := app.Select(cmd.Context(), a.db, sel, false)
	if err != nil {
		return usageError{err}
	}
	report, err := app.Sync(cmd.Context(), a.db, a.cfg, feeds, opt)
	if err != nil {
		return err
	}
	a.code = report.ExitCode()
	if a.format == "json" {
		return a.emit(report, "")
	}
	if a.quiet && a.format == "table" {
		for _, r := range report.Results {
			if r.Error != "" {
				fmt.Fprintln(cmd.ErrOrStderr(), r.Feed, clean(r.Error))
			}
		}
		return nil
	}
	err = list(a, "results", report.Results, "FEED\tSTATUS\tNEW\tUPDATED\tTIME\tDETAIL", func(r app.Result) string {
		detail := r.Reason
		if r.Error != "" {
			detail = clean(r.Error)
		}
		return fmt.Sprintf("%s\t%s\t%d\t%d\t%dms\t%s", r.Feed, r.Status, r.New, r.Updated, r.Duration, detail)
	})
	if err != nil || a.format == "jsonl" {
		return err
	}
	s := report.Summary
	return a.message(fmt.Sprintf("\n%d feeds, %d new, %d updated, %d failed, %d deferred, %d busy, %d cancelled in %dms", len(feeds), s["new_entries"], s["updated_entries"], s["failed"], s["deferred"], s["busy"], s["cancelled"], report.Duration))
}
