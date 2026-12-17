// Package series is the Series aggregate: an author's posts read in order.
// A post belongs to at most one series.
package series

import (
	"context"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/iBlog/iblog-ms-go-content/internal/domain/post"
	"github.com/iBlog/iblog-ms-go-content/internal/domain/shared/errs"
)

const (
	MaxTitle       = 200
	MaxDescription = 1000
	MaxParts       = 100
)

type Series struct {
	id, authorID       int64
	slug               string
	title, description string
	postIDs            []int64
	createdAt          time.Time
	updatedAt          time.Time
	version            int64
	// changed is set when an edit must be saved.
	changed bool
}

func checkText(title, description string) (string, string, error) {
	title, description = strings.TrimSpace(title), strings.TrimSpace(description)
	if n := utf8.RuneCountInString(title); n < 1 || n > MaxTitle {
		return "", "", errs.Invalid("series.title_length", "title must be 1-%d characters", MaxTitle)
	}
	if utf8.RuneCountInString(description) > MaxDescription {
		return "", "", errs.Invalid("series.description_too_long", "description is too long")
	}
	return title, description, nil
}

func New(id, authorID int64, title, description string, now time.Time) (*Series, error) {
	t, d, err := checkText(title, description)
	if err != nil {
		return nil, err
	}
	return &Series{id: id, authorID: authorID, slug: post.MakeSlug(t, id), title: t, description: d,
		createdAt: now, updatedAt: now, changed: true}, nil
}

// Actor is who changes the series: its author, or an admin.
type Actor struct {
	UserID int64
	Admin  bool
}

func (s *Series) authorize(a Actor) error {
	if a.UserID != s.authorID && !a.Admin {
		return errs.Forbidden("series.forbidden", "only the author can change this series")
	}
	return nil
}

// checkVersion rejects an edit made against an older copy.
func (s *Series) checkVersion(v int64) error {
	if v != 0 && v != s.version {
		return errs.Conflict("series.stale", "the series changed meanwhile, reload it")
	}
	return nil
}

func (s *Series) Edit(a Actor, title, description *string, version int64, now time.Time) error {
	if err := s.authorize(a); err != nil {
		return err
	}
	if err := s.checkVersion(version); err != nil {
		return err
	}
	t, d := s.title, s.description
	if title != nil {
		t = *title
	}
	if description != nil {
		d = *description
	}
	t, d, err := checkText(t, d)
	if err != nil {
		return err
	}
	if t == s.title && d == s.description {
		return nil
	}
	s.title, s.description, s.updatedAt, s.changed = t, d, now, true
	return nil
}

// SetPosts replaces the parts. owned reports which ids are the author's
// posts (checked by the caller against content's own table).
func (s *Series) SetPosts(a Actor, ids []int64, owned func(int64) bool, version int64, now time.Time) error {
	if err := s.authorize(a); err != nil {
		return err
	}
	if err := s.checkVersion(version); err != nil {
		return err
	}
	if len(ids) > MaxParts {
		return errs.Invalid("series.too_many_parts", "a series can have at most %d posts", MaxParts)
	}
	seen := map[int64]bool{}
	for _, id := range ids {
		if seen[id] {
			return errs.Invalid("series.duplicate_post", "a post appears twice")
		}
		seen[id] = true
		if !owned(id) {
			return errs.Invalid("series.foreign_post", "a series holds only its author's posts")
		}
	}
	if slices.Equal(ids, s.postIDs) {
		return nil
	}
	s.postIDs, s.updatedAt, s.changed = slices.Clone(ids), now, true
	return nil
}

// CanDelete is the delete check (the posts stay).
func (s *Series) CanDelete(a Actor) error { return s.authorize(a) }

func (s *Series) ID() int64            { return s.id }
func (s *Series) AuthorID() int64      { return s.authorID }
func (s *Series) Slug() string         { return s.slug }
func (s *Series) Title() string        { return s.title }
func (s *Series) Description() string  { return s.description }
func (s *Series) PostIDs() []int64     { return s.postIDs }
func (s *Series) CreatedAt() time.Time { return s.createdAt }
func (s *Series) UpdatedAt() time.Time { return s.updatedAt }
func (s *Series) Version() int64       { return s.version }
func (s *Series) Changed() bool        { return s.changed }

// Saved records the stored version after a successful save.
func (s *Series) Saved(version int64) { s.version, s.changed = version, false }

type Snapshot struct {
	ID, AuthorID             int64
	Slug, Title, Description string
	PostIDs                  []int64
	CreatedAt, UpdatedAt     time.Time
	Version                  int64
}

func Rehydrate(x Snapshot) *Series {
	return &Series{id: x.ID, authorID: x.AuthorID, slug: x.Slug, title: x.Title, description: x.Description,
		postIDs: x.PostIDs, createdAt: x.CreatedAt, updatedAt: x.UpdatedAt, version: x.Version}
}

// Part is one post as a reader sees it in the series.
type Part struct {
	Position    int
	PostID      int64
	Title, Slug string
	Status      post.Status
	PublishedAt *time.Time
}

// Visible keeps the parts a viewer may see (live posts, or all for the
// author) and numbers them 1..n.
func Visible(parts []Part, all bool) []Part {
	out := make([]Part, 0, len(parts))
	for _, p := range parts {
		if all || p.Status == post.StatusPublished {
			p.Position = len(out) + 1
			out = append(out, p)
		}
	}
	return out
}

// Navigate finds postID among parts and its neighbours.
func Navigate(parts []Part, postID int64) (pos int, prev, next *Part, ok bool) {
	i := slices.IndexFunc(parts, func(p Part) bool { return p.PostID == postID })
	if i < 0 {
		return 0, nil, nil, false
	}
	if i > 0 {
		prev = &parts[i-1]
	}
	if i < len(parts)-1 {
		next = &parts[i+1]
	}
	return parts[i].Position, prev, next, true
}

type Repository interface {
	NextID(ctx context.Context) (int64, error)
	ByID(ctx context.Context, id int64) (*Series, error)
	BySlug(ctx context.Context, slug string) (*Series, error)
	ByAuthor(ctx context.Context, authorID int64) ([]*Series, error)
	// OfPost returns the series holding postID, or nil.
	OfPost(ctx context.Context, postID int64) (*Series, error)
	// Save inserts or updates (optimistic on version). A post already in
	// another series is a conflict.
	Save(ctx context.Context, s *Series) error
	Delete(ctx context.Context, s *Series) error
	// Parts returns the series' posts in order (all statuses).
	Parts(ctx context.Context, s *Series) ([]Part, error)
	// Owned returns which of ids are posts written by authorID.
	Owned(ctx context.Context, authorID int64, ids []int64) (map[int64]bool, error)
	DeleteByAuthor(ctx context.Context, authorID int64) error
}
