package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/mochenya/feedsync/internal/app"
	"github.com/mochenya/feedsync/internal/model"
)

type fixture struct {
	t  *testing.T
	db string
}

func setup(t *testing.T) fixture {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("FEEDSYNC_CONFIG", filepath.Join(dir, "settings.toml"))
	t.Setenv("FEEDSYNC_DB", "")
	f := fixture{t, filepath.Join(dir, "test #1.db")}
	f.run(0, "config", "init")
	return f
}

func (f fixture) run(want int, args ...string) string {
	f.t.Helper()
	var out, err bytes.Buffer
	code := Run(f.t.Context(), append([]string{"--db", f.db}, args...), &out, &err)
	if code != want {
		f.t.Fatalf("%q: exit %d, expected %d\n%s\n%s", args, code, want, out.String(), err.String())
	}
	if want == 2 && out.Len() > 0 {
		f.t.Fatalf("unexpected stdout: %s", out.String())
	}
	return out.String()
}

func decode[T any](t *testing.T, s string) T {
	t.Helper()
	var x T
	if err := json.Unmarshal([]byte(s), &x); err != nil {
		t.Fatalf("invalid output %q: %v", s, err)
	}
	return x
}

func (f fixture) sync(code int, args ...string) app.Result {
	f.t.Helper()
	r := decode[app.Report](f.t, f.run(code, append([]string{"sync", "--format", "json"}, args...)...))
	if len(r.Results) != 1 {
		f.t.Fatal(r)
	}
	return r.Results[0]
}

const rss = `<rss version="2.0"><channel><title>Test</title>
<item><guid>first</guid><title>Alpha</title><description><![CDATA[<p>你好世界</p>]]></description><pubDate>Wed, 30 Dec 2026 00:00:00 GMT</pubDate></item>
<item><guid>second</guid><title>Beta</title><pubDate>Wed, 30 Dec 2026 00:00:00 GMT</pubDate></item>
<item><guid>third</guid><title>Gamma</title></item></channel></rss>`

func TestSyncAndQueries(t *testing.T) {
	f := setup(t)
	var hits atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch hits.Add(1) {
		case 1:
			w.Header().Set("ETag", `"v1"`)
		case 2:
			if r.Header.Get("If-None-Match") != `"v1"` {
				t.Error("missing conditional request")
			}
			w.WriteHeader(304)
			return
		case 3:
			w.Header().Set("ETag", `"broken"`)
			io.WriteString(w, "not a feed")
			return
		case 4:
			if r.Header.Get("If-None-Match") != `"v1"` {
				t.Error("failed parse advanced validators")
			}
		case 5:
			if r.Header.Get("If-None-Match") != "" {
				t.Error("stale validator")
			}
		case 6:
			io.WriteString(w, strings.Replace(rss, "Alpha", "Edited", 1))
			return
		}
		io.WriteString(w, rss)
	}))
	defer server.Close()
	f.run(0, "group", "add", "dev", "--note", "技术")
	f.run(0, "feed", "add", server.URL, "--group", "dev", "--name", "test")
	if r := f.sync(0, "--group", "dev", "--feed", "test"); r.New != 3 || r.Attempts != 1 {
		t.Fatal(r)
	}
	if r := f.sync(0); r.Reason != "fresh" {
		t.Fatal(r)
	}
	if r := f.sync(0, "--force"); r.HTTP != 304 {
		t.Fatal(r)
	}
	if r := f.sync(1, "--force"); r.Reason != "parse_error" {
		t.Fatal(r)
	}
	if r := f.sync(3); r.Reason != "backoff" {
		t.Fatal(r)
	}
	for range 2 {
		if r := f.sync(0, "--force"); r.Reason != "body_unchanged" {
			t.Fatal(r)
		}
	}
	before := decode[model.Entry](t, f.run(0, "show", "1", "--format", "json"))
	if r := f.sync(0, "--force"); r.Updated != 1 || r.New != 0 {
		t.Fatal(r)
	}
	after := decode[model.Entry](t, f.run(0, "show", "1", "--format", "json"))
	if before.Seen != after.Seen || after.Title != "Edited" {
		t.Fatal(after)
	}
	type page struct {
		Entries []model.Entry
		Meta    struct {
			Next string `json:"next_cursor"`
		}
	}
	args := []string{"query", "--group", "dev", "--format", "json", "--since", "2026-12-30T08:00:00+08:00", "--until", "2026-12-30T00:00:00.001Z", "--limit", "1"}
	d := decode[page](t, f.run(0, args...))
	if len(d.Entries) != 1 || d.Entries[0].ID != 2 || d.Meta.Next == "" {
		t.Fatal(d)
	}
	d = decode[page](t, f.run(0, append(args, "--cursor", d.Meta.Next)...))
	if len(d.Entries) != 1 || d.Entries[0].ID != 1 || d.Meta.Next != "" {
		t.Fatal(d)
	}
	d = decode[page](t, f.run(0, "query", "--format", "json", "--after-id", "2"))
	if len(d.Entries) != 1 || d.Entries[0].ID != 3 || d.Entries[0].Published != nil || !d.Entries[0].Effective.Equal(d.Entries[0].Seen) {
		t.Fatal(d)
	}
	s := f.run(0, "query", "--after-id", "0", "--format", "jsonl", "--plain", "--max-chars", "2", "--fields", "id,summary")
	if !strings.Contains(s, `"summary":"你好","truncated":true`) || strings.Count(s, "\n") != 3 {
		t.Fatal(s)
	}
	args = []string{"query", "--format", "json", "--after-id", "0"}
	first := f.run(0, append(args, "--limit", "1")...)
	if got := f.run(0, append(args, "--max-bytes", strconv.Itoa(len(first)))...); got != first {
		t.Fatal(got)
	}
	f.run(2, "query", "--max-bytes", "1", "--format", "json")
	f.run(2, "query", "--since", "2026-12-30")
	f.run(2, "query", "--after-id", "0", "--order", "desc")
	f.run(0, "feed", "remove", "test")
	f.run(0, "show", "1")
	f.run(0, "feed", "restore", "test")
	f.run(2, "feed", "remove", "test", "--purge")
	f.run(0, "feed", "remove", "test", "--purge", "--yes")
	f.run(1, "show", "1")
	f.run(0, "feed", "add", server.URL, "--name", "new", "--sync")
	if got := f.run(0, "query", "--after-id", "3", "--format", "jsonl"); strings.Count(got, "\n") != 3 {
		t.Fatal(got)
	}
}

