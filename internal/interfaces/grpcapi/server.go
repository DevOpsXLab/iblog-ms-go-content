// Package grpcapi exposes the content context as ContentService.
package grpcapi

import (
	"context"
	"errors"
	"log/slog"
	"strconv"
	"strings"
	"time"

	"google.golang.org/protobuf/types/known/timestamppb"

	contentv1 "github.com/iBlog/iblog-ms-go-content/gen/iblog/content/v1"
	"github.com/iBlog/iblog-ms-go-content/internal/application"
	"github.com/iBlog/iblog-ms-go-content/internal/domain/post"
	"github.com/iBlog/iblog-ms-go-content/internal/domain/shared/errs"
	"github.com/iBlog/iblog-ms-go-content/internal/infrastructure/cachex"
	"github.com/iBlog/iblog-ms-go-content/internal/infrastructure/jwtx"
	"github.com/iBlog/iblog-ms-go-content/internal/infrastructure/postgres"
	"github.com/iBlog/iblog-ms-go-content/internal/interfaces/grpcx"
)

const ttl = 5 * time.Minute

func idKey(id int64) string { return "post:" + strconv.FormatInt(id, 10) }

// Cache implements application.Cache. Only live posts are cached; drafts are
// read by their author alone and always come from the database.
type Cache struct {
	C   *cachex.Cache
	Log *slog.Logger
}

func (c Cache) Invalidate(ctx context.Context, p *post.Post) {
	if err := c.C.Del(ctx, idKey(p.ID()), "slug:"+p.Slug()); err != nil {
		c.Log.WarnContext(ctx, "cache invalidate", "post_id", p.ID(), "err", err)
	}
}

type Server struct {
	contentv1.UnimplementedContentServiceServer
	App   *application.Service
	Cache *cachex.Cache
}

func caller(ctx context.Context) (application.Caller, error) {
	c, err := grpcx.RequireUser(ctx)
	if err != nil {
		return application.Caller{}, err
	}
	return callerOf(ctx, c), nil
}

// callerOf is the application's view of the verified caller c.
func callerOf(ctx context.Context, c *jwtx.Claims) application.Caller {
	a := grpcx.AccessOf(ctx)
	return application.Caller{UserID: c.UserID, Perms: c.Perms, Verified: c.EmailVerified,
		Roles: c.Roles, Env: a.Env, Policies: a.Policies}
}

func viewer(ctx context.Context) int64 {
	if c := grpcx.Claims(ctx); c != nil {
		return c.UserID
	}
	return 0
}

func (s *Server) CreatePost(ctx context.Context, r *contentv1.CreatePostRequest) (*contentv1.CreatePostResponse, error) {
	c, err := caller(ctx)
	if err != nil {
		return nil, err
	}
	p, err := s.App.Create(ctx, c, post.Text{
		Title: r.GetTitle(), Subtitle: r.GetSubtitle(), Body: r.GetBody(), CoverURL: r.GetCoverUrl(),
		CanonicalURL: r.GetCanonicalUrl(), CategoryID: r.GetCategoryId(), Tags: r.GetTags(),
	}, r.GetPublicationId())
	if err != nil {
		return nil, err
	}
	return &contentv1.CreatePostResponse{Post: ToProto(p)}, nil
}

func (s *Server) UpdatePost(ctx context.Context, r *contentv1.UpdatePostRequest) (*contentv1.UpdatePostResponse, error) {
	c, err := caller(ctx)
	if err != nil {
		return nil, err
	}
	patch := post.Patch{
		Title: r.Title, Subtitle: r.Subtitle, Body: r.Body, CoverURL: r.CoverUrl,
		CanonicalURL: r.CanonicalUrl, CategoryID: r.CategoryId,
	}
	if r.GetReplaceTags() {
		tags := r.GetTags()
		patch.Tags = &tags
	}
	p, err := s.App.Update(ctx, c, r.GetId(), application.UpdateInput{Patch: patch, Version: r.GetVersion(), PublicationID: r.PublicationId})
	if err != nil {
		return nil, err
	}
	return &contentv1.UpdatePostResponse{Post: ToProto(p)}, nil
}

func (s *Server) PublishPost(ctx context.Context, r *contentv1.PublishPostRequest) (*contentv1.PublishPostResponse, error) {
	c, err := caller(ctx)
	if err != nil {
		return nil, err
	}
	p, err := s.App.Publish(ctx, c, r.GetId(), r.GetUnlisted())
	if err != nil {
		return nil, err
	}
	return &contentv1.PublishPostResponse{Post: ToProto(p)}, nil
}

