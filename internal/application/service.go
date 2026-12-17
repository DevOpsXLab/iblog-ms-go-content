// Package application holds the content context's use cases.
package application

import (
	"cmp"
	"context"
	"slices"
	"time"

	"github.com/iBlog/iblog-ms-go-content/internal/domain/category"
	"github.com/iBlog/iblog-ms-go-content/internal/domain/label"
	"github.com/iBlog/iblog-ms-go-content/internal/domain/policy"
	"github.com/iBlog/iblog-ms-go-content/internal/domain/post"
	"github.com/iBlog/iblog-ms-go-content/internal/domain/series"
	"github.com/iBlog/iblog-ms-go-content/internal/domain/shared/ddd"
	"github.com/iBlog/iblog-ms-go-content/internal/domain/shared/errs"
)

// PublicationGate asks the publication service about membership (gRPC).
type PublicationGate interface {
	// Role returns the user's role ("owner", "editor", "writer") or "" if none.
	Role(ctx context.Context, publicationID, userID int64) (string, error)
}

// Cache drops cached post views after a change.
type Cache interface {
	Invalidate(ctx context.Context, p *post.Post)
}

// PurgeWriter deletes a purged author's posts and acks the saga atomically.
type PurgeWriter interface {
	SavePurge(ctx context.Context, userID int64, posts []*post.Post) error
}

type Service struct {
	// Importer reads web pages for Import; nil turns import off.
	Importer Importer
	// RequireVerifiedEmail: see mayWrite.
	RequireVerifiedEmail bool
	Verifications        Verifications
	Posts                post.Repository
	Categories           category.Repository
	Labels               label.Repository
	Series               series.Repository
	Publications         PublicationGate
	Purges               PurgeWriter
	Cache                Cache
	Clock                ddd.Clock
}

// Caller is the authenticated user.
type Caller struct {
	UserID int64
	// Perms are the permission codes the caller's token grants ("*": all).
	Perms []string
	// Verified: the caller confirmed their email.
	Verified bool
	// Roles, Env and Policies feed the access policies (Authorize).
	Roles    []string
	Env      map[string]any
	Policies []policy.Policy
}

// Can reports whether the caller holds permission code.
func (c Caller) Can(code string) bool {
	return slices.Contains(c.Perms, "*") || slices.Contains(c.Perms, code)
}

// actor works out what c may do to p (post.<action>): authors always,
// publication editors and owners for posts in their publication, whoever a
// policy or permission allows; nobody a policy denies.
func (s *Service) actor(ctx context.Context, c Caller, p *post.Post, action string) (post.Actor, error) {
	granted, err := c.Authorize("post", action, p.AuthorID())
	if err != nil {
		return post.Actor{}, err
	}
	a := post.Actor{UserID: c.UserID, MayEdit: granted}
	if !a.MayEdit && c.UserID != p.AuthorID() && p.PublicationID() != 0 {
		role, err := s.Publications.Role(ctx, p.PublicationID(), c.UserID)
		if err != nil {
			return a, err
		}
		a.MayEdit = role == "owner" || role == "editor"
	}
	return a, nil
}

func (s *Service) checkPublication(ctx context.Context, publicationID, userID int64) error {
	if publicationID == 0 {
		return nil
	}
	role, err := s.Publications.Role(ctx, publicationID, userID)
	if err != nil {
		return errs.Unavailable("publication.unavailable", "cannot check the publication right now, try again")
	}
	if role == "" {
		return errs.Forbidden("post.publication_forbidden", "you are not a member of this publication")
	}
	return nil
}

func (s *Service) checkCategory(ctx context.Context, id int64) error {
	if id == 0 {
		return nil
	}
	ok, err := s.Categories.Exists(ctx, id)
	if err != nil {
		return err
	}
	if !ok {
		return errs.Invalid("post.category_unknown", "category does not exist")
	}
	return nil
}