func TestSubscriptions(t *testing.T) {
	f := setup(t)
	f.run(0, "group", "add", "tech")
	f.run(0, "group", "update", "tech", "--note", "技术")
	f.run(0, "feed", "add", "https://example.invalid/feed", "--name", "test")
	f.run(0, "group", "attach", "tech", "test")
	f.run(0, "feed", "disable", "test")
	file := filepath.Join(t.TempDir(), "export.toml")
	exported := f.run(0, "export")
	if !strings.Contains(exported, "技术") || strings.Contains(exported, "revision") {
		t.Fatal(exported)
	}
	if err := os.WriteFile(file, []byte(exported), 0600); err != nil {
		t.Fatal(err)
	}
	other := fixture{t, filepath.Join(t.TempDir(), "new.db")}
	other.run(0, "import", file)
	if got := other.run(0, "export"); got != exported {
		t.Fatal(got)
	}
	other.run(0, "group", "remove", "tech")
	other.run(1, "import", file)
	if strings.Contains(other.run(0, "group", "list"), "tech") {
		t.Fatal("partial import")
	}
	f.run(0, "group", "detach", "tech", "test")
	f.run(0, "feed", "update", "test", "--name", "new", "--url", "https://example.invalid/other")
	if r := f.sync(0); r.Reason != "disabled" {
		t.Fatal(r)
	}
}

func TestRetryAndLimits(t *testing.T) {
	f := setup(t)
	if err := os.WriteFile(os.Getenv("FEEDSYNC_CONFIG"), []byte("[http]\nmax_response_bytes=1024\n[http.retry]\nbase_delay='0s'\n"), 0600); err != nil {
		t.Fatal(err)
	}
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch hits.Add(1) {
		case 1:
			w.WriteHeader(503)
		case 2:
			io.WriteString(w, rss)
		case 3:
			io.WriteString(w, strings.Repeat("x", 1025))
		case 4:
			w.Header().Set("Retry-After", "120")
			w.WriteHeader(429)
		default:
			t.Error("unexpected request")
		}
	}))
	defer srv.Close()
	f.run(0, "feed", "add", srv.URL, "--name", "test")
	if r := f.sync(0); r.Attempts != 2 || r.New != 3 {
		t.Fatal(r)
	}
	if r := f.sync(1, "--force"); r.Reason != "response_too_large" || r.Attempts != 1 {
		t.Fatal(r)
	}
	if r := f.sync(3, "--force"); r.Reason != "rate_limited" || r.Retry == nil || time.Until(*r.Retry) < 110*time.Second {
		t.Fatal(r)
	}
	if r := f.sync(3, "--refresh"); r.Attempts != 0 {
		t.Fatal(r)
	}
}

