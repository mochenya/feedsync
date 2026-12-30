package sqlite

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"

	"github.com/mochenya/feedsync/internal/model"
)

// Groups returns all groups with active membership counts.
func (s *Store) Groups(ctx context.Context) ([]model.Group, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT g.id,g.name,g.note,count(f.id)
 FROM groups g LEFT JOIN feed_groups m ON m.group_id=g.id
 LEFT JOIN feeds f ON f.id=m.feed_id AND NOT f.archived GROUP BY g.id ORDER BY g.name`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []model.Group{}
	for rows.Next() {
		var g model.Group
		if err = rows.Scan(&g.ID, &g.Name, &g.Note, &g.Count); err != nil {
			return nil, err
		}
		out = append(out, g)
	}
	return out, rows.Err()
}

const feedSQL = `SELECT f.id,f.name,f.url,f.note,f.enabled,f.archived,f.title,f.site_url,f.description,f.language,
 (SELECT json_group_array(g.name ORDER BY g.name) FROM feed_groups m JOIN groups g ON g.id=m.group_id WHERE m.feed_id=f.id),
 s.revision,s.etag,s.modified,s.hash,s.attempt,s.success,s.changed,s.retry,s.limited,s.http,s.error,s.failures
 FROM feeds f JOIN sync_state s ON f.id=s.feed_id`

// Feeds returns subscriptions, including archived feeds when requested.
func (s *Store) Feeds(ctx context.Context, all bool) ([]model.Feed, error) {
	q := feedSQL
	if !all {
		q += " WHERE NOT archived"
	}
	rows, err := s.db.QueryContext(ctx, q+" ORDER BY f.id")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []model.Feed{}
	for rows.Next() {
		f, err := scanFeed(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, f)
	}
	return out, rows.Err()
}

// Feed reloads a single subscription and its latest committed state.
func (s *Store) Feed(ctx context.Context, id int64) (model.Feed, error) {
	return scanFeed(s.db.QueryRowContext(ctx, feedSQL+" WHERE f.id=?", id))
}

func scanFeed(row interface{ Scan(...any) error }) (model.Feed, error) {
	var f model.Feed
	var groups string
	var attempt, success, changed, retry *int64
	s := &f.State
	err := row.Scan(&f.ID, &f.Name, &f.URL, &f.Note, &f.Enabled, &f.Archived, &f.Title, &f.SiteURL, &f.Description, &f.Language, &groups,
		&s.Revision, &s.ETag, &s.Modified, &s.Hash, &attempt, &success, &changed, &retry, &s.Limited, &s.HTTP, &s.Error, &s.Failures)
	if err != nil {
		return f, err
	}
	s.Attempt, s.Success, s.Changed, s.Retry = model.Time(attempt), model.Time(success), model.Time(changed), model.Time(retry)
	return f, json.Unmarshal([]byte(groups), &f.Groups)
}

// Import atomically adds new groups and feeds. Conflicting names abort the import.
func (s *Store) Import(ctx context.Context, subs model.Subscriptions) error {
	if subs.Version != 1 {
		return fmt.Errorf("unsupported subscription version %d", subs.Version)
	}
	return s.write(ctx, func(tx *sql.Tx) error {
		for _, g := range subs.Groups {
			if err := model.CheckName(g.Name); err != nil {
				return err
			}
			if _, err := tx.ExecContext(ctx, "INSERT INTO groups(name,note) VALUES(?,?)", g.Name, g.Note); err != nil {
				return fmt.Errorf("group %q: %w", g.Name, err)
			}
		}
		for _, f := range subs.Feeds {
			if err := f.Validate(); err != nil {
				return err
			}
			r, err := tx.ExecContext(ctx, "INSERT INTO feeds(name,url,note,enabled) VALUES(?,?,?,?)", f.Name, f.URL, f.Note, f.Enabled)
			if err != nil {
				return fmt.Errorf("feed %q: %w", f.Name, err)
			}
			id, err := r.LastInsertId()
			if err != nil {
				return err
			}
			if _, err = tx.ExecContext(ctx, "INSERT INTO sync_state(feed_id) VALUES(?)", id); err != nil {
				return err
			}
			for _, g := range f.Groups {
				if err = affected(tx.ExecContext(ctx, "INSERT INTO feed_groups SELECT ?,id FROM groups WHERE name=?", id, g)); err != nil {
					return fmt.Errorf("attach group %q: %w", g, err)
				}
			}
		}
		return nil
	})
}

// ChangeGroup updates a group's note, removes it, or changes membership.
func (s *Store) ChangeGroup(ctx context.Context, op, name, value string) error {
	var q string
	args := []any{name, value}
	switch op {
	case "update":
		q = "UPDATE groups SET note=?2 WHERE name=?1"
	case "remove":
		q = "DELETE FROM groups WHERE name=?"
		args = args[:1]
	case "attach":
		q = "INSERT INTO feed_groups SELECT f.id,g.id FROM groups g,feeds f WHERE g.name=? AND f.name=? AND NOT f.archived"
	case "detach":
		q = "DELETE FROM feed_groups WHERE group_id=(SELECT id FROM groups WHERE name=?) AND feed_id=(SELECT id FROM feeds WHERE name=?)"
	default:
		return fmt.Errorf("unknown operation %q", op)
	}
	return affected(s.db.ExecContext(ctx, q, args...))
}

// ChangeFeed updates one subscription. URL changes invalidate all remote validators.
func (s *Store) ChangeFeed(ctx context.Context, old, f model.Feed, purge bool) error {
	if purge {
		return affected(s.db.ExecContext(ctx, "DELETE FROM feeds WHERE id=?", old.ID))
	}
	if err := f.Validate(); err != nil {
		return err
	}
	return s.write(ctx, func(tx *sql.Tx) error {
		err := affected(tx.ExecContext(ctx, `UPDATE feeds SET name=?,url=?,note=?,enabled=?,archived=?
   WHERE id=? AND name=? AND url=? AND note=? AND enabled=? AND archived=?`, f.Name, f.URL, f.Note, f.Enabled, f.Archived, old.ID, old.Name, old.URL, old.Note, old.Enabled, old.Archived))
		if err != nil {
			return err
		}
		if old.URL != f.URL {
			if _, err = tx.ExecContext(ctx, "UPDATE feeds SET title='',site_url='',description='',language='' WHERE id=?", old.ID); err != nil {
				return err
			}
			_, err = tx.ExecContext(ctx, "INSERT OR REPLACE INTO sync_state(feed_id,revision) SELECT feed_id,revision+1 FROM sync_state WHERE feed_id=?", old.ID)
		}
		return err
	})
}

// EntryCount returns the number of retained articles.
func (s *Store) EntryCount(ctx context.Context) (int, error) {
	var n int
	err := s.db.QueryRowContext(ctx, "SELECT count(*) FROM entries").Scan(&n)
	return n, err
}
