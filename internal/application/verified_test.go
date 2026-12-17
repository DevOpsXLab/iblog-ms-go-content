package application

import (
	"context"
	"testing"

	"github.com/iBlog/iblog-ms-go-content/internal/domain/shared/errs"
)

type verifications map[int64]bool

func (v verifications) MarkVerified(_ context.Context, id int64) error     { v[id] = true; return nil }
func (v verifications) Verified(_ context.Context, id int64) (bool, error) { return v[id], nil }
func (v verifications) Forget(_ context.Context, id int64) error           { delete(v, id); return nil }

func TestMayWrite(t *testing.T) {
	ctx := context.Background()
	v := verifications{}
	s := &Service{RequireVerifiedEmail: true, Verifications: v}
	if err := s.mayWrite(ctx, 1, false); !errs.Is(err, "auth.email_not_verified") {
		t.Fatalf("unverified: %v", err)
	}
	if err := s.mayWrite(ctx, 1, true); err != nil {
		t.Fatal(err)
	}
	// The token still says no, but identity's event arrived.
	_ = s.EmailVerified(ctx, 1)
	if err := s.mayWrite(ctx, 1, false); err != nil {
		t.Fatalf("projection ignored: %v", err)
	}
	if err := (&Service{}).mayWrite(ctx, 2, false); err != nil {
		t.Fatalf("gate off: %v", err)
	}
}
