package application

import (
	"context"

	"github.com/iBlog/iblog-ms-go-content/internal/domain/label"
	"github.com/iBlog/iblog-ms-go-content/internal/domain/post"
	"github.com/iBlog/iblog-ms-go-content/internal/domain/series"
	"github.com/iBlog/iblog-ms-go-content/internal/domain/shared/errs"
)

// Labels

func (s *Service) ListLabels(ctx context.Context) ([]label.Label, error) { return s.Labels.List(ctx) }

func (s *Service) CreateLabel(ctx context.Context, c Caller, name, color string) (label.Label, error) {
	if ok, err := c.Authorize("label", "write", 0); err != nil {
		return label.Label{}, err
	} else if !ok {
		return label.Label{}, errs.Forbidden("label.forbidden", "only admins manage labels")
	}
	l, err := label.New(name, color)
	if err != nil {
		return l, err
	}
	return s.Labels.Create(ctx, l)
}

func (s *Service) DeleteLabel(ctx context.Context, c Caller, id int64) error {
	if ok, err := c.Authorize("label", "write", 0); err != nil {
		return err
	} else if !ok {
		return errs.Forbidden("label.forbidden", "only admins manage labels")
	}
	return s.Labels.Delete(ctx, id)
}

// SetPostLabels lets whoever may edit the post pick its labels.
func (s *Service) SetPostLabels(ctx context.Context, c Caller, postID int64, ids []int64) ([]int64, error) {
	ids, err := label.Normalize(ids)
	if err != nil {
		return nil, err
	}
	p, err := s.Posts.ByID(ctx, postID)
	if err != nil {
		return nil, err
	}
	a, err := s.actor(ctx, c, p, "update")
	if err != nil {
		return nil, err
	}
	if err := p.CanEdit(a); err != nil {
		return nil, err
	}
	if err := s.Labels.SetForPost(ctx, postID, ids); err != nil {
		return nil, err
	}
	s.Cache.Invalidate(ctx, p)
	return ids, nil
}

// LabelsOf returns each post's label ids (for responses).
func (s *Service) LabelsOf(ctx context.Context, ps ...*post.Post) (map[int64][]int64, error) {
	ids := make([]int64, len(ps))
	for i, p := range ps {
		ids[i] = p.ID()
	}
	return s.Labels.ForPosts(ctx, ids)
}

// Series

// seriesActor is c acting on x: series are edited under post.update.
func seriesActor(c Caller, x *series.Series) (series.Actor, error) {
	granted, err := c.Authorize("post", "update", x.AuthorID())
	return series.Actor{UserID: c.UserID, Admin: granted}, err
}

// seeAll reports whether c sees every part of authorID's series: the
// author, or whoever may read drafts.
func seeAll(c Caller, authorID int64) bool {
	granted, err := c.Authorize("post", "read_draft", authorID)
	return err == nil && (granted || c.UserID != 0 && c.UserID == authorID)
}

func (s *Service) CreateSeries(ctx context.Context, c Caller, title, description string) (*series.Series, error) {
	if _, err := c.Authorize("post", "create", 0); err != nil {
		return nil, err
	}
	if err := s.mayWrite(ctx, c.UserID, c.Verified); err != nil {
		return nil, err
	}
	id, err := s.Series.NextID(ctx)
	if err != nil {
		return nil, err
	}
	x, err := series.New(id, c.UserID, title, description, s.Clock.Now())
	if err != nil {
		return nil, err
	}
	return x, s.Series.Save(ctx, x)
}

func (s *Service) UpdateSeries(ctx context.Context, c Caller, id int64, title, description *string, version int64) (*series.Series, error) {
	x, err := s.Series.ByID(ctx, id)
	if err != nil {
		return nil, err
	}
	a, err := seriesActor(c, x)
	if err != nil {
		return nil, err
	}
	if err := x.Edit(a, title, description, version, s.Clock.Now()); err != nil {
		return nil, err
	}
	return x, s.Series.Save(ctx, x)
}

