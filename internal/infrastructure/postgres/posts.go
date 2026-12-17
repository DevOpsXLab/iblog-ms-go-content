// Package postgres stores posts and categories in the content database.
package postgres

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/iBlog/iblog-ms-go-content/internal/application"
	"github.com/iBlog/iblog-ms-go-content/internal/domain/post"
	"github.com/iBlog/iblog-ms-go-content/internal/domain/shared/errs"
	"github.com/iBlog/iblog-ms-go-content/internal/infrastructure/outbox"
	"github.com/iBlog/iblog-ms-go-content/internal/infrastructure/pgxx"
	"github.com/iBlog/iblog-ms-go-content/internal/infrastructure/purgeack"
)

type Posts struct{ Pool *pgxpool.Pool }

var (
	_ post.Repository         = (*Posts)(nil)
	_ application.PurgeWriter = (*Posts)(nil)
)

func (r *Posts) NextID(ctx context.Context) (int64, error) {
	var id int64
	err := r.Pool.QueryRow(ctx, `SELECT nextval('posts_id_seq')`).Scan(&id)
	return id, err
}

func (r *Posts) Save(ctx context.Context, posts ...*post.Post) error {
	return pgxx.WithTx(ctx, r.Pool, func(tx pgx.Tx) error {
		for _, p := range posts {
			if err := save(ctx, tx, p); err != nil {
				return err
			}
		}
		return nil
	})
}

func (r *Posts) SavePurge(ctx context.Context, userID int64, posts []*post.Post) error {
	return pgxx.WithTx(ctx, r.Pool, func(tx pgx.Tx) error {
		for _, p := range posts {
			if err := save(ctx, tx, p); err != nil {
				return err
			}
		}
		// Their series go too (the posts are already gone).
		if _, err := tx.Exec(ctx, `DELETE FROM series WHERE author_id=$1`, userID); err != nil {
			return err
		}
		return outbox.Add(ctx, tx, purgeack.Ack(ctx, service, userID))
	})
}

func nullID(id int64) *int64 {
	if id == 0 {
		return nil
	}
	return &id
}

func save(ctx context.Context, tx pgx.Tx, p *post.Post) error {
	orig := p.OriginalVersion()
	events := p.PullEvents()
	if len(events) == 0 {
		return nil
	}
	t := p.Text()
	switch {
	case p.Deleted():
		if _, err := tx.Exec(ctx, `DELETE FROM posts WHERE id=$1`, p.ID()); err != nil {
			return err
		}
	case orig == 0:
		if _, err := tx.Exec(ctx, `INSERT INTO posts (id, author_id, publication_id, slug, title, subtitle, body, cover_url,
			canonical_url, category_id, tags, status, publish_at, published_at, created_at, updated_at, version)
			VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17)`,
			p.ID(), p.AuthorID(), p.PublicationID(), p.Slug(), t.Title, t.Subtitle, t.Body, t.CoverURL,
			t.CanonicalURL, nullID(t.CategoryID), t.Tags, p.Status(), p.PublishAt(), p.PublishedAt(),
			p.CreatedAt(), p.UpdatedAt(), p.Version()); err != nil {
			return err
		}
	default:
		tag, err := tx.Exec(ctx, `UPDATE posts SET publication_id=$2, title=$3, subtitle=$4, body=$5, cover_url=$6,
			canonical_url=$7, category_id=$8, tags=$9, status=$10, publish_at=$11, published_at=$12, updated_at=$13, version=$14
			WHERE id=$1 AND version=$15`,
			p.ID(), p.PublicationID(), t.Title, t.Subtitle, t.Body, t.CoverURL, t.CanonicalURL, nullID(t.CategoryID),
			t.Tags, p.Status(), p.PublishAt(), p.PublishedAt(), p.UpdatedAt(), p.Version(), orig)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return errs.Conflict("post.concurrent_update", "post changed meanwhile, try again")
		}
		for _, rv := range p.PullRevisions() {
			if _, err := tx.Exec(ctx, `INSERT INTO post_revisions (post_id, version, title, subtitle, body, editor_id, created_at)
				VALUES ($1,$2,$3,$4,$5,$6,$7) ON CONFLICT DO NOTHING`,
				p.ID(), rv.Version, rv.Title, rv.Subtitle, rv.Body, rv.EditorID, rv.CreatedAt); err != nil {
				return err
			}
		}
	}
	return outbox.Add(ctx, tx, toOutbox(ctx, p, orig+1, events)...)
}

