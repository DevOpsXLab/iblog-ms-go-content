package application

import (
	"context"

	"github.com/iBlog/iblog-ms-go-content/internal/domain/shared/errs"
)

var errEmailNotVerified = errs.Forbidden("auth.email_not_verified", "confirm your email address first")

// Verifications is the local projection of identity's EmailVerified events.
// It covers the minutes between confirming an email and the next token,
// whose ev claim would still say no.
type Verifications interface {
	MarkVerified(ctx context.Context, userID int64) error
	Verified(ctx context.Context, userID int64) (bool, error)
	Forget(ctx context.Context, userID int64) error
}

// mayWrite enforces RequireVerifiedEmail for a write by userID, whose token
// says verified (or not yet).
func (s *Service) mayWrite(ctx context.Context, userID int64, verified bool) error {
	if !s.RequireVerifiedEmail || verified {
		return nil
	}
	if s.Verifications != nil {
		ok, err := s.Verifications.Verified(ctx, userID)
		if err != nil {
			return err
		}
		if ok {
			return nil
		}
	}
	return errEmailNotVerified
}

// EmailVerified records identity's event.
func (s *Service) EmailVerified(ctx context.Context, userID int64) error {
	if s.Verifications == nil {
		return nil
	}
	return s.Verifications.MarkVerified(ctx, userID)
}
