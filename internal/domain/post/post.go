// Package post is the Post aggregate: a story's text, its lifecycle
// (draft → scheduled → published/unlisted) and its edit history.
package post

import (
	"context"
	"slices"
	"strings"
	"time"

	"github.com/iBlog/iblog-ms-go-content/internal/domain/mention"
	"github.com/iBlog/iblog-ms-go-content/internal/domain/shared/ddd"
	"github.com/iBlog/iblog-ms-go-content/internal/domain/shared/errs"
)

// Text is the editable content of a post.
type Text struct {
	Title, Subtitle, Body  string
	CoverURL, CanonicalURL string
	CategoryID             int64
	Tags                   []string
}

func (t *Text) normalize() error {
	t.Title = strings.TrimSpace(t.Title)
	t.Subtitle = strings.TrimSpace(t.Subtitle)
	if err := checkLen("title", t.Title, 1, MaxTitle); err != nil {
		return err
	}
	if err := checkLen("subtitle", t.Subtitle, 0, MaxSubtitle); err != nil {
		return err
	}
	if err := checkLen("body", t.Body, 0, MaxBody); err != nil {
		return err
	}
	if err := checkLen("cover_url", t.CoverURL, 0, MaxURL); err != nil {
		return err
	}
	if err := checkLen("canonical_url", t.CanonicalURL, 0, MaxURL); err != nil {
		return err
	}
	if err := checkURL("cover_url", t.CoverURL); err != nil {
		return err
	}
	if err := checkURL("canonical_url", t.CanonicalURL); err != nil {
		return err
	}
	tags, err := NormalizeTags(t.Tags)
	t.Tags = tags
	return err
}

// Revision is the text before an edit; the repository stores it.
type Revision struct {
	Version               int64
	Title, Subtitle, Body string
	EditorID              int64
	CreatedAt             time.Time
}

type Post struct {
	ddd.AggregateRoot

	id, authorID, publicationID int64
	slug                        string
	text                        Text
	status                      Status
	publishAt, publishedAt      *time.Time
	createdAt, updatedAt        time.Time
	deleted                     bool
	revisions                   []Revision // pending, written on save
}

// New creates a draft.
func New(id, authorID int64, t Text, now time.Time) (*Post, error) {
	if err := t.normalize(); err != nil {
		return nil, err
	}
	p := &Post{id: id, authorID: authorID, slug: MakeSlug(t.Title, id), text: t, status: StatusDraft, createdAt: now, updatedAt: now}
	p.Record(Created{PostID: id, AuthorID: authorID, Title: t.Title, Slug: p.slug, Status: StatusDraft})
	return p, nil
}

var errNotAuthor = errs.Forbidden("post.forbidden", "only the author can do this")

// Actor is who is acting and what the application already checked for them.
type Actor struct {
	UserID int64
	// MayEdit is true when the actor edits someone else's post as an editor
	// or owner of its publication, or as an admin.
	MayEdit bool
}

// CanEdit is the edit check for changes kept outside the aggregate (labels).
func (p *Post) CanEdit(a Actor) error { return p.authorize(a) }

func (p *Post) authorize(a Actor) error {
	if p.deleted {
		return errs.NotFound("post.not_found", "post not found")
	}
	if a.UserID != p.authorID && !a.MayEdit {
		return errNotAuthor
	}
	return nil
}

// Patch changes only the set fields.
type Patch struct {
	Title, Subtitle, Body, CoverURL, CanonicalURL *string
	CategoryID                                    *int64
	Tags                                          *[]string
}

