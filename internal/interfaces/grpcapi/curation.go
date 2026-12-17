package grpcapi

import (
	"context"

	"google.golang.org/protobuf/types/known/timestamppb"

	contentv1 "github.com/iBlog/iblog-ms-go-content/gen/iblog/content/v1"
	"github.com/iBlog/iblog-ms-go-content/internal/application"
	"github.com/iBlog/iblog-ms-go-content/internal/domain/label"
	"github.com/iBlog/iblog-ms-go-content/internal/domain/series"
	"github.com/iBlog/iblog-ms-go-content/internal/infrastructure/postgres"
	"github.com/iBlog/iblog-ms-go-content/internal/interfaces/grpcx"
)

// optionalCaller is the signed-in user or an anonymous reader.
func optionalCaller(ctx context.Context) application.Caller {
	if c := grpcx.Claims(ctx); c != nil {
		return callerOf(ctx, c)
	}
	return application.Caller{}
}

func labelProto(l label.Label) *contentv1.Label {
	return &contentv1.Label{Id: l.ID, Name: l.Name, Color: l.Color}
}

func (s *Server) ListLabels(ctx context.Context, _ *contentv1.ListLabelsRequest) (*contentv1.ListLabelsResponse, error) {
	ls, err := s.App.ListLabels(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]*contentv1.Label, len(ls))
	for i, l := range ls {
		out[i] = labelProto(l)
	}
	return &contentv1.ListLabelsResponse{Labels: out}, nil
}

func (s *Server) CreateLabel(ctx context.Context, r *contentv1.CreateLabelRequest) (*contentv1.CreateLabelResponse, error) {
	c, err := caller(ctx)
	if err != nil {
		return nil, err
	}
	l, err := s.App.CreateLabel(ctx, c, r.GetName(), r.GetColor())
	if err != nil {
		return nil, err
	}
	return &contentv1.CreateLabelResponse{Label: labelProto(l)}, nil
}

func (s *Server) DeleteLabel(ctx context.Context, r *contentv1.DeleteLabelRequest) (*contentv1.DeleteLabelResponse, error) {
	c, err := caller(ctx)
	if err != nil {
		return nil, err
	}
	return &contentv1.DeleteLabelResponse{}, s.App.DeleteLabel(ctx, c, r.GetId())
}

func (s *Server) SetPostLabels(ctx context.Context, r *contentv1.SetPostLabelsRequest) (*contentv1.SetPostLabelsResponse, error) {
	c, err := caller(ctx)
	if err != nil {
		return nil, err
	}
	ids, err := s.App.SetPostLabels(ctx, c, r.GetPostId(), r.GetLabelIds())
	if err != nil {
		return nil, err
	}
	return &contentv1.SetPostLabelsResponse{LabelIds: ids}, nil
}

func seriesProto(x *series.Series, parts int) *contentv1.Series {
	return &contentv1.Series{
		Id: x.ID(), AuthorId: x.AuthorID(), Slug: x.Slug(), Title: x.Title(), Description: x.Description(),
		Parts: int32(parts), CreatedAt: timestamppb.New(x.CreatedAt()), UpdatedAt: timestamppb.New(x.UpdatedAt()), Version: x.Version(),
	}
}

func partProto(p *series.Part) *contentv1.SeriesPart {
	if p == nil {
		return nil
	}
	return &contentv1.SeriesPart{Position: int32(p.Position), PostId: p.PostID, Title: p.Title, Slug: p.Slug,
		Status: postgres.StatusToProto(p.Status), PublishedAt: ts(p.PublishedAt)}
}

func partsProto(ps []series.Part) []*contentv1.SeriesPart {
	out := make([]*contentv1.SeriesPart, len(ps))
	for i := range ps {
		out[i] = partProto(&ps[i])
	}
	return out
}

func (s *Server) CreateSeries(ctx context.Context, r *contentv1.CreateSeriesRequest) (*contentv1.CreateSeriesResponse, error) {
	c, err := caller(ctx)
	if err != nil {
		return nil, err
	}
	x, err := s.App.CreateSeries(ctx, c, r.GetTitle(), r.GetDescription())
	if err != nil {
		return nil, err
	}
	return &contentv1.CreateSeriesResponse{Series: seriesProto(x, 0)}, nil
}

func (s *Server) UpdateSeries(ctx context.Context, r *contentv1.UpdateSeriesRequest) (*contentv1.UpdateSeriesResponse, error) {
	c, err := caller(ctx)
	if err != nil {
		return nil, err
	}
	x, err := s.App.UpdateSeries(ctx, c, r.GetId(), r.Title, r.Description, r.GetVersion())
	if err != nil {
		return nil, err
	}
	return &contentv1.UpdateSeriesResponse{Series: seriesProto(x, len(x.PostIDs()))}, nil
}

