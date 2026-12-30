package app

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/gofrs/flock"
	"github.com/mochenya/feedsync/internal/config"
	"github.com/mochenya/feedsync/internal/fetch"
	"github.com/mochenya/feedsync/internal/model"
	"github.com/mochenya/feedsync/internal/parser"
)

// SyncStore commits one feed independently of the rest of a batch.
type SyncStore interface {
	Feed(context.Context, int64) (model.Feed, error)
	Apply(context.Context, model.Feed, *model.Document) (int, int, error)
	LockDir() string
}

// Options controls explicit freshness and lock overrides.
type Options struct {
	Force, Refresh bool
	Wait           time.Duration
}

// Result describes one selected feed. Counts only include locally committed changes.
type Result struct {
	Feed     string     `json:"feed"`
	Status   string     `json:"status"`
	Reason   string     `json:"reason,omitempty"`
	New      int        `json:"new"`
	Updated  int        `json:"updated"`
	Attempts int        `json:"attempts"`
	HTTP     int        `json:"http_status,omitempty"`
	Duration int64      `json:"duration_ms"`
	Retry    *time.Time `json:"retry_at,omitempty"`
	Error    string     `json:"error,omitempty"`
}

// Report contains deterministic per-feed results and batch counters.
type Report struct {
	Started  time.Time      `json:"started_at"`
	Finished time.Time      `json:"finished_at"`
	Duration int64          `json:"duration_ms"`
	Summary  map[string]int `json:"summary"`
	Results  []Result       `json:"results"`
}

// ExitCode distinguishes full, partial and failed batches.
func (r Report) ExitCode() int {
	s := r.Summary
	if s["total"] > 0 && s["failed"]+s["cancelled"] == s["total"] {
		return 1
	}
	if s["failed"]+s["busy"]+s["deferred"]+s["cancelled"] > 0 {
		return 3
	}
	return 0
}

type batch struct {
	db     SyncStore
	cfg    config.Config
	opt    Options
	client *fetch.Client
}

// Sync performs independent updates while preserving selector order in the report.
func Sync(ctx context.Context, db SyncStore, c config.Config, feeds []model.Feed, opt Options) (Report, error) {
	if err := os.MkdirAll(db.LockDir(), 0700); err != nil {
		return Report{}, err
	}
	b := batch{db, c, opt, fetch.New(c)}
	r := Report{Started: time.Now().UTC(), Results: make([]Result, len(feeds)), Summary: map[string]int{"total": len(feeds)}}
	if c.Sync.CommandTimeout > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, time.Duration(c.Sync.CommandTimeout))
		defer cancel()
	}
	// Bound open lock files and in-flight documents as well as HTTP requests.
	// Extra workers allow useful work during lock waits and retry delays.
	workers := make(chan struct{}, min(len(feeds), max(4, c.Sync.Concurrency*2)))
	var wg sync.WaitGroup
	for i, f := range feeds {
		if ctx.Err() != nil {
			r.Results[i] = failure(ctx, "", ctx.Err())
			r.Results[i].Feed = f.Name
			continue
		}
		workers <- struct{}{}
		wg.Go(func() {
			defer func() { <-workers }()
			start := time.Now()
			res := b.one(ctx, f)
			res.Feed = f.Name
			res.Duration = time.Since(start).Milliseconds()
			r.Results[i] = res
		})
	}
	wg.Wait()
	r.Finished = time.Now().UTC()
	r.Duration = r.Finished.Sub(r.Started).Milliseconds()
	for _, status := range []string{"synced", "unchanged", "skipped", "reused", "failed", "deferred", "busy", "cancelled", "new_entries", "updated_entries"} {
		r.Summary[status] = 0
	}
	for _, res := range r.Results {
		r.Summary[res.Status]++
		r.Summary["new_entries"] += res.New
		r.Summary["updated_entries"] += res.Updated
	}
	return r, nil
}

func failure(ctx context.Context, reason string, err error) Result {
	if ctx.Err() != nil {
		return Result{Status: "cancelled", Reason: "cancelled", Error: ctx.Err().Error()}
	}
	return Result{Status: "failed", Reason: reason, Error: err.Error()}
}

