package post

import (
	"math"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"unicode"

	"golang.org/x/text/unicode/norm"

	"github.com/iBlog/iblog-ms-go-content/internal/domain/shared/errs"
)

type Status string

const (
	StatusDraft     Status = "draft"
	StatusScheduled Status = "scheduled"
	StatusPublished Status = "published"
	StatusUnlisted  Status = "unlisted" // published, reachable by link, kept out of feeds
)

// Live reports whether readers can open the post.
func (s Status) Live() bool { return s == StatusPublished || s == StatusUnlisted }

const (
	MaxTitle    = 150
	MaxSubtitle = 200
	MaxBody     = 100_000
	MaxTags     = 5
	MaxTagLen   = 30
	MaxURL      = 500
)

func checkLen(field, s string, min, max int) error {
	n := len([]rune(s))
	if n < min || n > max {
		if min > 0 {
			return errs.Invalid("post."+field+"_length", "%s must be %d-%d characters", field, min, max)
		}
		return errs.Invalid("post."+field+"_too_long", "%s must be at most %d characters", field, max)
	}
	return nil
}

// NormalizeTags lower-cases, trims, de-duplicates and validates tags.
func NormalizeTags(in []string) ([]string, error) {
	out := make([]string, 0, len(in))
	seen := map[string]bool{}
	for _, t := range in {
		t = strings.ToLower(strings.Join(strings.Fields(t), " "))
		if t == "" || seen[t] {
			continue
		}
		if len([]rune(t)) > MaxTagLen {
			return nil, errs.Invalid("post.tag_too_long", "tags must be at most %d characters", MaxTagLen)
		}
		seen[t] = true
		out = append(out, t)
	}
	if len(out) > MaxTags {
		return nil, errs.Invalid("post.too_many_tags", "a post can have at most %d tags", MaxTags)
	}
	return out, nil
}

var nonSlug = regexp.MustCompile(`[^a-z0-9]+`)

// MakeSlug is the title in URL form plus the id, so it is unique without a
// lookup and stays stable when the title changes later.
func MakeSlug(title string, id int64) string {
	t := norm.NFKD.String(strings.ToLower(title))
	t = strings.Map(func(r rune) rune {
		if unicode.Is(unicode.Mn, r) { // drop accents: "é" -> "e"
			return -1
		}
		return r
	}, t)
	t = strings.Trim(nonSlug.ReplaceAllString(t, "-"), "-")
	if len(t) > 60 {
		t = strings.TrimRight(t[:60], "-")
	}
	id36 := strconv.FormatInt(id, 36)
	if t == "" {
		return id36
	}
	return t + "-" + id36
}

// ReadingMinutes assumes 230 words a minute, at least 1.
func ReadingMinutes(body string) int {
	return max(1, int(math.Ceil(float64(len(strings.Fields(body)))/230)))
}

var mdNoise = regexp.MustCompile("[#*_`>\\[\\]()!~-]+")

// Excerpt is the first ~200 characters of the body without markdown marks.
func Excerpt(body string) string {
	s := strings.Join(strings.Fields(mdNoise.ReplaceAllString(body, " ")), " ")
	r := []rune(s)
	if len(r) <= 200 {
		return s
	}
	cut := string(r[:200])
	if i := strings.LastIndex(cut, " "); i > 120 {
		cut = cut[:i]
	}
	return cut + "…"
}

// checkURL accepts an empty value, our own uploads or an absolute http(s)
// URL. Other schemes (javascript:, data:) would be stored XSS wherever the
// value is rendered in href or src.
func checkURL(field, s string) error {
	if s == "" || strings.HasPrefix(s, "/v1/uploads/") || strings.HasPrefix(s, "/api/uploads/") {
		return nil
	}
	if u, err := url.Parse(s); err == nil && (u.Scheme == "http" || u.Scheme == "https") && u.Host != "" {
		return nil
	}
	return errs.Invalid("post."+field+"_invalid", "%s must be an http(s) URL or an upload", field)
}
