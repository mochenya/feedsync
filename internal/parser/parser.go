// Package parser translates RSS, Atom and JSON Feed documents into local articles.
package parser

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/mmcdole/gofeed"
	"github.com/mochenya/feedsync/internal/model"
	"golang.org/x/net/html"
)

// Digest returns a stable digest of response bytes.
func Digest(b []byte) string { return fmt.Sprintf("%x", sha256.Sum256(b)) }

// Parse normalizes feed items, keeping the first occurrence of a duplicate ID.
func Parse(body []byte) (*model.Document, error) {
	feed, err := gofeed.NewParser().Parse(bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	d := &model.Document{Title: feed.Title, SiteURL: feed.Link, Description: feed.Description, Language: feed.Language}
	seen := make(map[string]bool)
	for _, i := range feed.Items {
		e := model.Entry{Title: i.Title, Link: i.Link, Summary: i.Description, Content: i.Content, Categories: append([]string{}, i.Categories...), Published: i.PublishedParsed, Updated: i.UpdatedParsed}
		if i.Author != nil {
			e.Author = i.Author.Name
		}
		switch {
		case strings.TrimSpace(i.GUID) != "":
			e.ExternalID = "guid:" + strings.TrimSpace(i.GUID)
		case strings.TrimSpace(i.Link) != "":
			e.ExternalID = "link:" + strings.TrimSpace(i.Link)
		default:
			key := e.Title
			if key == "" {
				key = e.Summary + "\x00" + e.Content
			}
			e.ExternalID = "hash:" + Digest([]byte(fmt.Sprintf("%s\x00%v", key, e.Published)))
		}
		if seen[e.ExternalID] {
			continue
		}
		seen[e.ExternalID] = true
		b, err := json.Marshal(e)
		if err != nil {
			return nil, err
		}
		e.Hash = Digest(b)
		d.Entries = append(d.Entries, e)
	}
	return d, nil
}

// Text removes markup for display without changing stored content.
func Text(s string) string {
	z := html.NewTokenizer(strings.NewReader(s))
	var buf strings.Builder
	skip := false
	for {
		tt := z.Next()
		switch tt {
		case html.ErrorToken:
			return strings.Join(strings.Fields(buf.String()), " ")
		case html.StartTagToken, html.EndTagToken:
			name, _ := z.TagName()
			switch string(name) {
			case "script", "style":
				skip = tt == html.StartTagToken
			case "p", "div", "li", "br", "tr", "h1", "h2", "h3":
				buf.WriteByte(' ')
			}
		case html.TextToken:
			if !skip {
				buf.Write(z.Text())
			}
		}
	}
}
