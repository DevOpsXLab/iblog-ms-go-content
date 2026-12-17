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

func TestDiscovery(t *testing.T) {
	pool := testkit.Postgres(t, migrations.FS)
	ctx := context.Background()
	posts := &postgres.Posts{Pool: pool}
	cats := &postgres.Categories{Pool: pool}
	svc := &application.Service{
		Posts: posts, Categories: cats, Labels: &postgres.Labels{Pool: pool}, Series: &postgres.Series{Pool: pool},
		Publications: noPubs{}, Purges: posts, Cache: noCache{}, Clock: ddd.SystemClock{},
	}
	ann, admin := application.Caller{UserID: 1}, application.Caller{UserID: 9, Perms: []string{"*"}}
	cat, _ := svc.CreateCategory(ctx, admin, "Go")
	mk := func(title, body string, tags []string, catID int64, publish bool) int64 {
		p, err := svc.Create(ctx, ann, post.Text{Title: title, Body: body, Tags: tags, CategoryID: catID}, 0)
		if err != nil {
			t.Fatal(err)
		}
		if publish {
			_, _ = svc.Publish(ctx, ann, p.ID(), false)
		}
		return p.ID()
	}
	a := mk("Goroutines explained", "channels and select", []string{"go", "concurrency"}, cat.ID, true)
	b := mk("Rust ownership", "borrow checker", []string{"rust"}, 0, true)
	c := mk("More Go", "generics", []string{"go"}, 0, true)
	_ = mk("Secret draft", "channels", []string{"go"}, 0, false)

	found, _, _ := svc.List(ctx, 0, post.Query{Search: "channels", Limit: 10})
	if len(found) != 1 || found[0].ID() != a {
		t.Fatalf("search = %d", len(found))
	}
	byIDs, _, _ := svc.List(ctx, 0, post.Query{IDs: []int64{b, c}, Limit: 10})
	if len(byIDs) != 2 {
		t.Fatalf("ids = %d", len(byIDs))
	}
	tags, _ := svc.Tags(ctx, 10)
	if len(tags) == 0 || tags[0].Tag != "go" || tags[0].Posts != 2 {
		t.Fatalf("tags = %+v", tags)
	}
	rel, _ := svc.Related(ctx, 0, a, 5)
	if len(rel) != 1 || rel[0].ID() != c {
		t.Fatalf("related = %d", len(rel))
	}
	if _, _, err := svc.ListAll(ctx, ann, post.Query{Status: post.StatusDraft}); !errs.Is(err, "post.admin_only") {
		t.Fatalf("non-admin all: %v", err)
	}
	drafts, _, _ := svc.ListAll(ctx, admin, post.Query{Status: post.StatusDraft, Limit: 10})
	if len(drafts) != 1 {
		t.Fatalf("admin drafts = %d", len(drafts))
	}

	// Restore: edit then bring back version 1's text.
	nb := "new body"
	_, _ = svc.Update(ctx, ann, b, application.UpdateInput{Patch: post.Patch{Body: &nb}})
	revs, _ := svc.Revisions(ctx, ann, b)
	p, err := svc.RestoreRevision(ctx, ann, b, revs[len(revs)-1].Version)
	if err != nil || p.Text().Body != "borrow checker" {
		t.Fatalf("restore: %v", err)
	}

	if err := svc.DeleteCategory(ctx, admin, cat.ID); err != nil {
		t.Fatal(err)
	}
}