func (s *Server) DeleteSeries(ctx context.Context, r *contentv1.DeleteSeriesRequest) (*contentv1.DeleteSeriesResponse, error) {
	c, err := caller(ctx)
	if err != nil {
		return nil, err
	}
	return &contentv1.DeleteSeriesResponse{}, s.App.DeleteSeries(ctx, c, r.GetId())
}

func (s *Server) SetSeriesPosts(ctx context.Context, r *contentv1.SetSeriesPostsRequest) (*contentv1.SetSeriesPostsResponse, error) {
	c, err := caller(ctx)
	if err != nil {
		return nil, err
	}
	x, parts, err := s.App.SetSeriesPosts(ctx, c, r.GetId(), r.GetPostIds(), r.GetVersion())
	if err != nil {
		return nil, err
	}
	return &contentv1.SetSeriesPostsResponse{Series: seriesProto(x, len(parts)), Parts: partsProto(parts)}, nil
}

func (s *Server) GetSeries(ctx context.Context, r *contentv1.GetSeriesRequest) (*contentv1.GetSeriesResponse, error) {
	x, parts, err := s.App.GetSeries(ctx, optionalCaller(ctx), r.GetId(), r.GetSlug())
	if err != nil {
		return nil, err
	}
	return &contentv1.GetSeriesResponse{Series: seriesProto(x, len(parts)), Parts: partsProto(parts)}, nil
}

func (s *Server) ListSeries(ctx context.Context, r *contentv1.ListSeriesRequest) (*contentv1.ListSeriesResponse, error) {
	xs, err := s.App.ListSeries(ctx, optionalCaller(ctx), r.GetAuthorId())
	if err != nil {
		return nil, err
	}
	out := make([]*contentv1.Series, len(xs))
	for i, x := range xs {
		out[i] = seriesProto(x.Series, x.Parts)
	}
	return &contentv1.ListSeriesResponse{Series: out}, nil
}

func (s *Server) GetPostSeries(ctx context.Context, r *contentv1.GetPostSeriesRequest) (*contentv1.GetPostSeriesResponse, error) {
	n, err := s.App.PostSeries(ctx, optionalCaller(ctx), r.GetPostId())
	if err != nil {
		return nil, err
	}
	return &contentv1.GetPostSeriesResponse{
		Series: seriesProto(n.Series, len(n.Parts)), Position: int32(n.Position),
		Prev: partProto(n.Prev), Next: partProto(n.Next), Parts: partsProto(n.Parts),
	}, nil
}

func (s *Server) RestoreRevision(ctx context.Context, r *contentv1.RestoreRevisionRequest) (*contentv1.RestoreRevisionResponse, error) {
	c, err := caller(ctx)
	if err != nil {
		return nil, err
	}
	p, err := s.App.RestoreRevision(ctx, c, r.GetPostId(), r.GetVersion())
	if err != nil {
		return nil, err
	}
	pb, err := s.withLabels(ctx, p)
	return &contentv1.RestoreRevisionResponse{Post: pb}, err
}

func (s *Server) DeleteCategory(ctx context.Context, r *contentv1.DeleteCategoryRequest) (*contentv1.DeleteCategoryResponse, error) {
	c, err := caller(ctx)
	if err != nil {
		return nil, err
	}
	return &contentv1.DeleteCategoryResponse{}, s.App.DeleteCategory(ctx, c, r.GetId())
}

func (s *Server) ListTags(ctx context.Context, r *contentv1.ListTagsRequest) (*contentv1.ListTagsResponse, error) {
	limit := int(r.GetLimit())
	if limit == 0 {
		limit = 50
	}
	ts, err := s.App.Tags(ctx, limit)
	if err != nil {
		return nil, err
	}
	out := make([]*contentv1.TagCount, len(ts))
	for i, t := range ts {
		out[i] = &contentv1.TagCount{Tag: t.Tag, Posts: t.Posts}
	}
	return &contentv1.ListTagsResponse{Tags: out}, nil
}

func (s *Server) RelatedPosts(ctx context.Context, r *contentv1.RelatedPostsRequest) (*contentv1.RelatedPostsResponse, error) {
	limit := int(r.GetLimit())
	if limit == 0 {
		limit = 5
	}
	ps, err := s.App.Related(ctx, viewer(ctx), r.GetId(), limit)
	if err != nil {
		return nil, err
	}
	out := make([]*contentv1.Post, len(ps))
	for i, p := range ps {
		out[i] = ToProto(p)
		out[i].Body = ""
	}
	return &contentv1.RelatedPostsResponse{Posts: out}, nil
}