// The child invocation uses an independent process and SQLite connection.
func TestProcessLock(t *testing.T) {
	if db := os.Getenv("FEEDSYNC_TEST_CHILD_DB"); db != "" {
		os.Exit(Run(context.Background(), []string{"--db", db, "sync", "--format", "json"}, os.Stdout, os.Stderr))
	}
	f := setup(t)
	started, release := make(chan struct{}), make(chan struct{})
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if hits.Add(1) == 1 {
			close(started)
		}
		select {
		case <-release:
			io.WriteString(w, rss)
		case <-r.Context().Done():
		}
	}))
	defer srv.Close()
	f.run(0, "feed", "add", srv.URL, "--name", "test")
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	child := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestProcessLock$")
	child.Env = append(os.Environ(), "FEEDSYNC_TEST_CHILD_DB="+f.db)
	var out bytes.Buffer
	child.Stdout, child.Stderr = &out, &out
	if err := child.Start(); err != nil {
		t.Fatal(err)
	}
	select {
	case <-started:
	case <-ctx.Done():
		t.Fatal("child failed to start sync")
	}
	if r := f.sync(3, "--wait", "0s"); r.Status != "busy" {
		t.Fatal(r)
	}
	f.run(0, "query", "--format", "json")
	f.run(0, "group", "add", "during-request")
	time.AfterFunc(200*time.Millisecond, func() { close(release) })
	result := f.sync(0, "--wait", "5s")
	if err := child.Wait(); err != nil {
		t.Fatal(err, out.String())
	}
	if hits.Load() != 1 || result.Status != "reused" {
		t.Fatal(fmt.Sprintf("hits=%d result=%+v", hits.Load(), result))
	}
}

func TestPartialBatchAndDeadline(t *testing.T) {
	f := setup(t)
	if err := os.WriteFile(os.Getenv("FEEDSYNC_CONFIG"), []byte("[sync]\nper_host_concurrency=1\nfeed_timeout='350ms'\n"), 0600); err != nil {
		t.Fatal(err)
	}
	var active atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if active.Add(1) > 1 {
			t.Error("exceeded per-host limit")
		}
		defer active.Add(-1)
		switch r.URL.Path {
		case "/slow":
			<-r.Context().Done()
		case "/bad":
			w.WriteHeader(404)
		default:
			time.Sleep(15 * time.Millisecond)
			io.WriteString(w, rss)
		}
	}))
	defer srv.Close()
	for _, name := range []string{"one", "two", "bad", "slow"} {
		f.run(0, "feed", "add", srv.URL+"/"+name, "--name", name)
	}
	report := decode[app.Report](t, f.run(3, "sync", "--feed", "one", "--feed", "bad", "--feed", "two", "--format", "json"))
	if report.Summary["new_entries"] != 6 || report.Summary["failed"] != 1 || report.Results[2].Attempts != 1 {
		t.Fatal(report)
	}
	if r := f.sync(1, "--feed", "slow"); r.Reason != "feed_timeout" {
		t.Fatal(r)
	}
	if r := f.sync(3, "--feed", "slow"); r.Reason != "backoff" {
		t.Fatal(r)
	}
	if r := f.sync(1, "--feed", "slow", "--force", "--timeout", "100ms"); r.Status != "cancelled" {
		t.Fatal(r)
	}
}

func TestUpdateSkipsStorage(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("FEEDSYNC_CONFIG", filepath.Join(dir, "missing.toml"))
	db := filepath.Join(dir, "missing.db")
	t.Setenv("FEEDSYNC_DB", db)
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	var stderr bytes.Buffer
	if code := Run(ctx, []string{"update", "--check"}, io.Discard, &stderr); code != 1 || !strings.Contains(stderr.String(), "context canceled") {
		t.Fatalf("code %d: %s", code, stderr.String())
	}
	if _, err := os.Stat(db); !os.IsNotExist(err) {
		t.Fatalf("unexpected database: %v", err)
	}
	if code := Run(ctx, []string{"update", "--format", "bad"}, io.Discard, io.Discard); code != 2 {
		t.Fatalf("code %d", code)
	}
}
