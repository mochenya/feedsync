// Package config resolves user paths and validates feedsync settings.
package config

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"time"

	"github.com/pelletier/go-toml/v2"
)

// Duration encodes a Go duration as a TOML string.
type Duration time.Duration

// UnmarshalText parses a duration with explicit units.
func (d *Duration) UnmarshalText(b []byte) error {
	v, err := time.ParseDuration(string(b))
	*d = Duration(v)
	return err
}

// MarshalText returns the human-readable duration.
func (d Duration) MarshalText() ([]byte, error) { return []byte(time.Duration(d).String()), nil }

// Config contains settings shared across commands.
type Config struct {
	Sync struct {
		Concurrency    int      `toml:"concurrency"`
		PerHost        int      `toml:"per_host_concurrency"`
		MinInterval    Duration `toml:"min_interval"`
		LockTimeout    Duration `toml:"lock_timeout"`
		FeedTimeout    Duration `toml:"feed_timeout"`
		CommandTimeout Duration `toml:"command_timeout"`
		Backoff        struct {
			Initial Duration `toml:"initial_delay"`
			Max     Duration `toml:"max_delay"`
		} `toml:"backoff"`
	} `toml:"sync"`
	HTTP struct {
		Timeout   Duration `toml:"timeout"`
		MaxBytes  int64    `toml:"max_response_bytes"`
		UserAgent string   `toml:"user_agent"`
		Retry     struct {
			Attempts int      `toml:"max_attempts"`
			Base     Duration `toml:"base_delay"`
			Max      Duration `toml:"max_delay"`
			Wait     Duration `toml:"max_wait"`
		} `toml:"retry"`
	} `toml:"http"`
	Storage struct {
		Busy Duration `toml:"busy_timeout"`
	} `toml:"storage"`
	Query struct {
		TimeField string `toml:"time_field"`
		Order     string `toml:"order"`
		Limit     int    `toml:"limit"`
	} `toml:"query"`
	Output struct {
		Format   string `toml:"format"`
		MaxChars int    `toml:"max_chars"`
	} `toml:"output"`
}

// Defaults returns the settings used without a configuration file.
func Defaults() Config {
	var c Config
	s := &c.Sync
	s.Concurrency, s.PerHost = 8, 2
	s.MinInterval, s.LockTimeout, s.FeedTimeout = Duration(5*time.Minute), Duration(10*time.Second), Duration(45*time.Second)
	s.Backoff.Initial, s.Backoff.Max = Duration(time.Minute), Duration(time.Hour)
	h := &c.HTTP
	h.UserAgent, h.Timeout, h.MaxBytes = "feedsync", Duration(15*time.Second), 10<<20
	h.Retry.Attempts, h.Retry.Base, h.Retry.Max, h.Retry.Wait = 3, Duration(time.Second), Duration(8*time.Second), Duration(5*time.Second)
	c.Storage.Busy = Duration(5 * time.Second)
	c.Query.TimeField, c.Query.Order, c.Query.Limit = "published", "desc", 20
	c.Output.Format, c.Output.MaxChars = "table", 500
	return c
}

// Load overlays a strict TOML file on the defaults.
func Load(path string, optional bool) (Config, error) {
	c := Defaults()
	b, err := os.ReadFile(path)
	if optional && os.IsNotExist(err) {
		return c, nil
	}
	if err != nil {
		return c, err
	}
	if err = toml.NewDecoder(bytes.NewReader(b)).DisallowUnknownFields().Decode(&c); err != nil {
		return c, fmt.Errorf("%s: %w", path, err)
	}
	s, h := c.Sync, c.HTTP
	if s.Concurrency < 1 || s.PerHost < 1 || s.MinInterval < 0 || s.LockTimeout < 0 || s.FeedTimeout <= 0 || s.CommandTimeout < 0 || s.Backoff.Initial <= 0 || s.Backoff.Max < s.Backoff.Initial {
		return c, fmt.Errorf("invalid sync concurrency, timeout or backoff")
	}
	if h.Timeout <= 0 || h.MaxBytes <= 0 || h.MaxBytes > 1<<30 || h.Retry.Attempts < 1 || h.Retry.Base < 0 || h.Retry.Max < h.Retry.Base || h.Retry.Wait < 0 {
		return c, fmt.Errorf("invalid HTTP timeout, response size (1..1073741824) or retry policy")
	}
	if c.Storage.Busy < 0 || c.Storage.Busy > Duration(time.Hour) || c.Query.Limit < 1 || c.Query.Limit > 10000 || c.Output.MaxChars < 0 {
		return c, fmt.Errorf("invalid storage timeout or output limits")
	}
	if !ValidOrder(c.Query.Order) || !ValidTime(c.Query.TimeField) || !ValidFormat(c.Output.Format) {
		return c, fmt.Errorf("invalid query order, time field or output format")
	}
	return c, nil
}

// ValidOrder reports whether v is a supported sort order.
func ValidOrder(v string) bool { return v == "asc" || v == "desc" }

// ValidTime reports whether v is a query clock.
func ValidTime(v string) bool { return v == "published" || v == "seen" || v == "changed" }

// ValidFormat reports whether v is a supported result encoding.
func ValidFormat(v string) bool { return v == "table" || v == "json" || v == "jsonl" }

// Paths fills missing paths using the platform's user directories.
func Paths(file, db string) (string, string, error) {
	if file != "" && db != "" {
		return file, db, nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", "", err
	}
	dir := func(key, fallback string) string {
		if v := os.Getenv(key); filepath.IsAbs(v) {
			return v
		}
		return filepath.Join(home, fallback)
	}
	var cfg, data string
	switch runtime.GOOS {
	case "windows":
		cfg, data = dir("APPDATA", "AppData/Roaming"), dir("LOCALAPPDATA", "AppData/Local")
	case "darwin":
		cfg = filepath.Join(home, "Library", "Application Support")
		data = cfg
	default:
		cfg, data = dir("XDG_CONFIG_HOME", ".config"), dir("XDG_DATA_HOME", ".local/share")
	}
	if file == "" {
		file = filepath.Join(cfg, "feedsync", "config.toml")
	}
	if db == "" {
		db = filepath.Join(data, "feedsync", "feedsync.db")
	}
	return file, db, nil
}
