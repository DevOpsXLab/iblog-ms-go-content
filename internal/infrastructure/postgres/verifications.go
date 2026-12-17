package postgres

import (
	"context"

	"github.com/jackc/pgx/v5/pgxpool"
)

// Verifications projects identity's EmailVerified events.
type Verifications struct{ Pool *pgxpool.Pool }

func (r *Verifications) MarkVerified(ctx context.Context, userID int64) error {
	_, err := r.Pool.Exec(ctx, `INSERT INTO verified_users (user_id) VALUES ($1) ON CONFLICT DO NOTHING`, userID)
	return err
}

func (r *Verifications) Verified(ctx context.Context, userID int64) (bool, error) {
	var ok bool
	err := r.Pool.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM verified_users WHERE user_id=$1)`, userID).Scan(&ok)
	return ok, err
}

func (r *Verifications) Forget(ctx context.Context, userID int64) error {
	_, err := r.Pool.Exec(ctx, `DELETE FROM verified_users WHERE user_id=$1`, userID)
	return err
}
