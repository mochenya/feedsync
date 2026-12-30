package cli

import (
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/mochenya/feedsync/internal/app"
	"github.com/mochenya/feedsync/internal/model"
	"github.com/pelletier/go-toml/v2"
	"github.com/spf13/cobra"
)

func list[T any](a *command, key string, items []T, header string, row func(T) string) error {
	if a.format == "json" {
		return a.emit(map[string]any{key: items}, "")
	}
	if a.format == "jsonl" {
		enc := json.NewEncoder(a.out)
		for _, v := range items {
			if err := enc.Encode(v); err != nil {
				return err
			}
		}
		return nil
	}
	w := tabwriter.NewWriter(a.out, 0, 4, 2, ' ', 0)
	fmt.Fprintln(w, header)
	for _, v := range items {
		fmt.Fprintln(w, row(v))
	}
	return w.Flush()
}

func (a *command) feeds() *cobra.Command {
	root := &cobra.Command{Use: "feed", Short: "Manage feed subscriptions"}
	var all bool
	ls := sub("list", "List subscriptions", 0, func(cmd *cobra.Command, _ []string) error {
		feeds, err := a.db.Feeds(cmd.Context(), all)
		if err != nil {
			return err
		}
		return list(a, "feeds", feeds, "ID\tNAME\tSTATE\tGROUPS\tURL", func(f model.Feed) string {
			state := "enabled"
			if !f.Enabled {
				state = "disabled"
			}
			if f.Archived {
				state = "archived"
			}
			return fmt.Sprintf("%d\t%s\t%s\t%s\t%s", f.ID, f.Name, state, strings.Join(f.Groups, ","), clean(f.URL))
		})
	})
	ls.Flags().BoolVar(&all, "all", false, "Include archived subscriptions")
	var f model.Feed
	var syncNow bool
	add := sub("add URL", "Register a subscription", 1, func(cmd *cobra.Command, args []string) error {
		f.URL, f.Enabled = args[0], true
		if f.Name == "" {
			return invalid("specify a unique feed name with --name")
		}
		if err := f.Validate(); err != nil {
			return usageError{err}
		}
		if err := a.db.Import(cmd.Context(), model.Subscriptions{Version: 1, Feeds: []model.Feed{f}}); err != nil {
			return err
		}
		if syncNow {
			return a.runSync(cmd, model.Selector{Feeds: []string{f.Name}}, app.Options{Wait: time.Duration(a.cfg.Sync.LockTimeout)})
		}
		return a.message(fmt.Sprintf("Added feed %q.", f.Name))
	})
	add.Flags().StringVar(&f.Name, "name", "", "Unique feed name (required)")
	add.Flags().StringVar(&f.Note, "note", "", "Subscription note")
	add.Flags().StringArrayVar(&f.Groups, "group", nil, "Existing group (repeatable)")
	add.Flags().BoolVar(&syncNow, "sync", false, "Sync after registration")
	root.AddCommand(ls, add)
	for _, op := range []string{"show", "update", "enable", "disable", "remove", "restore"} {
		var purge, yes bool
		var note, name, url string
		cmd := sub(op+" NAME", map[string]string{
			"show":    "Show metadata and synchronization state",
			"update":  "Edit subscription settings",
			"enable":  "Enable synchronization",
			"disable": "Pause synchronization",
			"remove":  "Archive or permanently delete a subscription",
			"restore": "Restore an archived subscription",
		}[op], 1,
			func(cmd *cobra.Command, args []string) error {
				ctx := cmd.Context()
				feeds, err := app.Select(ctx, a.db, model.Selector{Feeds: args}, true)
				if err != nil {
					return err
				}
				old := feeds[0]
				f := old
				switch op {
				case "show":
					return a.emit(f, fmt.Sprintf(
						"Feed: %s (%d)\nURL: %s\nTitle: %s\nNote: %s\nGroups: %s\nEnabled: %t\nArchived: %t\nLast success: %v\nLast error: %s\nNext retry: %v", f.Name, f.ID, clean(f.URL), clean(f.Title), clean(f.Note), strings.Join(f.Groups, ", "), f.Enabled, f.Archived, cell(f.State.Success), clean(f.State.Error), cell(f.State.Retry)))
				case "remove":
					if purge && !yes {
						return invalid("permanent deletion requires --purge --yes")
					}
					f.Archived = true
				case "restore":
					f.Archived = false
				case "enable", "disable":
					f.Enabled = op == "enable"
				case "update":
					if !cmd.Flags().Changed("name") && !cmd.Flags().Changed("url") && !cmd.Flags().Changed("note") {
						return invalid("specify --name, --url or --note")
					}
					if cmd.Flags().Changed("name") {
						f.Name = name
					}
					if cmd.Flags().Changed("note") {
						f.Note = note
					}
					if cmd.Flags().Changed("url") {
						f.URL = url
					}
					if err := f.Validate(); err != nil {
						return usageError{err}
					}
				}
				if err = a.db.ChangeFeed(ctx, old, f, purge); err != nil {
					return err
				}
				verb := map[string]string{"enable": "Enabled", "disable": "Disabled", "update": "Updated", "remove": "Archived", "restore": "Restored"}[op]
				if purge {
					verb = "Permanently deleted"
				}
				return a.message(fmt.Sprintf("%s feed %q.", verb, f.Name))
			})
		switch op {
		case "update":
			cmd.Flags().StringVar(&name, "name", "", "New unique name")
			cmd.Flags().StringVar(&note, "note", "", "New note")
			cmd.Flags().StringVar(&url, "url", "", "New URL for the same feed")
		case "remove":
			cmd.Flags().BoolVar(&purge, "purge", false, "Delete the subscription and all its articles")
			cmd.Flags().BoolVar(&yes, "yes", false, "Confirm permanent deletion")
		}
		root.AddCommand(cmd)
	}
	return root
}