func (s *Service) Create(ctx context.Context, c Caller, t post.Text, publicationID int64) (*post.Post, error) {
	if _, err := c.Authorize("post", "create", 0); err != nil {
		return nil, err
	}
	if err := s.mayWrite(ctx, c.UserID, c.Verified); err != nil {
		return nil, err
	}
	if err := s.checkCategory(ctx, t.CategoryID); err != nil {
		return nil, err
	}
	// Fail closed: if publication cannot answer, nothing is written.
	if err := s.checkPublication(ctx, publicationID, c.UserID); err != nil {
		return nil, err
	}
	id, err := s.Posts.NextID(ctx)
	if err != nil {
		return nil, err
	}
	p, err := post.New(id, c.UserID, t, s.Clock.Now())
	if err != nil {
		return nil, err
	}
	if err := p.MoveToPublication(post.Actor{UserID: c.UserID}, publicationID); err != nil {
		return nil, err
	}
	return p, s.Posts.Save(ctx, p)
}

// change loads p, resolves the actor, applies fn, saves and invalidates.
func (s *Service) change(ctx context.Context, c Caller, id int64, action string, fn func(*post.Post, post.Actor, time.Time) error) (*post.Post, error) {
	p, err := s.Posts.ByID(ctx, id)
	if err != nil {
		return nil, err
	}
	a, err := s.actor(ctx, c, p, action)
	if err != nil {
		return nil, err
	}
	if err := fn(p, a, s.Clock.Now()); err != nil {
		return nil, err
	}
	if err := s.Posts.Save(ctx, p); err != nil {
		return nil, err
	}
	s.Cache.Invalidate(ctx, p)
	return p, nil
}

type UpdateInput struct {
	Patch         post.Patch
	Version       int64
	PublicationID *int64
}

func (s *Service) Update(ctx context.Context, c Caller, id int64, in UpdateInput) (*post.Post, error) {
	if in.Patch.CategoryID != nil {
		if err := s.checkCategory(ctx, *in.Patch.CategoryID); err != nil {
			return nil, err
		}
	}
	return s.change(ctx, c, id, "update", func(p *post.Post, a post.Actor, now time.Time) error {
		if in.Version != 0 && in.Version != p.Version() {
			return errs.Conflict("post.stale", "post changed since you opened it; reload to see the latest version")
		}
		if err := p.Edit(a, in.Patch, now); err != nil {
			return err
		}
		if in.PublicationID != nil && *in.PublicationID != p.PublicationID() {
			if err := s.checkPublication(ctx, *in.PublicationID, p.AuthorID()); err != nil {
				return err
			}
			return p.MoveToPublication(a, *in.PublicationID)
		}
		return nil
	})
}

func (s *Service) Publish(ctx context.Context, c Caller, id int64, unlisted bool) (*post.Post, error) {
	return s.change(ctx, c, id, "update", func(p *post.Post, a post.Actor, now time.Time) error { return p.Publish(a, unlisted, now) })
}

func (s *Service) Schedule(ctx context.Context, c Caller, id int64, at time.Time) (*post.Post, error) {
	return s.change(ctx, c, id, "update", func(p *post.Post, a post.Actor, now time.Time) error { return p.Schedule(a, at, now) })
}

func (s *Service) Unpublish(ctx context.Context, c Caller, id int64) (*post.Post, error) {
	return s.change(ctx, c, id, "update", func(p *post.Post, a post.Actor, now time.Time) error { return p.Unpublish(a, now) })
}

func (s *Service) Delete(ctx context.Context, c Caller, id int64) error {
	_, err := s.change(ctx, c, id, "delete", func(p *post.Post, a post.Actor, _ time.Time) error { return p.Delete(a) })
	return err
}

// Get returns a post the viewer may read (0 = anonymous).
func (s *Service) Get(ctx context.Context, viewerID, id int64) (*post.Post, error) {
	p, err := s.Posts.ByID(ctx, id)
	if err != nil {
		return nil, err
	}
	if !p.VisibleTo(viewerID) {
		return nil, post.ErrNotFound
	}
	return p, nil
}

func (s *Service) GetBySlug(ctx context.Context, viewerID int64, slug string) (*post.Post, error) {
	p, err := s.Posts.BySlug(ctx, slug)
	if err != nil {
		return nil, err
	}
	if !p.VisibleTo(viewerID) {
		return nil, post.ErrNotFound
	}
	return p, nil
}

