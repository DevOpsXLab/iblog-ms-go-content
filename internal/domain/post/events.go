package post

import "time"

type Created struct {
	PostID, AuthorID, PublicationID int64
	Title, Slug                     string
	Status                          Status
}

type Updated struct {
	PostID, AuthorID, CategoryID int64
	Title, Slug                  string
	Excerpt                      string
	Tags                         []string
	// Mentions are usernames newly @mentioned in a published post.
	Mentions []string
}

type Scheduled struct {
	PostID    int64
	PublishAt time.Time
}

// Published is raised when a post becomes visible in feeds.
type Published struct {
	PostID, AuthorID, PublicationID, CategoryID int64
	Title, Slug, Excerpt                        string
	Tags                                        []string
	PublishedAt                                 time.Time
	ReadingMinutes                              int
	Mentions                                    []string
}

// Unpublished is raised when a post leaves feeds (back to draft or unlisted).
// Unpublished: the post left feeds. Unlisted posts stay readable by link.
type Unpublished struct {
	PostID   int64
	Unlisted bool
}

type Deleted struct{ PostID, AuthorID int64 }

func (Created) EventName() string     { return "content.post.created" }
func (Updated) EventName() string     { return "content.post.updated" }
func (Scheduled) EventName() string   { return "content.post.scheduled" }
func (Published) EventName() string   { return "content.post.published" }
func (Unpublished) EventName() string { return "content.post.unpublished" }
func (Deleted) EventName() string     { return "content.post.deleted" }
