package application

import (
	"context"
	"errors"
	"strings"
	"unicode/utf8"

	"github.com/iBlog/iblog-ms-go-content/internal/domain/post"
	"github.com/iBlog/iblog-ms-go-content/internal/domain/shared/errs"
)

// Imported is a story read from a web page.
type Imported struct {
	Title, Subtitle, Body  string
	CoverURL, CanonicalURL string
}

// Importer fetches a public web page and extracts its story. It must refuse
// private, loopback and link-local addresses (SSRF).
type Importer interface {
	Fetch(ctx context.Context, url string) (Imported, error)
}

// Import creates a draft from a web page.
func (s *Service) Import(ctx context.Context, c Caller, url string) (*post.Post, error) {
	if s.Importer == nil {
		return nil, errs.Invalid("post.import_unavailable", "import is not available")
	}
	if _, err := c.Authorize("post", "create", 0); err != nil {
		return nil, err
	}
	if err := s.mayWrite(ctx, c.UserID, c.Verified); err != nil {
		return nil, err
	}
	url = strings.TrimSpace(url)
	if !strings.HasPrefix(url, "https://") && !strings.HasPrefix(url, "http://") || len(url) > 2000 {
		return nil, errs.Invalid("post.import_url", "url must be an http(s) address")
	}
	in, err := s.Importer.Fetch(ctx, url)
	if err != nil {
		var e *errs.Error
		if errors.As(err, &e) {
			return nil, err
		}
		return nil, errs.Invalid("post.import_failed", "could not import that page")
	}
	t := post.Text{Title: clip(in.Title, 150), Subtitle: clip(in.Subtitle, 300), Body: in.Body, CoverURL: in.CoverURL, CanonicalURL: in.CanonicalURL}
	if t.Title == "" {
		t.Title = "Imported story"
	}
	return s.Create(ctx, c, t, 0)
}

// clip cuts s to at most n runes.
func clip(s string, n int) string {
	s = strings.TrimSpace(s)
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	return strings.TrimSpace(string([]rune(s)[:n]))
}