func (b batch) one(ctx context.Context, initial model.Feed) Result {
	if !initial.Enabled {
		return Result{Status: "skipped", Reason: "disabled"}
	}
	lock := flock.New(filepath.Join(b.db.LockDir(), fmt.Sprintf("feed-%d.lock", initial.ID)))
	locked, err := lock.TryLock()
	if !locked && err == nil && b.opt.Wait > 0 {
		wait, cancel := context.WithTimeout(ctx, b.opt.Wait)
		locked, err = lock.TryLockContext(wait, 50*time.Millisecond)
		cancel()
	}
	if ctx.Err() != nil && !locked {
		return failure(ctx, "", ctx.Err())
	}
	if err != nil && !errors.Is(err, context.DeadlineExceeded) {
		return failure(ctx, "lock_error", err)
	}
	if !locked {
		return Result{Status: "busy", Reason: "lock_timeout"}
	}
	defer lock.Unlock()

	// A competing CLI may have committed a new revision while we waited.
	f, err := b.db.Feed(ctx, initial.ID)
	if err != nil {
		return failure(ctx, "storage_error", err)
	}
	if f.Archived || !f.Enabled {
		return Result{Status: "skipped", Reason: "disabled"}
	}
	st := f.State
	if st.Revision != initial.State.Revision && f.URL == initial.URL && st.Attempt != nil {
		if st.Error == "" {
			return Result{Status: "reused", Reason: "concurrent_sync"}
		}
		status := "failed"
		if st.Limited {
			status = "deferred"
		}
		return Result{Status: status, Reason: "concurrent_sync", Error: st.Error, Retry: st.Retry}
	}
	force := b.opt.Refresh || b.opt.Force
	if st.Retry != nil && st.Retry.After(time.Now()) && (!force || st.Limited) {
		reason := "backoff"
		if st.Limited {
			reason = "rate_limited"
		}
		return Result{Status: "deferred", Reason: reason, Retry: st.Retry}
	}
	if !force && st.Failures == 0 && st.Success != nil && time.Since(*st.Success) < time.Duration(b.cfg.Sync.MinInterval) {
		return Result{Status: "skipped", Reason: "fresh"}
	}
	child, cancel := context.WithTimeout(ctx, time.Duration(b.cfg.Sync.FeedTimeout))
	defer cancel()
	result := b.update(child, f)
	if ctx.Err() == nil && errors.Is(child.Err(), context.DeadlineExceeded) && result.Status == "cancelled" {
		// The feed deadline expired but the batch can still persist a failure.
		// Use the original snapshot so a timed-out parse cannot advance validators.
		now := time.Now().UTC()
		f.State.Attempt = &now
		f.State.HTTP = result.HTTP
		return b.recordFailure(ctx, f, result, fetch.Response{Reason: "feed_timeout"}, child.Err())
	}
	return result
}

func (b batch) update(ctx context.Context, f model.Feed) Result {
	start := time.Now().UTC()
	st := &f.State
	st.Attempt = &start
	resp, err := b.client.Get(ctx, f, b.opt.Refresh)
	r := Result{Status: "unchanged", HTTP: resp.Status, Attempts: resp.Attempts, Reason: resp.Reason}
	st.HTTP = resp.Status
	var doc *model.Document
	if err == nil && resp.Status == 304 {
		r.Reason = "not_modified"
		if resp.ETag != "" {
			st.ETag = resp.ETag
		}
		if resp.Modified != "" {
			st.Modified = resp.Modified
		}
	} else if err == nil {
		hash := parser.Digest(resp.Body)
		r.Reason = "body_unchanged"
		if b.opt.Refresh || hash != st.Hash {
			doc, err = parser.Parse(resp.Body)
			r.Reason = "entries_unchanged"
			if err != nil {
				r.Reason = "parse_error"
			}
		}
		if err == nil {
			// A 200 without validators invalidates any old values. Never advance
			// these fields when parsing fails, or the next GET may miss entries.
			st.ETag, st.Modified, st.Hash = resp.ETag, resp.Modified, hash
		}
	}
	if ctx.Err() != nil {
		r.Status = "cancelled"
		r.Reason = "cancelled"
		r.Error = ctx.Err().Error()
		return r
	}
	now := time.Now().UTC()
	if err != nil {
		resp.Reason = r.Reason
		return b.recordFailure(ctx, f, r, resp, err)
	}
	st.Success, st.Error, st.Failures, st.Limited, st.Retry = &now, "", 0, false, nil
	r.New, r.Updated, err = b.db.Apply(ctx, f, doc)
	if err != nil {
		return failure(ctx, "storage_error", err)
	}
	if r.New+r.Updated > 0 {
		r.Status, r.Reason = "synced", "content_changed"
	}
	return r
}

func (b batch) recordFailure(ctx context.Context, f model.Feed, r Result, resp fetch.Response, err error) Result {
	now := time.Now().UTC()
	st := &f.State
	r.Reason = resp.Reason
	st.Error = err.Error()
	st.Failures++
	delay := time.Duration(b.cfg.Sync.Backoff.Initial)
	capDelay := time.Duration(b.cfg.Sync.Backoff.Max)
	for i := 1; i < st.Failures && delay < capDelay; i++ {
		delay += min(delay, capDelay-delay)
	}
	next := now.Add(delay)
	if resp.Retry != nil && resp.Retry.After(next) {
		next = *resp.Retry
	}
	st.Limited = resp.Status == 429 || resp.Retry != nil
	st.Retry = &next
	r.Status, r.Error, r.Retry = "failed", err.Error(), &next
	if st.Limited {
		r.Status = "deferred"
	}

	if _, _, err = b.db.Apply(ctx, f, nil); err != nil {
		return failure(ctx, "storage_error", err)
	}
	return r
}
