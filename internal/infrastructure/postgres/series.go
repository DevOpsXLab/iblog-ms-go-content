package postgres

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/iBlog/iblog-ms-go-content/internal/domain/label"
	"github.com/iBlog/iblog-ms-go-content/internal/domain/post"
	"github.com/iBlog/iblog-ms-go-content/internal/domain/series"
	"github.com/iBlog/iblog-ms-go-content/internal/domain/shared/errs"
	"github.com/iBlog/iblog-ms-go-content/internal/infrastructure/pgxx"
)

// Labels implements label.Repository.
type Labels struct{ Pool *pgxpool.Pool }

var _ label.Repository = (*Labels)(nil)

func (r *Labels) Create(ctx context.Context, l label.Label) (label.Label, error) {
	err := r.Pool.QueryRow(ctx, `INSERT INTO labels (name, color) VALUES ($1,$2) RETURNING id`, l.Name, l.Color).Scan(&l.ID)
	if pgxx.IsUniqueViolation(err, "labels_name_key") {
		return l, errs.Conflict("label.exists", "label already exists")
	}
	return l, err
}

func (r *Labels) List(ctx context.Context) ([]label.Label, error) {
	rows, err := r.Pool.Query(ctx, `SELECT id, name, color FROM labels ORDER BY lower(name)`)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[label.Label])
}

func (r *Labels) Delete(ctx context.Context, id int64) error {
	t, err := r.Pool.Exec(ctx, `DELETE FROM labels WHERE id=$1`, id)
	if err == nil && t.RowsAffected() == 0 {
		return errs.NotFound("label.not_found", "label not found")
	}
	return err
}

func (r *Labels) SetForPost(ctx context.Context, postID int64, ids []int64) error {
	return pgxx.WithTx(ctx, r.Pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `DELETE FROM post_labels WHERE post_id=$1`, postID); err != nil {
			return err
		}
		t, err := tx.Exec(ctx, `INSERT INTO post_labels (post_id, label_id) SELECT $1, id FROM labels WHERE id = ANY($2)`, postID, ids)
		if err != nil {
			return err
		}
		if t.RowsAffected() != int64(len(ids)) {
			return errs.Invalid("label.unknown", "unknown label")
		}
		return nil
	})
}

func (r *Labels) ForPosts(ctx context.Context, postIDs []int64) (map[int64][]int64, error) {
	rows, err := r.Pool.Query(ctx, `SELECT post_id, label_id FROM post_labels WHERE post_id = ANY($1) ORDER BY post_id, label_id`, postIDs)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[int64][]int64{}
	for rows.Next() {
		var p, l int64
		if err := rows.Scan(&p, &l); err != nil {
			return nil, err
		}
		out[p] = append(out[p], l)
	}
	return out, rows.Err()
}

// Series implements series.Repository.
type Series struct{ Pool *pgxpool.Pool }

var _ series.Repository = (*Series)(nil)

func (r *Series) NextID(ctx context.Context) (int64, error) {
	var id int64
	return id, r.Pool.QueryRow(ctx, `SELECT nextval(pg_get_serial_sequence('series', 'id'))`).Scan(&id)
}

const seriesCols = `id, author_id, slug, title, description, created_at, updated_at, version,
	ARRAY(SELECT post_id FROM series_posts sp WHERE sp.series_id = s.id ORDER BY position)`

func (r *Series) one(ctx context.Context, where string, arg any) (*series.Series, error) {
	var x series.Snapshot
	err := r.Pool.QueryRow(ctx, `SELECT `+seriesCols+` FROM series s WHERE `+where, arg).
		Scan(&x.ID, &x.AuthorID, &x.Slug, &x.Title, &x.Description, &x.CreatedAt, &x.UpdatedAt, &x.Version, &x.PostIDs)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, errs.NotFound("series.not_found", "series not found")
	}
	if err != nil {
		return nil, err
	}
	return series.Rehydrate(x), nil
}

func (r *Series) ByID(ctx context.Context, id int64) (*series.Series, error) {
	return r.one(ctx, "id = $1", id)
}

func (r *Series) BySlug(ctx context.Context, slug string) (*series.Series, error) {
	return r.one(ctx, "slug = $1", slug)
}

