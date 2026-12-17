package series

import (
	"testing"
	"time"

	"github.com/iBlog/iblog-ms-go-content/internal/domain/post"
	"github.com/iBlog/iblog-ms-go-content/internal/domain/shared/errs"
)

func TestSeriesRules(t *testing.T) {
	now := time.Now()
	if _, err := New(1, 9, "  ", "", now); !errs.Is(err, "series.title_length") {
		t.Fatalf("empty title: %v", err)
	}
	s, _ := New(1, 9, "Go in Depth", "", now)
	if s.Slug() != "go-in-depth-1" {
		t.Fatalf("slug = %q", s.Slug())
	}
	s.Saved(1)
	mine := func(id int64) bool { return id < 100 }
	if err := s.SetPosts(Actor{UserID: 8}, []int64{1}, mine, 0, now); !errs.Is(err, "series.forbidden") {
		t.Fatalf("stranger: %v", err)
	}
	if err := s.SetPosts(Actor{UserID: 9}, []int64{1, 1}, mine, 0, now); !errs.Is(err, "series.duplicate_post") {
		t.Fatalf("dup: %v", err)
	}
	if err := s.SetPosts(Actor{UserID: 9}, []int64{1, 200}, mine, 0, now); !errs.Is(err, "series.foreign_post") {
		t.Fatalf("foreign: %v", err)
	}
	if err := s.SetPosts(Actor{UserID: 9}, []int64{3, 1}, mine, 7, now); !errs.Is(err, "series.stale") {
		t.Fatalf("stale: %v", err)
	}
	if err := s.SetPosts(Actor{UserID: 8, Admin: true}, []int64{3, 1}, mine, 1, now); err != nil || !s.Changed() {
		t.Fatalf("admin set: %v", err)
	}

	parts := []Part{{PostID: 3, Status: post.StatusPublished}, {PostID: 5, Status: post.StatusDraft}, {PostID: 1, Status: post.StatusPublished}}
	vis := Visible(parts, false)
	pos, prev, next, ok := Navigate(vis, 1)
	if len(vis) != 2 || !ok || pos != 2 || prev.PostID != 3 || next != nil {
		t.Fatalf("navigate: %v %d %v %v", vis, pos, prev, next)
	}
	if _, _, _, ok := Navigate(vis, 5); ok {
		t.Fatal("draft visible to readers")
	}
}