func (s *Service) DeleteSeries(ctx context.Context, c Caller, id int64) error {
	x, err := s.Series.ByID(ctx, id)
	if err != nil {
		return err
	}
	a, err := seriesActor(c, x)
	if err != nil {
		return err
	}
	if err := x.CanDelete(a); err != nil {
		return err
	}
	return s.Series.Delete(ctx, x)
}

// SetSeriesPosts replaces the parts with the series author's own posts.
func (s *Service) SetSeriesPosts(ctx context.Context, c Caller, id int64, postIDs []int64, version int64) (*series.Series, []series.Part, error) {
	x, err := s.Series.ByID(ctx, id)
	if err != nil {
		return nil, nil, err
	}
	owned, err := s.Series.Owned(ctx, x.AuthorID(), postIDs)
	if err != nil {
		return nil, nil, err
	}
	a, err := seriesActor(c, x)
	if err != nil {
		return nil, nil, err
	}
	if err := x.SetPosts(a, postIDs, func(id int64) bool { return owned[id] }, version, s.Clock.Now()); err != nil {
		return nil, nil, err
	}
	if err := s.Series.Save(ctx, x); err != nil {
		return nil, nil, err
	}
	parts, err := s.Series.Parts(ctx, x)
	return x, series.Visible(parts, true), err
}

// GetSeries shows published parts; the author (or an admin) sees all.
func (s *Service) GetSeries(ctx context.Context, c Caller, id int64, slug string) (*series.Series, []series.Part, error) {
	var x *series.Series
	var err error
	if slug != "" {
		x, err = s.Series.BySlug(ctx, slug)
	} else {
		x, err = s.Series.ByID(ctx, id)
	}
	if err != nil {
		return nil, nil, err
	}
	parts, err := s.Series.Parts(ctx, x)
	return x, series.Visible(parts, seeAll(c, x.AuthorID())), err
}

// SeriesSummary is a series with the part count the caller can see.
type SeriesSummary struct {
	Series *series.Series
	Parts  int
}

func (s *Service) ListSeries(ctx context.Context, c Caller, authorID int64) ([]SeriesSummary, error) {
	xs, err := s.Series.ByAuthor(ctx, authorID)
	if err != nil {
		return nil, err
	}
	all := seeAll(c, authorID)
	out := make([]SeriesSummary, 0, len(xs))
	for _, x := range xs {
		parts, err := s.Series.Parts(ctx, x)
		if err != nil {
			return nil, err
		}
		n := len(series.Visible(parts, all))
		if n == 0 && !all {
			continue // nothing a reader could open
		}
		out = append(out, SeriesSummary{Series: x, Parts: n})
	}
	return out, nil
}

// PostSeriesNav is a readable post's place among the published parts.
type PostSeriesNav struct {
	Series     *series.Series
	Position   int
	Prev, Next *series.Part
	Parts      []series.Part
}

func (s *Service) PostSeries(ctx context.Context, c Caller, postID int64) (PostSeriesNav, error) {
	if _, err := s.Get(ctx, c.UserID, postID); err != nil {
		return PostSeriesNav{}, err
	}
	x, err := s.Series.OfPost(ctx, postID)
	if err != nil {
		return PostSeriesNav{}, err
	}
	notFound := errs.NotFound("series.not_found", "this post is not in a series")
	if x == nil {
		return PostSeriesNav{}, notFound
	}
	parts, err := s.Series.Parts(ctx, x)
	if err != nil {
		return PostSeriesNav{}, err
	}
	vis := series.Visible(parts, false)
	pos, prev, next, ok := series.Navigate(vis, postID)
	if !ok {
		return PostSeriesNav{}, notFound
	}
	return PostSeriesNav{Series: x, Position: pos, Prev: prev, Next: next, Parts: vis}, nil
}