func (r *Series) OfPost(ctx context.Context, postID int64) (*series.Series, error) {
	s, err := r.one(ctx, "id = (SELECT series_id FROM series_posts WHERE post_id = $1)", postID)
	if errs.Is(err, "series.not_found") {
		return nil, nil
	}
	return s, err
}

func (r *Series) ByAuthor(ctx context.Context, authorID int64) ([]*series.Series, error) {
	rows, err := r.Pool.Query(ctx, `SELECT `+seriesCols+` FROM series s WHERE author_id=$1 ORDER BY updated_at DESC, id DESC LIMIT 200`, authorID)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (*series.Series, error) {
		var x series.Snapshot
		err := row.Scan(&x.ID, &x.AuthorID, &x.Slug, &x.Title, &x.Description, &x.CreatedAt, &x.UpdatedAt, &x.Version, &x.PostIDs)
		return series.Rehydrate(x), err
	})
}

func (r *Series) Save(ctx context.Context, s *series.Series) error {
	if !s.Changed() {
		return nil
	}
	next := s.Version() + 1
	err := pgxx.WithTx(ctx, r.Pool, func(tx pgx.Tx) error {
		if s.Version() == 0 {
			if _, err := tx.Exec(ctx, `INSERT INTO series (id, author_id, slug, title, description, created_at, updated_at, version)
				VALUES ($1,$2,$3,$4,$5,$6,$7,$8)`, s.ID(), s.AuthorID(), s.Slug(), s.Title(), s.Description(), s.CreatedAt(), s.UpdatedAt(), next); err != nil {
				return err
			}
		} else {
			t, err := tx.Exec(ctx, `UPDATE series SET title=$2, description=$3, updated_at=$4, version=$5 WHERE id=$1 AND version=$6`,
				s.ID(), s.Title(), s.Description(), s.UpdatedAt(), next, s.Version())
			if err != nil {
				return err
			}
			if t.RowsAffected() == 0 {
				return errs.Conflict("series.stale", "the series changed meanwhile, reload it")
			}
		}
		if _, err := tx.Exec(ctx, `DELETE FROM series_posts WHERE series_id=$1`, s.ID()); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, `INSERT INTO series_posts (series_id, post_id, position)
			SELECT $1, id, ord::int FROM unnest($2::bigint[]) WITH ORDINALITY AS u(id, ord)`, s.ID(), s.PostIDs())
		if pgxx.IsUniqueViolation(err, "series_posts_post_key") {
			return errs.Conflict("series.post_taken", "a post is already in another series")
		}
		return err
	})
	if err == nil {
		s.Saved(next)
	}
	return err
}

func (r *Series) Delete(ctx context.Context, s *series.Series) error {
	_, err := r.Pool.Exec(ctx, `DELETE FROM series WHERE id=$1`, s.ID())
	return err
}

func (r *Series) Parts(ctx context.Context, s *series.Series) ([]series.Part, error) {
	rows, err := r.Pool.Query(ctx, `SELECT sp.position, p.id, p.title, p.slug, p.status, p.published_at
		FROM series_posts sp JOIN posts p ON p.id = sp.post_id WHERE sp.series_id=$1 ORDER BY sp.position`, s.ID())
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (series.Part, error) {
		var p series.Part
		var st string
		err := row.Scan(&p.Position, &p.PostID, &p.Title, &p.Slug, &st, &p.PublishedAt)
		p.Status = post.Status(st)
		return p, err
	})
}

func (r *Series) Owned(ctx context.Context, authorID int64, ids []int64) (map[int64]bool, error) {
	rows, err := r.Pool.Query(ctx, `SELECT id FROM posts WHERE author_id=$1 AND id = ANY($2)`, authorID, ids)
	if err != nil {
		return nil, err
	}
	got, err := pgx.CollectRows(rows, pgx.RowTo[int64])
	out := make(map[int64]bool, len(got))
	for _, id := range got {
		out[id] = true
	}
	return out, err
}

func (r *Series) DeleteByAuthor(ctx context.Context, authorID int64) error {
	_, err := r.Pool.Exec(ctx, `DELETE FROM series WHERE author_id=$1`, authorID)
	return err
}