func (p *Post) Edit(a Actor, patch Patch, now time.Time) error {
	if err := p.authorize(a); err != nil {
		return err
	}
	prev := p.text
	next := p.text
	next.Tags = slices.Clone(p.text.Tags)
	set := func(dst *string, v *string) {
		if v != nil {
			*dst = *v
		}
	}
	set(&next.Title, patch.Title)
	set(&next.Subtitle, patch.Subtitle)
	set(&next.Body, patch.Body)
	set(&next.CoverURL, patch.CoverURL)
	set(&next.CanonicalURL, patch.CanonicalURL)
	if patch.CategoryID != nil {
		next.CategoryID = *patch.CategoryID
	}
	if patch.Tags != nil {
		next.Tags = *patch.Tags
	}
	if err := next.normalize(); err != nil {
		return err
	}
	if prev.Title != next.Title || prev.Subtitle != next.Subtitle || prev.Body != next.Body {
		p.revisions = append(p.revisions, Revision{
			Version: p.Version(), Title: prev.Title, Subtitle: prev.Subtitle, Body: prev.Body,
			EditorID: a.UserID, CreatedAt: now,
		})
	}
	var mentioned []string
	if p.status == StatusPublished {
		// Readers can already see it: tell only the newly mentioned.
		mentioned = mention.New(prev.Body, next.Body)
	}
	p.text, p.updatedAt = next, now
	p.recordUpdated(mentioned...)
	return nil
}

func (p *Post) recordUpdated(mentions ...string) {
	p.Record(Updated{PostID: p.id, AuthorID: p.authorID, CategoryID: p.text.CategoryID, Title: p.text.Title, Slug: p.slug,
		Excerpt: Excerpt(p.text.Body), Tags: p.text.Tags, Mentions: mentions})
}

// MoveToPublication sets or clears (0) the publication. The application has
// already asked publication whether the author may publish there.
func (p *Post) MoveToPublication(a Actor, publicationID int64) error {
	if err := p.authorize(a); err != nil {
		return err
	}
	if p.publicationID == publicationID {
		return nil
	}
	p.publicationID = publicationID
	p.recordUpdated()
	return nil
}

// LeavePublication is called when the publication is deleted.
func (p *Post) LeavePublication(publicationID int64) bool {
	if p.publicationID != publicationID || publicationID == 0 {
		return false
	}
	p.publicationID = 0
	p.recordUpdated()
	return true
}

func (p *Post) Publish(a Actor, unlisted bool, now time.Time) error {
	if err := p.authorize(a); err != nil {
		return err
	}
	p.publish(unlisted, now)
	return nil
}

func (p *Post) publish(unlisted bool, now time.Time) {
	want := StatusPublished
	if unlisted {
		want = StatusUnlisted
	}
	if p.status == want {
		return
	}
	p.status, p.publishAt = want, nil
	if p.publishedAt == nil {
		p.publishedAt = &now
	}
	p.updatedAt = now
	if want == StatusPublished {
		p.Record(Published{
			PostID: p.id, AuthorID: p.authorID, PublicationID: p.publicationID, CategoryID: p.text.CategoryID,
			Title: p.text.Title, Slug: p.slug, Excerpt: Excerpt(p.text.Body), Tags: p.text.Tags,
			PublishedAt: *p.publishedAt, ReadingMinutes: ReadingMinutes(p.text.Body),
			Mentions: mention.Parse(p.text.Body),
		})
		return
	}
	// Unlisted: out of feeds (if it was in them) and open by link, which
	// engagement needs to know even when the post was a draft before.
	p.Record(Unpublished{PostID: p.id, Unlisted: true})
}

// Schedule publishes the post at a future time.
func (p *Post) Schedule(a Actor, at, now time.Time) error {
	if err := p.authorize(a); err != nil {
		return err
	}
	if !at.After(now) {
		return errs.Invalid("post.schedule_past", "publish time must be in the future")
	}
	if p.status.Live() {
		return errs.Conflict("post.already_published", "post is already published")
	}
	p.status, p.publishAt, p.updatedAt = StatusScheduled, &at, now
	p.Record(Scheduled{PostID: p.id, PublishAt: at})
	return nil
}

// PublishDue runs when the scheduled command arrives. A post rescheduled or
// unpublished since then is left alone. Reports whether it published.
func (p *Post) PublishDue(now time.Time) bool {
	if p.deleted || p.status != StatusScheduled || p.publishAt == nil || now.Before(*p.publishAt) {
		return false
	}
	p.publish(false, now)
	return true
}

