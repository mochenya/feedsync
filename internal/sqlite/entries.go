package sqlite

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/mochenya/feedsync/internal/model"
)

// Apply commits articles and validators together. A nil document only changes state.
func (s *Store) Apply(ctx context.Context, f model.Feed, doc *model.Document) (added, updated int, err error) {
	err = s.write(ctx, func(tx *sql.Tx) error {
		st := f.State
		if doc != nil {
			if _, err := tx.ExecContext(ctx, `UPDATE feeds SET title=?,site_url=?,description=?,language=? WHERE id=?`, doc.Title, doc.SiteURL, doc.Description, doc.Language, f.ID); err != nil {
				return err
			}
			now := time.Now().UTC()
			for _, e := range doc.Entries {
				var hash string
				err := tx.QueryRowContext(ctx, "SELECT hash FROM entries WHERE feed_id=? AND external_id=?", f.ID, e.ExternalID).Scan(&hash)
				switch {
				case errors.Is(err, sql.ErrNoRows):
					added++
				case err != nil:
					return err
				case hash == e.Hash:
					continue
				default:
					updated++
				}
				cats, err := json.Marshal(e.Categories)
				if err != nil {
					return err
				}
				_, err = tx.ExecContext(ctx, `INSERT INTO entries(feed_id,external_id,hash,title,link,author,summary,content,categories,published,updated,seen,changed)
      VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?)
      ON CONFLICT(feed_id,external_id) DO UPDATE SET hash=excluded.hash,title=excluded.title,link=excluded.link,
       author=excluded.author,summary=excluded.summary,content=excluded.content,categories=excluded.categories,
       published=excluded.published,updated=excluded.updated,changed=excluded.changed`,
					f.ID, e.ExternalID, e.Hash, e.Title, e.Link, e.Author, e.Summary, e.Content, string(cats), model.Millis(e.Published), model.Millis(e.Updated), now.UnixMilli(), now.UnixMilli())
				if err != nil {
					return err
				}
			}
			if added+updated > 0 {
				st.Changed = &now
			}
		}
		// Roll back the entire result if the feed changed during the request.
		return affected(tx.ExecContext(ctx, `UPDATE sync_state SET revision=revision+1,etag=?,modified=?,hash=?,attempt=?,success=?,changed=?,retry=?,limited=?,http=?,error=?,failures=?
    WHERE feed_id=? AND revision=? AND EXISTS(SELECT 1 FROM feeds WHERE id=? AND url=? AND enabled AND NOT archived)`,
			st.ETag, st.Modified, st.Hash, model.Millis(st.Attempt), model.Millis(st.Success), model.Millis(st.Changed), model.Millis(st.Retry), st.Limited, st.HTTP, st.Error, st.Failures,
			f.ID, st.Revision, f.ID, f.URL))
	})
	if err != nil {
		return 0, 0, err
	}
	return
}

// Entries visits rows in keyset order. The visitor may stop early at the output budget.
func (s *Store) Entries(ctx context.Context, q model.Query, visit func(model.Entry) bool) error {
	clock := map[string]string{"published": "coalesce(e.published,e.seen)", "changed": "e.changed", "seen": "e.seen", "id": "e.id"}[q.Clock]
	if clock == "" {
		return fmt.Errorf("invalid query clock")
	}
	dir, cmp := " ASC", ">"
	if q.Desc {
		dir, cmp = " DESC", "<"
	}
	query := `SELECT e.id,f.name,e.external_id,e.title,e.link,e.author,e.summary,e.content,e.categories,e.published,e.updated,e.seen,e.changed
 FROM entries e JOIN feeds f ON f.id=e.feed_id WHERE 1`
	var args []any
	if q.ID > 0 {
		query += " AND e.id=?"
		args = append(args, q.ID)
	}
	if q.Feeds != nil {
		ids, err := json.Marshal(q.Feeds)
		if err != nil {
			return err
		}
		query += " AND e.feed_id IN (SELECT value FROM json_each(?))"
		args = append(args, string(ids))
	}
	if q.Since != nil {
		query += " AND " + clock + ">=?"
		args = append(args, *q.Since)
	}
	if q.Until != nil {
		query += " AND " + clock + "<?"
		args = append(args, *q.Until)
	}
	if q.After != nil {
		query += " AND (" + clock + ",e.id)" + cmp + "(?,?)"
		args = append(args, q.After.Key, q.After.ID)
	}
	query += " ORDER BY " + clock + dir + ",e.id" + dir + " LIMIT ?"
	args = append(args, q.Limit+1)
	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var e model.Entry
		var pub, up *int64
		var seen, changed int64
		var cats string
		err = rows.Scan(&e.ID, &e.Feed, &e.ExternalID, &e.Title, &e.Link, &e.Author, &e.Summary, &e.Content, &cats, &pub, &up, &seen, &changed)
		if err != nil {
			return err
		}
		if err = json.Unmarshal([]byte(cats), &e.Categories); err != nil {
			return err
		}
		e.Published, e.Updated = model.Time(pub), model.Time(up)
		e.Seen, e.Changed = *model.Time(&seen), *model.Time(&changed)
		e.Effective = e.Seen
		if e.Published != nil {
			e.Effective = *e.Published
		}
		if !visit(e) {
			break
		}
	}
	return rows.Err()
}