func (s *Server) SchedulePost(ctx context.Context, r *contentv1.SchedulePostRequest) (*contentv1.SchedulePostResponse, error) {
	c, err := caller(ctx)
	if err != nil {
		return nil, err
	}
	if r.GetPublishAt() == nil {
		return nil, errs.Invalid("post.publish_at_required", "publish_at is required")
	}
	p, err := s.App.Schedule(ctx, c, r.GetId(), r.GetPublishAt().AsTime())
	if err != nil {
		return nil, err
	}
	return &contentv1.SchedulePostResponse{Post: ToProto(p)}, nil
}

func (s *Server) UnpublishPost(ctx context.Context, r *contentv1.UnpublishPostRequest) (*contentv1.UnpublishPostResponse, error) {
	c, err := caller(ctx)
	if err != nil {
		return nil, err
	}
	p, err := s.App.Unpublish(ctx, c, r.GetId())
	if err != nil {
		return nil, err
	}
	return &contentv1.UnpublishPostResponse{Post: ToProto(p)}, nil
}

func (s *Server) DeletePost(ctx context.Context, r *contentv1.DeletePostRequest) (*contentv1.DeletePostResponse, error) {
	c, err := caller(ctx)
	if err != nil {
		return nil, err
	}
	return &contentv1.DeletePostResponse{}, s.App.Delete(ctx, c, r.GetId())
}

func (s *Server) GetPost(ctx context.Context, r *contentv1.GetPostRequest) (*contentv1.GetPostResponse, error) {
	key, load := idKey(r.GetId()), func(ctx context.Context, v int64) (*post.Post, error) { return s.App.Get(ctx, v, r.GetId()) }
	if slug := r.GetSlug(); slug != "" {
		key, load = "slug:"+slug, func(ctx context.Context, v int64) (*post.Post, error) { return s.App.GetBySlug(ctx, v, slug) }
	}
	// Live posts are cached for everyone, so the shared load reads as an
	// anonymous visitor. Anything else (a draft its author is reading) is
	// loaded past the cache, as the real viewer.
	out, err := cachex.Get(ctx, s.Cache, key, ttl, &contentv1.Post{},
		func(ctx context.Context) (*contentv1.Post, error) {
			p, err := load(ctx, 0)
			if err != nil {
				return nil, err
			}
			if !p.Status().Live() {
				return nil, errNotCacheable
			}
			return s.withLabels(ctx, p)
		})
	if err == nil {
		return &contentv1.GetPostResponse{Post: out}, nil
	}
	if !errors.Is(err, errNotCacheable) && !errs.Is(err, "post.not_found") {
		return nil, err
	}
	p, err := load(ctx, viewer(ctx))
	if err != nil {
		return nil, err
	}
	pb, err := s.withLabels(ctx, p)
	if err != nil {
		return nil, err
	}
	return &contentv1.GetPostResponse{Post: pb}, nil
}

var errNotCacheable = errors.New("not cacheable")

func (s *Server) ListPosts(ctx context.Context, r *contentv1.ListPostsRequest) (*contentv1.ListPostsResponse, error) {
	q := post.Query{
		AuthorID: r.GetAuthorId(), PublicationID: r.GetPublicationId(), CategoryID: r.GetCategoryId(),
		Tag: r.GetTag(), Drafts: r.GetDrafts(), Limit: int(r.GetLimit()), Cursor: r.GetCursor(), LabelID: r.GetLabelId(),
		Search: strings.TrimSpace(r.GetQuery()), IDs: r.GetIds(),
	}
	var ps []*post.Post
	var next string
	var err error
	if st := postgres.StatusFromProto(r.GetStatus()); st != "" && st != post.StatusPublished {
		q.Status = st
		ps, next, err = s.App.ListAll(ctx, optionalCaller(ctx), q)
	} else {
		ps, next, err = s.App.List(ctx, viewer(ctx), q)
	}
	if err != nil {
		return nil, err
	}
	labels, err := s.App.LabelsOf(ctx, ps...)
	if err != nil {
		return nil, err
	}
	out := make([]*contentv1.Post, len(ps))
	for i, p := range ps {
		out[i] = ToProto(p)
		out[i].Body = "" // listings carry the excerpt, not the full text
		out[i].LabelIds = labels[p.ID()]
	}
	return &contentv1.ListPostsResponse{Posts: out, NextCursor: next}, nil
}

