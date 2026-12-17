package postgres

import (
	"context"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/iBlog/iblog-ms-go-content/internal/domain/category"
	"github.com/iBlog/iblog-ms-go-content/internal/domain/shared/errs"
	"github.com/iBlog/iblog-ms-go-content/internal/infrastructure/pgxx"
)

type Categories struct{ Pool *pgxpool.Pool }

var _ category.Repository = (*Categories)(nil)

func (r *Categories) Create(ctx context.Context, c category.Category) (category.Category, error) {
	err := r.Pool.QueryRow(ctx, `INSERT INTO categories (name) VALUES ($1) RETURNING id`, c.Name).Scan(&c.ID)
	if pgxx.IsUniqueViolation(err, "categories_name_key") {
		return c, errs.Conflict("category.exists", "category already exists")
	}
	return c, err
}

func (r *Categories) List(ctx context.Context) ([]category.Category, error) {
	rows, err := r.Pool.Query(ctx, `SELECT id, name FROM categories ORDER BY lower(name)`)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[category.Category])
}

func (r *Categories) Exists(ctx context.Context, id int64) (bool, error) {
	var ok bool
	err := r.Pool.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM categories WHERE id=$1)`, id).Scan(&ok)
	return ok, err
}

func (r *Categories) Delete(ctx context.Context, id int64) error {
	t, err := r.Pool.Exec(ctx, `DELETE FROM categories WHERE id=$1`, id)
	if err == nil && t.RowsAffected() == 0 {
		return errs.NotFound("category.not_found", "category not found")
	}
	return err
}
