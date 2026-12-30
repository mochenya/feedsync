// Package model defines the data shared by application services and adapters.
package model

import (
	"fmt"
	"net/url"
	"strings"
	"time"
	"unicode"
)

// Group describes a collection of subscriptions.
type Group struct {
	ID    int64  `json:"id" toml:"-"`
	Name  string `json:"name" toml:"name"`
	Note  string `json:"note" toml:"note"`
	Count int    `json:"feed_count" toml:"-"`
}

// Feed includes both user settings and publisher metadata.
type Feed struct {
	ID          int64    `json:"id" toml:"-"`
	Name        string   `json:"name" toml:"name"`
	URL         string   `json:"url" toml:"url"`
	Note        string   `json:"note" toml:"note"`
	Enabled     bool     `json:"enabled" toml:"enabled"`
	Groups      []string `json:"groups" toml:"groups"`
	Archived    bool     `json:"archived" toml:"-"`
	Title       string   `json:"title" toml:"-"`
	SiteURL     string   `json:"site_url" toml:"-"`
	Description string   `json:"description" toml:"-"`
	Language    string   `json:"language" toml:"-"`
	State       State    `json:"state" toml:"-"`
}

// CheckName rejects identifiers that cannot be reliably passed as CLI arguments.
func CheckName(name string) error {
	if name == "" || strings.HasPrefix(name, "-") || strings.TrimSpace(name) != name || strings.IndexFunc(name, unicode.IsControl) >= 0 {
		return fmt.Errorf("invalid name %q", name)
	}
	return nil
}

// Validate checks subscription fields before persistence.
func (f Feed) Validate() error {
	if err := CheckName(f.Name); err != nil {
		return err
	}
	u, err := url.Parse(f.URL)
	if err != nil || u.Hostname() == "" || (u.Scheme != "http" && u.Scheme != "https") || u.Fragment != "" {
		return fmt.Errorf("expected an absolute HTTP(S) feed URL without a fragment")
	}
	return nil
}

// State is the last committed outcome and its HTTP validators.
type State struct {
	Revision int64      `json:"revision"`
	ETag     string     `json:"-"`
	Modified string     `json:"-"`
	Hash     string     `json:"-"`
	Attempt  *time.Time `json:"last_attempt_at"`
	Success  *time.Time `json:"last_success_at"`
	Changed  *time.Time `json:"last_changed_at"`
	Retry    *time.Time `json:"next_retry_at"`
	Limited  bool       `json:"rate_limited"`
	HTTP     int        `json:"http_status"`
	Error    string     `json:"last_error"`
	Failures int        `json:"consecutive_failures"`
}

// Entry is an article as supplied by its feed, with local observation times.
type Entry struct {
	ID         int64      `json:"id"`
	Feed       string     `json:"feed"`
	ExternalID string     `json:"external_id"`
	Title      string     `json:"title"`
	Link       string     `json:"link"`
	Author     string     `json:"author"`
	Summary    string     `json:"summary"`
	Content    string     `json:"content"`
	Categories []string   `json:"categories"`
	Published  *time.Time `json:"published_at"`
	Updated    *time.Time `json:"updated_at"`
	Seen       time.Time  `json:"first_seen_at"`
	Changed    time.Time  `json:"changed_at"`
	Effective  time.Time  `json:"effective_at"`
	Hash       string     `json:"-"`
}

// Document contains the normalized contents of one response.
type Document struct {
	Title, SiteURL, Description, Language string
	Entries                               []Entry
}

// Selector combines feed and group names by union.
type Selector struct{ Feeds, Groups []string }

// Subscriptions is the portable TOML interchange format.
type Subscriptions struct {
	Version int     `toml:"version"`
	Groups  []Group `toml:"groups"`
	Feeds   []Feed  `toml:"feeds"`
}

// Time converts optional Unix milliseconds to UTC.
func Time(ms *int64) *time.Time {
	if ms == nil {
		return nil
	}
	t := time.UnixMilli(*ms).UTC()
	return &t
}

// Millis returns a nullable SQLite timestamp.
func Millis(t *time.Time) *int64 {
	if t == nil {
		return nil
	}
	m := t.UnixMilli()
	return &m
}