func (p *Post) Unpublish(a Actor, now time.Time) error {
	if err := p.authorize(a); err != nil {
		return err
	}
	if p.status == StatusDraft {
		return nil
	}
	wasPublic := p.status == StatusPublished
	p.status, p.publishAt, p.updatedAt = StatusDraft, nil, now
	if wasPublic {
		p.Record(Unpublished{PostID: p.id})
	} else {
		p.recordUpdated()
	}
	return nil
}

func (p *Post) Delete(a Actor) error {
	if err := p.authorize(a); err != nil {
		return err
	}
	p.markDeleted()
	return nil
}

// Purge deletes the post because its author's account is purged.
func (p *Post) Purge() { p.markDeleted() }

func (p *Post) markDeleted() {
	if p.deleted {
		return
	}
	p.deleted = true
	p.Record(Deleted{PostID: p.id, AuthorID: p.authorID})
}

// PullRevisions hands pending revisions to the repository.
func (p *Post) PullRevisions() []Revision {
	r := p.revisions
	p.revisions = nil
	return r
}

// VisibleTo reports whether viewerID (0 = anonymous) may read the post.
func (p *Post) VisibleTo(viewerID int64) bool {
	return !p.deleted && (p.status.Live() || viewerID == p.authorID)
}

func (p *Post) ID() int64               { return p.id }
func (p *Post) AuthorID() int64         { return p.authorID }
func (p *Post) PublicationID() int64    { return p.publicationID }
func (p *Post) Slug() string            { return p.slug }
func (p *Post) Text() Text              { return p.text }
func (p *Post) Status() Status          { return p.status }
func (p *Post) PublishAt() *time.Time   { return p.publishAt }
func (p *Post) PublishedAt() *time.Time { return p.publishedAt }
func (p *Post) CreatedAt() time.Time    { return p.createdAt }
func (p *Post) UpdatedAt() time.Time    { return p.updatedAt }
func (p *Post) Deleted() bool           { return p.deleted }

type Snapshot struct {
	ID, AuthorID, PublicationID int64
	Slug                        string
	Text                        Text
	Status                      Status
	PublishAt, PublishedAt      *time.Time
	CreatedAt, UpdatedAt        time.Time
	Version                     int64
}

func Rehydrate(s Snapshot) *Post {
	p := &Post{id: s.ID, authorID: s.AuthorID, publicationID: s.PublicationID, slug: s.Slug, text: s.Text,
		status: s.Status, publishAt: s.PublishAt, publishedAt: s.PublishedAt, createdAt: s.CreatedAt, updatedAt: s.UpdatedAt}
	p.Restore(s.Version)
	return p
}

// Query filters a listing. Drafts lists the author's unpublished posts.
type Query struct {
	AuthorID, PublicationID, CategoryID int64
	LabelID                             int64
	// Search is full-text over title, subtitle and body.
	Search string
	// IDs limits the list to these posts.
	IDs []int64
	// Status other than published is for admins (set by the application).
	Status Status
	Tag    string
	Drafts bool
	Limit  int
	Cursor string
}

type TagCount struct {
	Tag   string
	Posts int64
}

type Repository interface {
	NextID(ctx context.Context) (int64, error)
	Save(ctx context.Context, posts ...*Post) error
	ByID(ctx context.Context, id int64) (*Post, error)
	BySlug(ctx context.Context, slug string) (*Post, error)
	ByIDs(ctx context.Context, ids []int64) ([]*Post, error)
	ByAuthor(ctx context.Context, authorID int64) ([]*Post, error)
	ByPublication(ctx context.Context, publicationID int64) ([]*Post, error)
	List(ctx context.Context, q Query) ([]*Post, string, error)
	Revisions(ctx context.Context, postID int64) ([]Revision, error)
	// Tags counts published posts per tag, most used first.
	Tags(ctx context.Context, limit int) ([]TagCount, error)
	// Related returns published posts sharing tags or the category with p.
	Related(ctx context.Context, p *Post, limit int) ([]*Post, error)
}

var ErrNotFound = errs.NotFound("post.not_found", "post not found")
