package cli

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/mochenya/feedsync/internal/app"
	"github.com/mochenya/feedsync/internal/config"
	"github.com/mochenya/feedsync/internal/model"
	"github.com/mochenya/feedsync/internal/parser"
	"github.com/spf13/cobra"
)

type queryFlags struct {
	sel                                        model.Selector
	clock, order, since, until, cursor, fields string
	limit, chars, budget                       int
	after                                      int64
	plain                                      bool
}

func (a *command) query(show bool) *cobra.Command {
	var o queryFlags
	use, short, n := "query", "Query locally stored articles", 0
	if show {
		use, short, n = "show ID", "Show a stored article", 1
	}
	cmd := sub(use, short, n, func(cmd *cobra.Command, args []string) error {
		q, err := a.selection(cmd, args, &o)
		if err != nil {
			return err
		}
		return a.page(cmd, q, o)
	})
	f := cmd.Flags()
	f.BoolVar(&o.plain, "plain", false, "Convert summary and content to plain text")
	f.IntVar(&o.chars, "max-chars", 0, "Limit characters per summary or content field (0 disables)")
	f.IntVar(&o.budget, "max-bytes", 0, "Limit serialized stdout bytes (0 disables)")
	f.StringVar(&o.fields, "fields", "", "Comma-separated entry fields")
	if !show {
		selectors(cmd, &o.sel)
		f.StringVar(&o.since, "since", "", "Inclusive RFC 3339 lower bound")
		f.StringVar(&o.until, "until", "", "Exclusive RFC 3339 upper bound")
		f.StringVar(&o.clock, "time-field", "", "Clock (published, seen, changed)")
		f.StringVar(&o.order, "order", "", "Sort direction (asc, desc)")
		f.StringVar(&o.cursor, "cursor", "", "Continue a page with the same filters")
		f.Int64Var(&o.after, "after-id", 0, "Only higher IDs, in ascending order")
		f.IntVar(&o.limit, "limit", 20, "Maximum number of entries (1..10000)")
	}
	return cmd
}

func bound(name, s string) (*int64, error) {
	if s == "" {
		return nil, nil
	}
	t, err := time.Parse(time.RFC3339Nano, s)
	if err != nil {
		return nil, invalid("invalid --%s %q: expected an RFC 3339 timestamp such as 2026-12-30T00:00:00Z", name, s)
	}
	// Both bounds round up because stored timestamps have millisecond resolution.
	v := t.UnixMilli()
	if t.Nanosecond()%1000000 != 0 {
		v++
	}
	return &v, nil
}

func (a *command) selection(cmd *cobra.Command, args []string, o *queryFlags) (model.Query, error) {
	q := model.Query{Clock: "published", Limit: 1}
	flags := cmd.Flags()
	if o.chars < 0 || o.budget < 0 {
		return q, invalid("output limits cannot be negative")
	}
	if len(args) > 0 {
		id, err := strconv.ParseInt(args[0], 10, 64)
		if err != nil || id <= 0 {
			return q, invalid("expected a positive entry ID")
		}
		q.ID = id
		if o.fields == "" {
			o.fields = "id,feed,external_id,title,link,author,summary,content,categories,published_at,updated_at,first_seen_at,changed_at,effective_at"
		}
		return q, nil
	}
	if !flags.Changed("max-chars") {
		o.chars = a.cfg.Output.MaxChars
	}
	if !flags.Changed("limit") {
		o.limit = a.cfg.Query.Limit
	}
	if !flags.Changed("order") {
		o.order = a.cfg.Query.Order
	}
	if !flags.Changed("time-field") {
		o.clock = a.cfg.Query.TimeField
	}
	if o.fields == "" {
		o.fields = "id,feed,effective_at,title,link"
		if a.format != "table" {
			o.fields += ",published_at,first_seen_at,summary"
		}
	}
	if !config.ValidOrder(o.order) || !config.ValidTime(o.clock) || o.limit < 1 || o.limit > 10000 {
		return q, invalid("expected order asc/desc, time field published/seen/changed and limit 1..10000")
	}
	q.Clock, q.Desc, q.Limit = o.clock, o.order == "desc", o.limit
	var err error
	if q.Since, err = bound("since", o.since); err != nil {
		return q, err
	}
	if q.Until, err = bound("until", o.until); err != nil {
		return q, err
	}
	if q.Since != nil && q.Until != nil && *q.Since >= *q.Until {
		return q, invalid("--since must precede --until at millisecond precision")
	}
	if flags.Changed("after-id") {
		if o.after < 0 || q.Since != nil || q.Until != nil || flags.Changed("time-field") || flags.Changed("order") && q.Desc {
			return q, invalid("--after-id requires a nonnegative ID, ascending order and no time filters")
		}
		q.Clock, q.Desc = "id", false
		q.After = &model.Position{Key: o.after, ID: o.after}
	}
	if o.cursor != "" {
		b, err := base64.RawURLEncoding.DecodeString(o.cursor)
		var cur cursor
		if err != nil || json.Unmarshal(b, &cur) != nil || cur.Clock != q.Clock || cur.Desc != q.Desc || cur.ID <= 0 || q.Clock == "id" && (cur.ID < o.after || cur.ID != cur.Key) {
			return q, invalid("invalid cursor or incompatible sort mode")
		}
		q.After = &cur.Position
	}
	if len(o.sel.Feeds)+len(o.sel.Groups) > 0 {
		feeds, err := app.Select(cmd.Context(), a.db, o.sel, true)
		if err != nil {
			return q, usageError{err}
		}
		q.Feeds = []int64{}
		for _, f := range feeds {
			q.Feeds = append(q.Feeds, f.ID)
		}
	}
	return q, nil
}