func (s *Service) List(ctx context.Context, viewerID int64, q post.Query) ([]*post.Post, string, error) {
	if q.Drafts {
		if viewerID == 0 {
			return nil, "", errs.Unauthenticated("auth.required", "sign in required")
		}
		q.AuthorID = viewerID // drafts are only ever your own
	}
	q.Status = "" // readers only ever see published posts here
	if len(q.IDs) > 100 {
		return nil, "", errs.Invalid("post.too_many_ids", "at most 100 ids per call")
	}
	q.Limit = min(max(cmp.Or(q.Limit, 20), 1), 50)
	return s.Posts.List(ctx, q)
}

func (s *Service) Revisions(ctx context.Context, c Caller, postID int64) ([]post.Revision, error) {
	p, err := s.Posts.ByID(ctx, postID)
	if err != nil {
		return nil, err
	}
	a, err := s.actor(ctx, c, p, "update")
	if err != nil {
		return nil, err
	}
	if a.UserID != p.AuthorID() && !a.MayEdit {
		return nil, errs.Forbidden("post.forbidden", "only the author can see the history")
	}
	return s.Posts.Revisions(ctx, postID)
}

func (s *Service) Refs(ctx context.Context, ids []int64) ([]*post.Post, error) {
	if len(ids) > 500 {
		return nil, errs.Invalid("post.too_many_ids", "at most 500 ids per call")
	}
	return s.Posts.ByIDs(ctx, ids)
}

func (s *Service) ListCategories(ctx context.Context) ([]category.Category, error) {
	return s.Categories.List(ctx)
}

func (s *Service) CreateCategory(ctx context.Context, c Caller, name string) (category.Category, error) {
	if ok, err := c.Authorize("category", "write", 0); err != nil {
		return category.Category{}, err
	} else if !ok {
		return category.Category{}, errs.Forbidden("category.forbidden", "only admins manage categories")
	}
	cat, err := category.New(name)
	if err != nil {
		return cat, err
	}
	return s.Categories.Create(ctx, cat)
}

// PublishScheduled handles content.publish.cmd.v1.
func (s *Service) PublishScheduled(ctx context.Context, id int64) error {
	p, err := s.Posts.ByID(ctx, id)
	if errs.Is(err, "post.not_found") {
		return nil
	}
	if err != nil {
		return err
	}
	if !p.PublishDue(s.Clock.Now()) {
		return nil
	}
	if err := s.Posts.Save(ctx, p); err != nil {
		return err
	}
	s.Cache.Invalidate(ctx, p)
	return nil
}

// PublicationDeleted detaches the publication's posts; they stay the authors'.
func (s *Service) PublicationDeleted(ctx context.Context, publicationID int64) error {
	ps, err := s.Posts.ByPublication(ctx, publicationID)
	if err != nil {
		return err
	}
	for _, p := range ps {
		p.LeavePublication(publicationID)
	}
	if err := s.Posts.Save(ctx, ps...); err != nil {
		return err
	}
	for _, p := range ps {
		s.Cache.Invalidate(ctx, p)
	}
	return nil
}

// PurgeUser deletes every post by the user, then acks the saga.
func (s *Service) PurgeUser(ctx context.Context, userID int64) error {
	if s.Verifications != nil {
		if err := s.Verifications.Forget(ctx, userID); err != nil {
			return err
		}
	}
	ps, err := s.Posts.ByAuthor(ctx, userID)
	if err != nil {
		return err
	}
	for _, p := range ps {
		p.Purge()
	}
	if err := s.Purges.SavePurge(ctx, userID, ps); err != nil {
		return err
	}
	for _, p := range ps {
		s.Cache.Invalidate(ctx, p)
	}
	return nil
}

// RemoveReported deletes a post a moderator took down while resolving a
// report. A post that is already gone is fine (redelivery).
func (s *Service) RemoveReported(ctx context.Context, moderatorID, postID int64) error {
	// moderation already checked report.moderate before emitting the event.
	err := s.Delete(ctx, Caller{UserID: moderatorID, Perms: []string{"post.update", "post.delete"}}, postID)
	if errs.Is(err, "post.not_found") {
		return nil
	}
	return err
}
