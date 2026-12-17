package postgres

import (
	"context"
	"strconv"

	"google.golang.org/protobuf/types/known/timestamppb"

	contentv1 "github.com/iBlog/iblog-ms-go-content/gen/iblog/content/v1"
	"github.com/iBlog/iblog-ms-go-content/internal/domain/post"
	"github.com/iBlog/iblog-ms-go-content/internal/domain/shared/ddd"
	"github.com/iBlog/iblog-ms-go-content/internal/infrastructure/msg"
	"github.com/iBlog/iblog-ms-go-content/internal/infrastructure/outbox"
	"github.com/iBlog/iblog-ms-go-content/internal/infrastructure/topics"
)

const service = "content"

// StatusToProto maps the domain status to the contract enum.
func StatusToProto(s post.Status) contentv1.PostStatus {
	switch s {
	case post.StatusDraft:
		return contentv1.PostStatus_POST_STATUS_DRAFT
	case post.StatusScheduled:
		return contentv1.PostStatus_POST_STATUS_SCHEDULED
	case post.StatusPublished:
		return contentv1.PostStatus_POST_STATUS_PUBLISHED
	case post.StatusUnlisted:
		return contentv1.PostStatus_POST_STATUS_UNLISTED
	}
	return contentv1.PostStatus_POST_STATUS_UNSPECIFIED
}

// StatusFromProto is the reverse ("" when unspecified).
func StatusFromProto(s contentv1.PostStatus) post.Status {
	for _, st := range []post.Status{post.StatusDraft, post.StatusScheduled, post.StatusPublished, post.StatusUnlisted} {
		if StatusToProto(st) == s {
			return st
		}
	}
	return ""
}

func toOutbox(ctx context.Context, p *post.Post, firstVersion int64, events []ddd.Event) []outbox.Message {
	key := strconv.FormatInt(p.ID(), 10)
	tp := msg.TraceParent(ctx)
	out := make([]outbox.Message, 0, len(events))
	for i, e := range events {
		ev := &contentv1.PostEvent{Meta: msg.EventMeta(ctx, service, e.EventName(), p.ID(), firstVersion+int64(i))}
		switch e := e.(type) {
		case post.Created:
			ev.Event = &contentv1.PostEvent_Created{Created: &contentv1.PostCreated{
				PostId: e.PostID, AuthorId: e.AuthorID, PublicationId: p.PublicationID(), Title: e.Title, Slug: e.Slug, Status: StatusToProto(e.Status)}}
		case post.Updated:
			ev.Event = &contentv1.PostEvent_Updated{Updated: &contentv1.PostUpdated{
				PostId: e.PostID, Title: e.Title, Slug: e.Slug, Excerpt: e.Excerpt, Tags: e.Tags, CategoryId: e.CategoryID,
				Mentions: e.Mentions, AuthorId: e.AuthorID}}
		case post.Scheduled:
			ev.Event = &contentv1.PostEvent_Scheduled{Scheduled: &contentv1.PostScheduled{PostId: e.PostID, PublishAt: timestamppb.New(e.PublishAt)}}
			// The outbox holds the publish command until the scheduled time.
			out = append(out, outbox.Message{
				Topic: topics.ContentPublishCmd, Key: key, Type: "content.publish.scheduled", TraceParent: tp, AvailableAt: e.PublishAt,
				Payload: &contentv1.PublishCommand{
					Meta:    msg.CommandMeta(ctx, service, "content.publish.scheduled", key),
					Command: &contentv1.PublishCommand_Publish{Publish: &contentv1.PublishScheduled{PostId: e.PostID}},
				},
			})
		case post.Published:
			ev.Event = &contentv1.PostEvent_Published{Published: &contentv1.PostPublished{
				PostId: e.PostID, AuthorId: e.AuthorID, PublicationId: e.PublicationID, Title: e.Title, Slug: e.Slug,
				Excerpt: e.Excerpt, Tags: e.Tags, CategoryId: e.CategoryID, PublishedAt: timestamppb.New(e.PublishedAt),
				ReadingMinutes: int32(e.ReadingMinutes), Mentions: e.Mentions}}
		case post.Unpublished:
			ev.Event = &contentv1.PostEvent_Unpublished{Unpublished: &contentv1.PostUnpublished{PostId: e.PostID, Unlisted: e.Unlisted}}
		case post.Deleted:
			ev.Event = &contentv1.PostEvent_Deleted{Deleted: &contentv1.PostDeleted{PostId: e.PostID, AuthorId: e.AuthorID}}
		}
		out = append(out, outbox.Message{Topic: topics.ContentPost, Key: key, Type: e.EventName(), Payload: ev, TraceParent: tp})
	}
	return out
}
