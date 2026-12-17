// Package label is the admin-curated, coloured list of post labels. Tags stay
// free-form; labels are the fixed set editors pick from.
package label

import (
	"context"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/iBlog/iblog-ms-go-content/internal/domain/shared/errs"
)

// MaxPerPost is how many labels one post may carry.
const MaxPerPost = 5

const DefaultColor = "#6b7280"

var hexColor = regexp.MustCompile(`^#[0-9a-f]{6}$`)

type Label struct {
	ID    int64
	Name  string
	Color string
}

func New(name, color string) (Label, error) {
	name = strings.TrimSpace(name)
	if n := utf8.RuneCountInString(name); n < 1 || n > 30 {
		return Label{}, errs.Invalid("label.name_length", "label name must be 1-30 characters")
	}
	color = strings.ToLower(strings.TrimSpace(color))
	if color == "" {
		color = DefaultColor
	}
	if !hexColor.MatchString(color) {
		return Label{}, errs.Invalid("label.color_invalid", "color must look like #1a2b3c")
	}
	return Label{Name: name, Color: color}, nil
}

// Normalize dedupes a post's label ids and enforces MaxPerPost.
func Normalize(ids []int64) ([]int64, error) {
	out := slices.Clone(ids)
	slices.Sort(out)
	out = slices.Compact(out)
	out = slices.DeleteFunc(out, func(id int64) bool { return id <= 0 })
	if len(out) > MaxPerPost {
		return nil, errs.Invalid("label.too_many", "a post can have at most %d labels", MaxPerPost)
	}
	return out, nil
}

type Repository interface {
	Create(ctx context.Context, l Label) (Label, error)
	List(ctx context.Context) ([]Label, error)
	Delete(ctx context.Context, id int64) error
	// SetForPost replaces a post's labels; unknown ids are rejected.
	SetForPost(ctx context.Context, postID int64, ids []int64) error
	// ForPosts returns each post's label ids.
	ForPosts(ctx context.Context, postIDs []int64) (map[int64][]int64, error)
}