func (s *Server) ListRevisions(ctx context.Context, r *contentv1.ListRevisionsRequest) (*contentv1.ListRevisionsResponse, error) {
	c, err := caller(ctx)
	if err != nil {
		return nil, err
	}
	rs, err := s.App.Revisions(ctx, c, r.GetPostId())
	if err != nil {
		return nil, err
	}
	out := make([]*contentv1.Revision, len(rs))
	for i, rv := range rs {
		out[i] = &contentv1.Revision{Version: rv.Version, Title: rv.Title, Subtitle: rv.Subtitle, Body: rv.Body,
			EditorId: rv.EditorID, CreatedAt: timestamppb.New(rv.CreatedAt)}
	}
	return &contentv1.ListRevisionsResponse{Revisions: out}, nil
}

func (s *Server) ListCategories(ctx context.Context, _ *contentv1.ListCategoriesRequest) (*contentv1.ListCategoriesResponse, error) {
	cs, err := s.App.ListCategories(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]*contentv1.Category, len(cs))
	for i, c := range cs {
		out[i] = &contentv1.Category{Id: c.ID, Name: c.Name}
	}
	return &contentv1.ListCategoriesResponse{Categories: out}, nil
}

func (s *Server) CreateCategory(ctx context.Context, r *contentv1.CreateCategoryRequest) (*contentv1.CreateCategoryResponse, error) {
	c, err := caller(ctx)
	if err != nil {
		return nil, err
	}
	cat, err := s.App.CreateCategory(ctx, c, r.GetName())
	if err != nil {
		return nil, err
	}
	return &contentv1.CreateCategoryResponse{Category: &contentv1.Category{Id: cat.ID, Name: cat.Name}}, nil
}

func (s *Server) GetPostRefs(ctx context.Context, r *contentv1.GetPostRefsRequest) (*contentv1.GetPostRefsResponse, error) {
	ps, err := s.App.Refs(ctx, r.GetIds())
	if err != nil {
		return nil, err
	}
	out := make([]*contentv1.PostRef, len(ps))
	for i, p := range ps {
		out[i] = &contentv1.PostRef{Id: p.ID(), AuthorId: p.AuthorID(), PublicationId: p.PublicationID(),
			Status: postgres.StatusToProto(p.Status()), Slug: p.Slug(), Title: p.Text().Title}
	}
	return &contentv1.GetPostRefsResponse{Posts: out}, nil
}

func ts(t *time.Time) *timestamppb.Timestamp {
	if t == nil {
		return nil
	}
	return timestamppb.New(*t)
}

// withLabels is ToProto plus the post's label ids.
func (s *Server) withLabels(ctx context.Context, p *post.Post) (*contentv1.Post, error) {
	pb := ToProto(p)
	m, err := s.App.LabelsOf(ctx, p)
	pb.LabelIds = m[p.ID()]
	return pb, err
}

func ToProto(p *post.Post) *contentv1.Post {
	t := p.Text()
	return &contentv1.Post{
		Id: p.ID(), AuthorId: p.AuthorID(), PublicationId: p.PublicationID(), Title: t.Title, Subtitle: t.Subtitle,
		Slug: p.Slug(), Body: t.Body, Excerpt: post.Excerpt(t.Body), CoverUrl: t.CoverURL, CanonicalUrl: t.CanonicalURL,
		CategoryId: t.CategoryID, Tags: t.Tags, Status: postgres.StatusToProto(p.Status()),
		PublishAt: ts(p.PublishAt()), PublishedAt: ts(p.PublishedAt()), ReadingMinutes: int32(post.ReadingMinutes(t.Body)),
		CreatedAt: timestamppb.New(p.CreatedAt()), UpdatedAt: timestamppb.New(p.UpdatedAt()), Version: p.Version(),
	}
}

func (s *Server) ImportPost(ctx context.Context, r *contentv1.ImportPostRequest) (*contentv1.ImportPostResponse, error) {
	c, err := caller(ctx)
	if err != nil {
		return nil, err
	}
	p, err := s.App.Import(ctx, c, r.GetUrl())
	if err != nil {
		return nil, err
	}
	return &contentv1.ImportPostResponse{Post: ToProto(p)}, nil
}
