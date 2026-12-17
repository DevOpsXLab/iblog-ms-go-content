package post

import (
	"fmt"
	"testing"
	"time"

	"github.com/iBlog/iblog-ms-go-content/internal/domain/shared/errs"
)

var t0 = time.Date(2026, 10, 6, 9, 0, 0, 0, time.UTC)

const author = 5

func draft(t *testing.T) *Post {
	t.Helper()
	p, err := New(42, author, Text{Title: "  Hello, Wörld! ", Body: "one two three", Tags: []string{"Go", "go ", "Kafka"}}, t0)
	if err != nil {
		t.Fatal(err)
	}
	p.PullEvents()
	return p
}

func TestNew(t *testing.T) {
	p := draft(t)
	if p.Slug() != "hello-world-16" {
		t.Errorf("slug = %q", p.Slug())
	}
	if got := p.Text().Tags; len(got) != 2 || got[0] != "go" || got[1] != "kafka" {
		t.Errorf("tags = %v", got)
	}
	if _, err := New(1, 1, Text{Title: " "}, t0); errs.KindOf(err) != errs.KindInvalid {
		t.Errorf("empty title err = %v", err)
	}
	if _, err := New(1, 1, Text{Title: "x", Tags: []string{"a", "b", "c", "d", "e", "f"}}, t0); !errs.Is(err, "post.too_many_tags") {
		t.Errorf("6 tags err = %v", err)
	}
}

func TestEditKeepsRevision(t *testing.T) {
	p := draft(t)
	title := "New title"
	if err := p.Edit(Actor{UserID: author}, Patch{Title: &title}, t0); err != nil {
		t.Fatal(err)
	}
	if r := p.PullRevisions(); len(r) != 1 || r[0].Title != "Hello, Wörld!" {
		t.Fatalf("revisions = %#v", r)
	}
	if p.Slug() != "hello-world-16" {
		t.Error("slug changed with title")
	}
	cover := "https://x/y.png"
	_ = p.Edit(Actor{UserID: author}, Patch{CoverURL: &cover}, t0)
	if r := p.PullRevisions(); len(r) != 0 {
		t.Fatal("cover change stored a text revision")
	}
	if err := p.Edit(Actor{UserID: 99}, Patch{Title: &title}, t0); errs.KindOf(err) != errs.KindForbidden {
		t.Fatalf("stranger edit err = %v", err)
	}
	if err := p.Edit(Actor{UserID: 99, MayEdit: true}, Patch{Title: &title}, t0); err != nil {
		t.Fatalf("editor edit err = %v", err)
	}
}

func TestPublishFlow(t *testing.T) {
	p := draft(t)
	a := Actor{UserID: author}
	if err := p.Schedule(a, t0.Add(-time.Minute), t0); !errs.Is(err, "post.schedule_past") {
		t.Fatalf("past schedule err = %v", err)
	}
	at := t0.Add(time.Hour)
	if err := p.Schedule(a, at, t0); err != nil {
		t.Fatal(err)
	}
	if p.PublishDue(t0) {
		t.Fatal("published early")
	}
	if !p.PublishDue(at) || p.Status() != StatusPublished || !p.PublishedAt().Equal(at) {
		t.Fatalf("status=%s publishedAt=%v", p.Status(), p.PublishedAt())
	}
	if p.PublishDue(at) {
		t.Fatal("published twice")
	}
	ev := p.PullEvents()
	if _, ok := ev[len(ev)-1].(Published); !ok {
		t.Fatalf("events = %#v", ev)
	}

	// Going unlisted leaves feeds.
	_ = p.Publish(a, true, at)
	if ev := p.PullEvents(); len(ev) != 1 {
		t.Fatalf("unlisted events = %#v", ev)
	} else if u, ok := ev[0].(Unpublished); !ok || !u.Unlisted {
		t.Fatalf("unlisted event = %#v", ev[0])
	}
	if !p.VisibleTo(0) {
		t.Fatal("unlisted post hidden from link visitors")
	}
	_ = p.Unpublish(a, at)
	if p.VisibleTo(0) || !p.VisibleTo(author) {
		t.Fatal("draft visibility wrong")
	}
}

func TestRescheduledCommandIgnored(t *testing.T) {
	p := draft(t)
	a := Actor{UserID: author}
	_ = p.Schedule(a, t0.Add(time.Hour), t0)
	_ = p.Schedule(a, t0.Add(3*time.Hour), t0)
	if p.PublishDue(t0.Add(time.Hour)) {
		t.Fatal("old schedule's command published the post")
	}
}

func TestExcerptAndReading(t *testing.T) {
	if ReadingMinutes("") != 1 {
		t.Error("empty body reading time")
	}
	if got := Excerpt("# Title\n\nSome **bold** text"); got != "Title Some bold text" {
		t.Errorf("excerpt = %q", got)
	}
}

func TestMentionsInEvents(t *testing.T) {
	now := time.Now()
	a := Actor{UserID: 1}
	p, _ := New(1, 1, Text{Title: "T", Body: "hi @ann"}, now)
	body := "hi @ann and @bob"
	_ = p.Edit(a, Patch{Body: &body}, now) // draft: nobody told yet
	_ = p.Publish(a, false, now)
	body2 := "hi @ann, @bob and @cat"
	_ = p.Edit(a, Patch{Body: &body2}, now)
	var got [][]string
	for _, e := range p.PullEvents() {
		switch e := e.(type) {
		case Updated:
			got = append(got, e.Mentions)
		case Published:
			got = append(got, e.Mentions)
		}
	}
	want := fmt.Sprint([][]string{nil, {"ann", "bob"}, {"cat"}})
	if fmt.Sprint(got) != want {
		t.Fatalf("mentions = %v, want %v", got, want)
	}
}

func TestCheckURL(t *testing.T) {
	for _, ok := range []string{"", "https://x.io/a.png", "http://x.io", "/v1/uploads/a.png", "/api/uploads/b.jpg"} {
		if err := checkURL("u", ok); err != nil {
			t.Errorf("%q rejected: %v", ok, err)
		}
	}
	for _, bad := range []string{"javascript:alert(1)", "data:text/html,x", "//evil.io/x", "ftp://x.io", "JaVaScRiPt:alert(1)", "https://"} {
		if err := checkURL("u", bad); !errs.Is(err, "post.u_invalid") {
			t.Errorf("%q accepted: %v", bad, err)
		}
	}
}

func TestDraftToUnlistedTellsReaders(t *testing.T) {
	p := draft(t)
	if err := p.Publish(Actor{UserID: author}, true, t0); err != nil {
		t.Fatal(err)
	}
	ev := p.PullEvents()
	if u, ok := ev[len(ev)-1].(Unpublished); !ok || !u.Unlisted {
		t.Fatalf("events = %#v", ev)
	}
}
