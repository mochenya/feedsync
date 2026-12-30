// Package app coordinates subscription selection and independent feed updates.
package app

import (
	"context"
	"fmt"
	"slices"

	"github.com/mochenya/feedsync/internal/model"
)

// Catalog provides subscription snapshots for selection.
type Catalog interface {
	Feeds(context.Context, bool) ([]model.Feed, error)
	Groups(context.Context) ([]model.Group, error)
}

// Select resolves a union of selectors in feed ID order, rejecting typos.
func Select(ctx context.Context, c Catalog, sel model.Selector, archived bool) ([]model.Feed, error) {
	all, err := c.Feeds(ctx, archived)
	if err != nil {
		return nil, err
	}
	if len(sel.Groups)+len(sel.Feeds) == 0 {
		return all, nil
	}
	if len(sel.Groups) > 0 {
		groups, err := c.Groups(ctx)
		if err != nil {
			return nil, err
		}
		for _, name := range sel.Groups {
			if !slices.ContainsFunc(groups, func(g model.Group) bool { return g.Name == name }) {
				return nil, fmt.Errorf("group %q not found", name)
			}
		}
	}
	for _, name := range sel.Feeds {
		if !slices.ContainsFunc(all, func(f model.Feed) bool { return f.Name == name }) {
			return nil, fmt.Errorf("feed %q not found", name)
		}
	}
	out := []model.Feed{}
	for _, f := range all {
		if slices.Contains(sel.Feeds, f.Name) || slices.ContainsFunc(f.Groups, func(name string) bool { return slices.Contains(sel.Groups, name) }) {
			out = append(out, f)
		}
	}
	return out, nil
}