func (a *command) groups() *cobra.Command {
	root := &cobra.Command{Use: "group", Short: "Manage groups and memberships"}
	root.AddCommand(sub("list", "List groups and notes", 0, func(cmd *cobra.Command, _ []string) error {
		groups, err := a.db.Groups(cmd.Context())
		if err != nil {
			return err
		}
		return list(a, "groups", groups, "ID\tNAME\tFEEDS\tNOTE", func(g model.Group) string { return fmt.Sprintf("%d\t%s\t%d\t%s", g.ID, g.Name, g.Count, clean(g.Note)) })
	}))
	for _, op := range []string{"add", "show", "update", "remove", "attach", "detach"} {
		var note string
		use, n := op+" GROUP", 1
		if op == "attach" || op == "detach" {
			use += " FEED"
			n++
		}
		cmd := sub(use, map[string]string{
			"add":    "Create a group",
			"show":   "Show group members",
			"update": "Change a group note",
			"remove": "Delete a group and its memberships",
			"attach": "Add a feed to a group",
			"detach": "Remove a feed from a group",
		}[op], n, func(cmd *cobra.Command, args []string) error {
			ctx := cmd.Context()
			name := args[0]
			if err := model.CheckName(name); err != nil {
				return usageError{err}
			}
			switch op {
			case "show":
				members, err := app.Select(ctx, a.db, model.Selector{Groups: args}, false)
				if err != nil {
					return err
				}
				groups, err := a.db.Groups(ctx)
				if err != nil {
					return err
				}
				for _, g := range groups {
					if g.Name != name {
						continue
					}
					names := []string{}
					for _, f := range members {
						names = append(names, f.Name)
					}
					return a.emit(map[string]any{"group": g, "feeds": names}, fmt.Sprintf("Group: %s\nNote: %s\nFeeds: %s", name, clean(g.Note), strings.Join(names, ", ")))
				}
				return fmt.Errorf("group %q not found", name)
			case "add":
				if err := a.db.Import(ctx, model.Subscriptions{Version: 1, Groups: []model.Group{{Name: name, Note: note}}}); err != nil {
					return err
				}
			default:
				if op == "update" && !cmd.Flags().Changed("note") {
					return invalid("specify --note")
				}
				if n == 2 {
					note = args[1]
				}
				if err := a.db.ChangeGroup(ctx, op, name, note); err != nil {
					return err
				}
			}
			switch op {
			case "attach":
				return a.message(fmt.Sprintf("Added feed %q to group %q.", args[1], name))
			case "detach":
				return a.message(fmt.Sprintf("Removed feed %q from group %q.", args[1], name))
			default:
				verb := map[string]string{"add": "Created", "update": "Updated", "remove": "Removed"}[op]
				return a.message(fmt.Sprintf("%s group %q.", verb, name))
			}
		})
		if op == "add" || op == "update" {
			cmd.Flags().StringVar(&note, "note", "", "Group note")
		}
		root.AddCommand(cmd)
	}
	return root
}

func (a *command) transfer(export bool) *cobra.Command {
	if export {
		return sub("export", "Write subscriptions as TOML", 0, func(cmd *cobra.Command, _ []string) error {
			ctx := cmd.Context()
			groups, err := a.db.Groups(ctx)
			if err != nil {
				return err
			}
			feeds, err := a.db.Feeds(ctx, false)
			if err != nil {
				return err
			}
			return toml.NewEncoder(a.out).Encode(model.Subscriptions{Version: 1, Groups: groups, Feeds: feeds})
		})
	}
	return sub("import FILE", "Add subscriptions from a TOML file atomically", 1, func(cmd *cobra.Command, args []string) error {
		f, err := os.Open(args[0])
		if err != nil {
			return err
		}
		defer f.Close()
		var subs model.Subscriptions
		if err = toml.NewDecoder(f).DisallowUnknownFields().Decode(&subs); err != nil {
			return usageError{err}
		}
		if err = a.db.Import(cmd.Context(), subs); err != nil {
			return err
		}
		return a.message(fmt.Sprintf("Imported %d groups and %d feeds.", len(subs.Groups), len(subs.Feeds)))
	})
}

func (a *command) status() *cobra.Command {
	return sub("status", "Show local database statistics", 0, func(cmd *cobra.Command, _ []string) error {
		ctx := cmd.Context()
		feeds, err := a.db.Feeds(ctx, true)
		if err != nil {
			return err
		}
		groups, err := a.db.Groups(ctx)
		if err != nil {
			return err
		}
		n, err := a.db.EntryCount(ctx)
		if err != nil {
			return err
		}
		archived, failed := 0, 0
		for _, f := range feeds {
			if f.Archived {
				archived++
			} else if f.State.Failures > 0 {
				failed++
			}
		}
		return a.emit(map[string]int{"feeds": len(feeds) - archived, "archived": archived, "failed": failed, "groups": len(groups), "entries": n}, fmt.Sprintf("%d feeds (%d failing), %d archived, %d groups, %d entries", len(feeds)-archived, failed, archived, len(groups), n))
	})
}
