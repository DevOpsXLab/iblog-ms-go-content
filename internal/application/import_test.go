package application

import (
	"context"
	"errors"
	"testing"

	"github.com/iBlog/iblog-ms-go-content/internal/domain/shared/errs"
)

type fetcher struct {
	in  Imported
	err error
}

func (f fetcher) Fetch(context.Context, string) (Imported, error) { return f.in, f.err }

func TestImportGuards(t *testing.T) {
	ctx := context.Background()
	if _, err := (&Service{}).Import(ctx, Caller{UserID: 1}, "https://x.dev"); !errs.Is(err, "post.import_unavailable") {
		t.Fatalf("off: %v", err)
	}
	s := &Service{Importer: fetcher{}, RequireVerifiedEmail: true}
	if _, err := s.Import(ctx, Caller{UserID: 1}, "https://x.dev"); !errs.Is(err, "auth.email_not_verified") {
		t.Fatalf("unverified: %v", err)
	}
	s.RequireVerifiedEmail = false
	if _, err := s.Import(ctx, Caller{UserID: 1}, "file:///etc/passwd"); !errs.Is(err, "post.import_url") {
		t.Fatalf("scheme: %v", err)
	}
	s.Importer = fetcher{err: errors.New("dial tcp: connection refused")}
	if _, err := s.Import(ctx, Caller{UserID: 1}, "https://x.dev"); !errs.Is(err, "post.import_failed") {
		t.Fatalf("network error leaked: %v", err)
	}
	if got := clip("  "+string(make([]rune, 0))+"héllo wörld  ", 5); got != "héllo" {
		t.Fatalf("clip = %q", got)
	}
}