type cursor struct {
	Clock string
	Desc  bool
	model.Position
}

func next(q model.Query, e model.Entry) string {
	b, _ := json.Marshal(cursor{q.Clock, q.Desc, e.Position(q.Clock)})
	return base64.RawURLEncoding.EncodeToString(b)
}

func fields(e model.Entry) map[string]any {
	return map[string]any{"id": e.ID, "feed": e.Feed, "external_id": e.ExternalID, "title": e.Title, "author": e.Author, "link": e.Link, "content": e.Content, "summary": e.Summary, "categories": e.Categories, "published_at": e.Published, "updated_at": e.Updated, "first_seen_at": e.Seen, "changed_at": e.Changed, "effective_at": e.Effective}
}

func cell(v any) string {
	switch t := v.(type) {
	case *time.Time:
		if t == nil {
			return "-"
		}
		return t.Format(time.RFC3339Nano)
	case time.Time:
		return t.Format(time.RFC3339Nano)
	case []string:
		return clean(strings.Join(t, ", "))
	default:
		return clean(fmt.Sprint(v))
	}
}

func (o queryFlags) row(e model.Entry, names []string, format string, show bool) ([]byte, error) {
	src := fields(e)
	row := map[string]any{}
	var table []string
	for _, k := range names {
		v := src[k]
		if k == "summary" || k == "content" {
			s := v.(string)
			if o.plain {
				s = parser.Text(s)
			}
			if o.chars > 0 && len(s) > o.chars {
				n := 0
				for i := range s {
					if n == o.chars {
						s = s[:i]
						row["truncated"] = true
						break
					}
					n++
				}
			}
			v = s
		}
		row[k] = v
		if format == "table" {
			value := cell(v)
			if show {
				value = k + ": " + value
			}
			table = append(table, value)
		}
	}
	if format == "table" {
		sep := "\t"
		if show {
			sep = "\n"
		}
		return []byte(strings.Join(table, sep) + "\n"), nil
	}
	b, err := json.Marshal(row)
	if format == "jsonl" || show {
		b = append(b, '\n')
	}
	return b, err
}

func trailer(count int, cur string) []byte {
	var token any
	if cur != "" {
		token = cur
	}
	b, _ := json.Marshal(map[string]any{"count": count, "has_more": cur != "", "next_cursor": token})
	return append(append([]byte(`],"meta":`), b...), '}', '\n')
}

func (a *command) page(cmd *cobra.Command, q model.Query, o queryFlags) error {
	names := strings.Split(o.fields, ",")
	available := fields(model.Entry{})
	for i, k := range names {
		names[i] = strings.TrimSpace(k)
		if _, ok := available[names[i]]; !ok {
			return invalid("unknown entry field %q", k)
		}
	}
	show := q.ID != 0
	envelope := !show && a.format == "json"
	var buf bytes.Buffer
	if envelope {
		buf.WriteString(`{"entries":[`)
	}
	if a.format == "table" && !show {
		buf.WriteString(strings.ToUpper(strings.Join(names, "\t")) + "\n")
	}
	count := 0
	var last model.Entry
	var more bool
	var rowErr error
	// Keep a one-row lookahead. The last record needs no continuation token.
	var pending *model.Entry
	appendRow := func(e model.Entry, hasNext bool) bool {
		row, err := o.row(e, names, a.format, show)
		if err != nil {
			rowErr = err
			return false
		}
		extra := 0
		if envelope && o.budget > 0 {
			if count > 0 {
				extra++
			}
			token := ""
			if hasNext {
				token = next(q, e)
			}
			extra += len(trailer(count+1, token))
		}
		if o.budget > 0 && buf.Len()+len(row)+extra > o.budget {
			if count == 0 {
				rowErr = invalid("first entry exceeds --max-bytes; reduce fields or increase the budget")
			}
			return false
		}
		if envelope && count > 0 {
			buf.WriteByte(',')
		}
		buf.Write(row)
		count++
		last = e
		return true
	}
	err := a.db.Entries(cmd.Context(), q, func(e model.Entry) bool {
		if pending != nil {
			if !appendRow(*pending, true) || count == q.Limit {
				more = true
				return false
			}
		}
		pending = &e
		return true
	})
	if err != nil {
		return err
	}
	if pending != nil && !more {
		more = !appendRow(*pending, false)
	}
	if rowErr != nil {
		return rowErr
	}
	if show && count == 0 {
		return fmt.Errorf("entry %d not found", q.ID)
	}
	token := ""
	if more {
		token = next(q, last)
	}
	if envelope {
		buf.Write(trailer(count, token))
	}
	if o.budget > 0 && buf.Len() > o.budget {
		return invalid("output exceeds --max-bytes")
	}
	if more && !envelope && !a.quiet {
		fmt.Fprintln(cmd.ErrOrStderr(), "Next cursor:", token)
	}
	_, err = a.out.Write(buf.Bytes())
	return err
}