const cols = `id, author_id, publication_id, slug, title, subtitle, body, cover_url, canonical_url,
	COALESCE(category_id, 0), tags, status, publish_at, published_at, created_at, updated_at, version`

func scan(row pgx.Row) (*post.Post, error) {
	var s post.Snapshot
	var status string
	err := row.Scan(&s.ID, &s.AuthorID, &s.PublicationID, &s.Slug, &s.Text.Title, &s.Text.Subtitle, &s.Text.Body,
		&s.Text.CoverURL, &s.Text.CanonicalURL, &s.Text.CategoryID, &s.Text.Tags, &status, &s.PublishAt,
		&s.PublishedAt, &s.CreatedAt, &s.UpdatedAt, &s.Version)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, post.ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	s.Status = post.Status(status)
	return post.Rehydrate(s), nil
}

func (r *Posts) many(ctx context.Context, sql string, args ...any) ([]*post.Post, error) {
	rows, err := r.Pool.Query(ctx, sql, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*post.Post
	for rows.Next() {
		p, err := scan(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

func (r *Posts) ByID(ctx context.Context, id int64) (*post.Post, error) {
	return scan(r.Pool.QueryRow(ctx, `SELECT `+cols+` FROM posts WHERE id=$1`, id))
}

func (r *Posts) BySlug(ctx context.Context, slug string) (*post.Post, error) {
	return scan(r.Pool.QueryRow(ctx, `SELECT `+cols+` FROM posts WHERE slug=$1`, slug))
}

func (r *Posts) ByIDs(ctx context.Context, ids []int64) ([]*post.Post, error) {
	return r.many(ctx, `SELECT `+cols+` FROM posts WHERE id = ANY($1)`, ids)
}

func (r *Posts) ByAuthor(ctx context.Context, authorID int64) ([]*post.Post, error) {
	return r.many(ctx, `SELECT `+cols+` FROM posts WHERE author_id=$1`, authorID)
}

func (r *Posts) ByPublication(ctx context.Context, publicationID int64) ([]*post.Post, error) {
	return r.many(ctx, `SELECT `+cols+` FROM posts WHERE publication_id=$1`, publicationID)
}

// List pages with a keyset cursor "<unix-nanos>.<id>" on published_at (feed)
// or updated_at (drafts), newest first.
func (r *Posts) List(ctx context.Context, q post.Query) ([]*post.Post, string, error) {
	var where []string
	var args []any
	arg := func(v any) string { args = append(args, v); return "$" + strconv.Itoa(len(args)) }

	order := "published_at"
	switch {
	case q.Drafts:
		order = "updated_at"
		where = append(where, "status IN ('draft','scheduled')")
	case q.Status != "" && q.Status != post.StatusPublished:
		order = "updated_at"
		where = append(where, "status = "+arg(string(q.Status)))
	default:
		where = append(where, "status = 'published'")
	}
	if q.Search != "" {
		s := arg(q.Search)
		where = append(where, "(search @@ websearch_to_tsquery('simple', "+s+") OR title ILIKE '%' || "+s+" || '%')")
	}
	if len(q.IDs) > 0 {
		where = append(where, "id = ANY("+arg(q.IDs)+")")
	}
	if q.AuthorID != 0 {
		where = append(where, "author_id = "+arg(q.AuthorID))
	}
	if q.PublicationID != 0 {
		where = append(where, "publication_id = "+arg(q.PublicationID))
	}
	if q.CategoryID != 0 {
		where = append(where, "category_id = "+arg(q.CategoryID))
	}
	if q.LabelID != 0 {
		where = append(where, "EXISTS (SELECT 1 FROM post_labels l WHERE l.post_id = posts.id AND l.label_id = "+arg(q.LabelID)+")")
	}
	if q.Tag != "" {
		where = append(where, arg(strings.ToLower(q.Tag))+" = ANY(tags)")
	}
	if q.Cursor != "" {
		at, id, err := decodeCursor(q.Cursor)
		if err != nil {
			return nil, "", errs.Invalid("post.cursor_invalid", "cursor is not valid")
		}
		where = append(where, fmt.Sprintf("(%s, id) < (%s, %s)", order, arg(at), arg(id)))
	}
	sql := `SELECT ` + cols + ` FROM posts WHERE ` + strings.Join(where, " AND ") +
		fmt.Sprintf(" ORDER BY %s DESC, id DESC LIMIT %s", order, arg(q.Limit+1))
	ps, err := r.many(ctx, sql, args...)
	if err != nil || len(ps) <= q.Limit {
		return ps, "", err
	}
	ps = ps[:q.Limit]
	last := ps[len(ps)-1]
	at := last.UpdatedAt()
	if order == "published_at" && last.PublishedAt() != nil {
		at = *last.PublishedAt()
	}
	return ps, encodeCursor(at, last.ID()), nil
}

func encodeCursor(at time.Time, id int64) string {
	return base64.RawURLEncoding.EncodeToString([]byte(strconv.FormatInt(at.UnixNano(), 10) + "." + strconv.FormatInt(id, 10)))
}

func decodeCursor(c string) (time.Time, int64, error) {
	b, err := base64.RawURLEncoding.DecodeString(c)
	if err != nil {
		return time.Time{}, 0, err
	}
	ns, id, ok := strings.Cut(string(b), ".")
	if !ok {
		return time.Time{}, 0, errors.New("cursor: no separator")
	}
	n, err := strconv.ParseInt(ns, 10, 64)
	if err != nil {
		return time.Time{}, 0, err
	}
	i, err := strconv.ParseInt(id, 10, 64)
	return time.Unix(0, n).UTC(), i, err
}

func (r *Posts) Revisions(ctx context.Context, postID int64) ([]post.Revision, error) {
	rows, err := r.Pool.Query(ctx, `SELECT version, title, subtitle, body, editor_id, created_at
		FROM post_revisions WHERE post_id=$1 ORDER BY version DESC`, postID)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (post.Revision, error) {
		var rv post.Revision
		err := row.Scan(&rv.Version, &rv.Title, &rv.Subtitle, &rv.Body, &rv.EditorID, &rv.CreatedAt)
		return rv, err
	})
}

func (r *Posts) Tags(ctx context.Context, limit int) ([]post.TagCount, error) {
	rows, err := r.Pool.Query(ctx, `SELECT tag, count(*) FROM posts, unnest(tags) AS tag
		WHERE status = 'published' GROUP BY tag ORDER BY count(*) DESC, tag LIMIT $1`, limit)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[post.TagCount])
}

func (r *Posts) Related(ctx context.Context, p *post.Post, limit int) ([]*post.Post, error) {
	t := p.Text()
	return r.many(ctx, `SELECT `+cols+` FROM posts
		WHERE status = 'published' AND id <> $1 AND (tags && $2 OR (category_id IS NOT NULL AND category_id = $3))
		ORDER BY cardinality(ARRAY(SELECT unnest(tags) INTERSECT SELECT unnest($2::text[]))) * 2
			+ CASE WHEN category_id = $3 THEN 1 ELSE 0 END DESC, published_at DESC, id DESC
		LIMIT $4`, p.ID(), t.Tags, t.CategoryID, limit)
}
