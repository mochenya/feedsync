// Package cli implements feedsync's command-line interface and output contracts.
package cli

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unicode"

	"github.com/mochenya/feedsync/internal/config"
	"github.com/mochenya/feedsync/internal/sqlite"
	"github.com/pelletier/go-toml/v2"
	"github.com/spf13/cobra"
)

const version = "0.1.1"

type command struct {
	file, path, format string
	quiet              bool
	cfg                config.Config
	db                 *sqlite.Store
	out                io.Writer
	code               int
}

type usageError struct{ error }

func invalid(format string, args ...any) error { return usageError{fmt.Errorf(format, args...)} }

// Run executes one invocation, writing machine-readable results only to stdout.
func Run(ctx context.Context, args []string, out, stderr io.Writer) int {
	a := &command{out: out, file: os.Getenv("FEEDSYNC_CONFIG"), path: os.Getenv("FEEDSYNC_DB")}
	root := &cobra.Command{Use: "feedsync", Short: "Synchronize and query feeds from a local database", Version: version, SilenceUsage: true, SilenceErrors: true}
	root.SetVersionTemplate("feedsync {{.Version}}\n")
	root.CompletionOptions.DisableDefaultCmd = true
	root.SetArgs(args)
	root.SetOut(out)
	root.SetErr(stderr)
	root.SetFlagErrorFunc(func(_ *cobra.Command, err error) error { return usageError{err} })
	flags := root.PersistentFlags()
	flags.StringVar(&a.file, "config", a.file, "Path to the TOML configuration file")
	flags.StringVar(&a.path, "db", a.path, "Path to the SQLite database")
	flags.StringVar(&a.format, "format", "", "Output format (table, json, jsonl)")
	flags.BoolVarP(&a.quiet, "quiet", "q", false, "Suppress non-essential output")
	root.PersistentPreRunE = a.prepare
	root.AddCommand(a.updateCmd(), a.configCmd(), a.feeds(), a.groups(), a.transfer(false), a.transfer(true), a.syncCmd(), a.query(false), a.query(true), a.status())
	root.AddCommand(sub("version", "Print the version", 0, func(cmd *cobra.Command, args []string) error {
		_, err := fmt.Fprintln(out, "feedsync", version)
		return err
	}))
	cmd, err := root.ExecuteContextC(ctx)
	if a.db != nil {
		if e := a.db.Close(); err == nil {
			err = e
		}
	}
	if err != nil {
		fmt.Fprintln(stderr, "Error:", clean(err.Error()))
		var u usageError
		if errors.As(err, &u) || strings.HasPrefix(err.Error(), "unknown command") {
			fmt.Fprintf(stderr, "Run %q for usage.\n", cmd.CommandPath()+" --help")
			return 2
		}
		return 1
	}
	return a.code
}

func sub(use, short string, n int, fn func(*cobra.Command, []string) error) *cobra.Command {
	return &cobra.Command{Use: use, Short: short, Args: func(cmd *cobra.Command, args []string) error {
		if len(args) != n {
			return invalid("expected %d argument(s), got %d", n, len(args))
		}
		return nil
	}, RunE: fn}
}

func (a *command) prepare(cmd *cobra.Command, _ []string) error {
	if cmd.Name() == "version" || cmd.Name() == "help" {
		return nil
	}
	if a.format != "" && !config.ValidFormat(a.format) {
		return invalid("expected --format table, json or jsonl")
	}
	if cmd.Parent() == cmd.Root() && cmd.Name() == "update" {
		if a.format == "" {
			a.format = "table"
		}
		return nil
	}
	optional := a.file == ""
	var err error
	a.file, a.path, err = config.Paths(a.file, a.path)
	if err != nil {
		return err
	}
	isConfig := cmd.Parent() != nil && cmd.Parent().Name() == "config"
	if isConfig && cmd.Name() != "show" {
		return nil
	}
	a.cfg, err = config.Load(a.file, optional)
	if err != nil {
		return usageError{err}
	}
	if a.format == "" {
		a.format = a.cfg.Output.Format
	}

	if !isConfig {
		a.db, err = sqlite.Open(cmd.Context(), a.path, time.Duration(a.cfg.Storage.Busy))
	}
	return err
}

// Strip control characters from untrusted text before writing to a terminal.
func clean(s string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return ' '
		}
		return r
	}, s)
}

func (a *command) emit(v any, table string) error {
	if a.format != "table" {
		return json.NewEncoder(a.out).Encode(v)
	}
	_, err := fmt.Fprintln(a.out, table)
	return err
}

func (a *command) message(msg string) error {
	if a.quiet && a.format == "table" {
		return nil
	}
	return a.emit(map[string]string{"message": msg}, msg)
}

func (a *command) configCmd() *cobra.Command {
	root := &cobra.Command{Use: "config", Short: "Inspect configuration and platform paths"}
	root.AddCommand(sub("path", "Show configuration and database paths", 0, func(_ *cobra.Command, _ []string) error {
		if a.format == "" {
			a.format = "table"
		}
		return a.emit(map[string]string{"config": a.file, "db": a.path}, fmt.Sprintf("Config: %s\nDatabase: %s", a.file, a.path))
	}))
	root.AddCommand(sub("show", "Print effective settings as TOML", 0, func(_ *cobra.Command, _ []string) error {
		b, err := toml.Marshal(a.cfg)
		if err != nil {
			return err
		}
		_, err = a.out.Write(b)
		return err
	}))
	root.AddCommand(sub("init", "Create a default TOML configuration without overwriting", 0, func(_ *cobra.Command, _ []string) error {
		b, err := toml.Marshal(config.Defaults())
		if err != nil {
			return err
		}
		if err = os.MkdirAll(filepath.Dir(a.file), 0700); err != nil {
			return err
		}
		f, err := os.OpenFile(a.file, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
		if err != nil {
			return err
		}
		_, err = f.Write(b)
		if e := f.Close(); err == nil {
			err = e
		}
		if err != nil {
			return err
		}
		if a.format == "" {
			a.format = "table"
		}
		return a.message("Created " + a.file)
	}))
	return root
}
