package application_test

import (
	"context"
	"testing"

	"github.com/iBlog/iblog-ms-go-content/internal/application"
	"github.com/iBlog/iblog-ms-go-content/internal/domain/post"
	"github.com/iBlog/iblog-ms-go-content/internal/domain/shared/ddd"
	"github.com/iBlog/iblog-ms-go-content/internal/domain/shared/errs"
	"github.com/iBlog/iblog-ms-go-content/internal/infrastructure/postgres"
	"github.com/iBlog/iblog-ms-go-content/internal/testkit"
	"github.com/iBlog/iblog-ms-go-content/migrations"
)

type noPubs struct{}

func (noPubs) Role(context.Context, int64, int64) (string, error) { return "", nil }

type noCache struct{}

func (noCache) Invalidate(context.Context, *post.Post) {}

func TestSeriesAndLabels(t *testing.T) {
	pool := testkit.Postgres(t, migrations.FS)
	ctx := context.Background()
	posts := &postgres.Posts{Pool: pool}
	svc := &application.Service{
		Posts: posts, Categories: &postgres.Categories{Pool: pool}, Labels: &postgres.Labels{Pool: pool},
		Series: &postgres.Series{Pool: pool}, Publications: noPubs{}, Purges: posts, Cache: noCache{}, Clock: ddd.SystemClock{},
	}
	ann, bob, admin := application.Caller{UserID: 1}, application.Caller{UserID: 2}, application.Caller{UserID: 9, Perms: []string{"*"}}
	mk := func(c application.Caller, title string, publish bool) int64 {
		p, err := svc.Create(ctx, c, post.Text{Title: title, Body: "body"}, 0)
		if err != nil {
			t.Fatal(err)
		}
		if publish {
			if _, err := svc.Publish(ctx, c, p.ID(), false); err != nil {
				t.Fatal(err)
			}
		}
		return p.ID()
	}
	p1, p2, draft, foreign := mk(ann, "One", true), mk(ann, "Two", true), mk(ann, "Draft", false), mk(bob, "Bob's", true)

	// Labels: admin-curated, picked by whoever edits the post.
	if _, err := svc.CreateLabel(ctx, ann, "Go", ""); !errs.Is(err, "label.forbidden") {
		t.Fatalf("non-admin label: %v", err)
	}
	goL, _ := svc.CreateLabel(ctx, admin, "Go", "#00ADD8")
	if _, err := svc.CreateLabel(ctx, admin, "go", ""); !errs.Is(err, "label.exists") {
		t.Fatalf("dup label: %v", err)
	}
	if _, err := svc.SetPostLabels(ctx, bob, p1, []int64{goL.ID}); err == nil {
		t.Fatal("stranger labelled a post")
	}
	if _, err := svc.SetPostLabels(ctx, ann, p1, []int64{goL.ID, 999}); !errs.Is(err, "label.unknown") {
		t.Fatalf("unknown label: %v", err)
	}
	if ids, err := svc.SetPostLabels(ctx, ann, p1, []int64{goL.ID, goL.ID}); err != nil || len(ids) != 1 {
		t.Fatalf("set labels: %v %v", ids, err)
	}
	listed, _, _ := svc.List(ctx, 0, post.Query{LabelID: goL.ID, Limit: 10})
	if len(listed) != 1 || listed[0].ID() != p1 {
		t.Fatalf("label filter = %d posts", len(listed))
	}

	// Series: author's own posts, ordered; readers see published parts.
	sr, err := svc.CreateSeries(ctx, ann, "Learning Go", "")
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := svc.SetSeriesPosts(ctx, ann, sr.ID(), []int64{p2, foreign}, 0); !errs.Is(err, "series.foreign_post") {
		t.Fatalf("foreign post: %v", err)
	}
	if _, parts, err := svc.SetSeriesPosts(ctx, ann, sr.ID(), []int64{p2, draft, p1}, sr.Version()); err != nil || len(parts) != 3 {
		t.Fatalf("set parts: %v %d", err, len(parts))
	}
	other, _ := svc.CreateSeries(ctx, ann, "Other", "")
	if _, _, err := svc.SetSeriesPosts(ctx, ann, other.ID(), []int64{p1}, 0); !errs.Is(err, "series.post_taken") {
		t.Fatalf("post in two series: %v", err)
	}
	_, readerParts, _ := svc.GetSeries(ctx, application.Caller{}, 0, "learning-go-"+itoa36(sr.ID()))
	if len(readerParts) != 2 || readerParts[1].PostID != p1 || readerParts[1].Position != 2 {
		t.Fatalf("reader parts = %+v", readerParts)
	}
	nav, err := svc.PostSeries(ctx, application.Caller{}, p1)
	if err != nil || nav.Prev == nil || nav.Prev.PostID != p2 || nav.Next != nil {
		t.Fatalf("nav = %+v %v", nav, err)
	}
	list, _ := svc.ListSeries(ctx, application.Caller{}, 1)
	if len(list) != 1 { // "Other" is empty, hidden from readers
		t.Fatalf("reader series list = %d", len(list))
	}

	// Moderators may remove anyone's post; plain users may not.
	if err := svc.Delete(ctx, ann, foreign); err == nil {
		t.Fatal("stranger deleted a post")
	}
	if err := svc.Delete(ctx, application.Caller{UserID: 8, Perms: []string{"post.update", "post.delete", "post.read_draft"}}, foreign); err != nil {
		t.Fatalf("moderator delete: %v", err)
	}
	if err := svc.RemoveReported(ctx, 8, foreign); err != nil { // redelivered takedown
		t.Fatalf("remove again: %v", err)
	}
	if err := svc.RemoveReported(ctx, 8, p2); err != nil {
		t.Fatalf("takedown: %v", err)
	}

	// Purge removes the author's series with their posts.
	if err := svc.PurgeUser(ctx, 1); err != nil {
		t.Fatal(err)
	}
	if c := testkit.Count(t, pool, `SELECT count(*) FROM series`); c != 0 {
		t.Fatalf("series left = %d", c)
	}
}

func itoa36(id int64) string { return post.MakeSlug("x", id)[2:] }
