package application

import (
	"cmp"
	"context"

	"github.com/iBlog/iblog-ms-go-content/internal/domain/post"
	"github.com/iBlog/iblog-ms-go-content/internal/domain/shared/errs"
)

// ListAll is the admin listing: any status across every author.
func (s *Service) ListAll(ctx context.Context, c Caller, q post.Query) ([]*post.Post, string, error) {
	if ok, err := c.Authorize("post", "read_draft", 0); err != nil {
		return nil, "", err
	} else if !ok {
		return nil, "", errs.Forbidden("post.admin_only", "only staff list other people's unpublished posts")
	}
	q.Drafts = false
	q.Limit = min(max(cmp.Or(q.Limit, 20), 1), 50)
	return s.Posts.List(ctx, q)
}

func (s *Service) Tags(ctx context.Context, limit int) ([]post.TagCount, error) {
	return s.Posts.Tags(ctx, min(max(cmp.Or(limit, 20), 1), 100))
}

// Related returns published posts like id (which the viewer must be able to read).
func (s *Service) Related(ctx context.Context, viewerID, id int64, limit int) ([]*post.Post, error) {
	p, err := s.Get(ctx, viewerID, id)
	if err != nil {
		return nil, err
	}
	return s.Posts.Related(ctx, p, min(max(cmp.Or(limit, 20), 1), 20))
}

// RestoreRevision brings back an old version's text as a new edit, so the
// current text is kept as a revision too.
func (s *Service) RestoreRevision(ctx context.Context, c Caller, postID, version int64) (*post.Post, error) {
	revs, err := s.Revisions(ctx, c, postID)
	if err != nil {
		return nil, err
	}
	for _, rv := range revs {
		if rv.Version == version {
			title, subtitle, body := rv.Title, rv.Subtitle, rv.Body
			return s.Update(ctx, c, postID, UpdateInput{Patch: post.Patch{Title: &title, Subtitle: &subtitle, Body: &body}})
		}
	}
	return nil, errs.NotFound("post.revision_not_found", "revision not found")
}

func (s *Service) DeleteCategory(ctx context.Context, c Caller, id int64) error {
	if ok, err := c.Authorize("category", "write", id); err != nil {
		return err
	} else if !ok {
		return errs.Forbidden("category.forbidden", "only admins manage categories")
	}
	return s.Categories.Delete(ctx, id)
}
