// Package fetch performs bounded conditional GETs with per-host concurrency limits.
package fetch

import (
	"context"
	"crypto/x509"
	"errors"
	"fmt"
	"io"
	"math/rand/v2"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/mochenya/feedsync/internal/config"
	"github.com/mochenya/feedsync/internal/model"
)

// Client shares one transport and one request budget across a batch.
type Client struct {
	cfg    config.Config
	http   *http.Client
	global chan struct{}
	mu     sync.Mutex
	hosts  map[string]chan struct{}
}

// New constructs a fetcher with process-local limits.
func New(c config.Config) *Client {
	return &Client{cfg: c, http: &http.Client{Timeout: time.Duration(c.HTTP.Timeout)}, global: make(chan struct{}, c.Sync.Concurrency), hosts: make(map[string]chan struct{})}
}

// Response describes the final attempt, including an optional server deadline.
type Response struct {
	Status, Attempts int
	ETag, Modified   string
	Body             []byte
	Retry            *time.Time
	Reason           string
}

// Get retries only transient failures. Server deadlines are never shortened.
func (c *Client) Get(ctx context.Context, f model.Feed, refresh bool) (Response, error) {
	opt := c.cfg.HTTP.Retry
	delay := time.Duration(opt.Base)
	for attempt := 1; ; attempt++ {
		r, retry, err := c.once(ctx, f, refresh)
		r.Attempts = attempt
		if err == nil || !retry || attempt >= opt.Attempts || ctx.Err() != nil {
			return r, err
		}
		wait := time.Duration(rand.Float64() * float64(delay))
		if r.Retry != nil {
			wait = max(wait, time.Until(*r.Retry))
		}
		if deadline, ok := ctx.Deadline(); wait > time.Duration(opt.Wait) || (ok && time.Until(deadline) <= wait) {
			return r, err
		}
		select {
		case <-ctx.Done():
			return r, ctx.Err()
		case <-time.After(wait):
		}
		delay += min(delay, time.Duration(opt.Max)-delay)
	}
}

func (c *Client) once(ctx context.Context, f model.Feed, refresh bool) (Response, bool, error) {
	r := Response{Reason: "http_error"}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, f.URL, nil)
	if err != nil {
		return r, false, err
	}
	req.Header.Set("User-Agent", c.cfg.HTTP.UserAgent)
	if !refresh {
		if f.State.ETag != "" {
			req.Header.Set("If-None-Match", f.State.ETag)
		}
		if f.State.Modified != "" {
			req.Header.Set("If-Modified-Since", f.State.Modified)
		}
	}
	// Queue for a host before taking a global slot so a slow host cannot
	// monopolize the request budget while other hosts are ready.
	h := strings.ToLower(req.URL.Hostname())
	c.mu.Lock()
	if c.hosts[h] == nil {
		c.hosts[h] = make(chan struct{}, c.cfg.Sync.PerHost)
	}
	host := c.hosts[h]
	c.mu.Unlock()
	for _, sem := range []chan struct{}{host, c.global} {
		select {
		case sem <- struct{}{}:
			defer func() { <-sem }()
		case <-ctx.Done():
			return r, false, ctx.Err()
		}
	}
	resp, err := c.http.Do(req)
	if err != nil {
		var cert x509.UnknownAuthorityError
		var ue *url.Error
		var ne net.Error
		if errors.As(err, &ue) {
			err = ue.Err
		}
		return r, !errors.As(err, &cert) && (errors.As(err, &ne) || errors.Is(err, io.EOF)), err
	}
	defer resp.Body.Close()
	r.Status = resp.StatusCode
	r.ETag, r.Modified = resp.Header.Get("ETag"), resp.Header.Get("Last-Modified")
	switch r.Status {
	case 304:
		if refresh || f.State.ETag == "" && f.State.Modified == "" {
			return r, false, fmt.Errorf("unexpected HTTP 304 without validators")
		}
		return r, false, nil
	case 200:
		limit := c.cfg.HTTP.MaxBytes
		body, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
		if err != nil {
			return r, true, err
		}
		if int64(len(body)) > limit {
			r.Reason = "response_too_large"
			return r, false, fmt.Errorf("response exceeds %d bytes", limit)
		}
		r.Body = body
		return r, false, nil
	case 408, 429, 500, 502, 503, 504:
		if r.Status == 429 {
			r.Reason = "rate_limited"
		}
		r.Retry = retryAfter(resp.Header.Get("Retry-After"))
		return r, true, fmt.Errorf("HTTP %d", r.Status)
	default:
		return r, false, fmt.Errorf("HTTP %d", r.Status)
	}
}

func retryAfter(v string) *time.Time {
	t, err := http.ParseTime(v)
	if err != nil {
		n, err := strconv.ParseUint(v, 10, 32)
		if err != nil {
			return nil
		}
		t = time.Now().UTC().Add(time.Duration(n) * time.Second)
	}
	if !t.After(time.Now()) {
		return nil
	}
	return &t
}
