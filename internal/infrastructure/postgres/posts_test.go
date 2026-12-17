package postgres

import (
	"context"
	"testing"
	"time"

	"github.com/iBlog/iblog-ms-go-content/internal/domain/post"
	"github.com/iBlog/iblog-ms-go-content/internal/domain/shared/errs"
	"github.com/iBlog/iblog-ms-go-content/internal/testkit"
	"github.com/iBlog/iblog-ms-go-content/migrations"
)

func newPost(t *testing.T, r *Posts, author int64, title string) *post.Post {
	t.Helper()
	id, err := r.NextID(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	p, err := post.New(id, author, post.Text{Title: title, Body: "body text", Tags: []string{"go"}}, time.Now().UTC())
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func TestPostsRepository(t *testing.T) {
	pool := testkit.Postgres(t, migrations.FS)
	ctx := context.Background()
	r := &Posts{Pool: pool}
	a := post.Actor{UserID: 1}

	// Three published posts, one minute apart, plus a draft.
	base := time.Now().UTC().Add(-time.Hour)
	for i := range 3 {
		p := newPost(t, r, 1, "Post")
		_ = p.Publish(a, false, base.Add(time.Duration(i)*time.Minute))
		if err := r.Save(ctx, p); err != nil {
			t.Fatal(err)
		}
	}
	d := newPost(t, r, 1, "Draft")
	if err := r.Save(ctx, d); err != nil {
		t.Fatal(err)
	}

	page1, cur, err := r.List(ctx, post.Query{Tag: "Go", Limit: 2})
	if err != nil || len(page1) != 2 || cur == "" {
		t.Fatalf("page1 = %d posts, cursor %q, err %v", len(page1), cur, err)
	}
	page2, cur2, err := r.List(ctx, post.Query{Tag: "go", Limit: 2, Cursor: cur})
	if err != nil || len(page2) != 1 || cur2 != "" {
		t.Fatalf("page2 = %d posts, cursor %q, err %v", len(page2), cur2, err)
	}
	if page2[0].ID() == page1[0].ID() || page2[0].ID() == page1[1].ID() {
		t.Fatal("pages overlap")
	}
	drafts, _, _ := r.List(ctx, post.Query{AuthorID: 1, Drafts: true, Limit: 10})
	if len(drafts) != 1 || drafts[0].ID() != d.ID() {
		t.Fatalf("drafts = %d", len(drafts))
	}

	// Edit keeps a revision; a stale writer conflicts.
	x, _ := r.ByID(ctx, d.ID())
	y, _ := r.ByID(ctx, d.ID())
	title := "Draft v2"
	_ = x.Edit(a, post.Patch{Title: &title}, time.Now())
	_ = y.Edit(a, post.Patch{Title: &title}, time.Now())
	if err := r.Save(ctx, x); err != nil {
		t.Fatal(err)
	}
	if err := r.Save(ctx, y); !errs.Is(err, "post.concurrent_update") {
		t.Fatalf("stale save err = %v", err)
	}
	if rs, _ := r.Revisions(ctx, d.ID()); len(rs) != 1 || rs[0].Title != "Draft" {
		t.Fatalf("revisions = %#v", rs)
	}

	// Scheduling puts a delayed publish command in the outbox.
	z, _ := r.ByID(ctx, d.ID())
	at := time.Now().Add(2 * time.Hour)
	if err := z.Schedule(a, at, time.Now()); err != nil {
		t.Fatal(err)
	}
	if err := r.Save(ctx, z); err != nil {
		t.Fatal(err)
	}
	if n := testkit.Count(t, pool, `SELECT count(*) FROM outbox WHERE topic='content.publish.cmd.v1' AND available_at > now() + interval '1 hour'`); n != 1 {
		t.Fatalf("delayed publish commands = %d", n)
	}

	// Purge deletes every post of the author and acks once.
	mine, _ := r.ByAuthor(ctx, 1)
	for _, p := range mine {
		p.Purge()
	}
	if err := r.SavePurge(ctx, 1, mine); err != nil {
		t.Fatal(err)
	}
	if n := testkit.Count(t, pool, `SELECT count(*) FROM posts`); n != 0 {
		t.Fatalf("posts left = %d", n)
	}
	if n := testkit.Count(t, pool, `SELECT count(*) FROM outbox WHERE event_type='content.post.deleted'`); n != 4 {
		t.Fatalf("PostDeleted events = %d", n)
	}
}
