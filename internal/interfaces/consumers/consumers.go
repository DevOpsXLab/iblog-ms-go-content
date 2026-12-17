// Package consumers feeds Kafka messages to the content context.
package consumers

import (
	"context"
	"fmt"

	identityv1 "github.com/iBlog/iblog-ms-go-content/gen/iblog/identity/v1"

	"github.com/twmb/franz-go/pkg/kgo"

	contentv1 "github.com/iBlog/iblog-ms-go-content/gen/iblog/content/v1"
	moderationv1 "github.com/iBlog/iblog-ms-go-content/gen/iblog/moderation/v1"
	publicationv1 "github.com/iBlog/iblog-ms-go-content/gen/iblog/publication/v1"
	"github.com/iBlog/iblog-ms-go-content/internal/application"
	"github.com/iBlog/iblog-ms-go-content/internal/infrastructure/kafkax"
	"github.com/iBlog/iblog-ms-go-content/internal/infrastructure/purgeack"
	"github.com/iBlog/iblog-ms-go-content/internal/infrastructure/topics"
)

var Topics = []string{topics.IdentityUser, topics.ContentPublishCmd, topics.Publication, topics.AccountPurge, topics.Moderation}

type Handlers struct{ App *application.Service }

// Handle is idempotent per message: a due publish runs once (status check),
// detaching from a deleted publication twice changes nothing, and a second
// purge finds no posts and acks again.
func (h Handlers) Handle(ctx context.Context, rec *kgo.Record) error {
	switch kafkax.BaseTopic(rec.Topic) {
	case topics.IdentityUser:
		return emailVerified(ctx, h.App, rec)
	case topics.ContentPublishCmd:
		var m contentv1.PublishCommand
		if err := kafkax.Decode(rec, &m); err != nil {
			return err
		}
		if c := m.GetPublish(); c != nil {
			return h.App.PublishScheduled(ctx, c.GetPostId())
		}
	case topics.Publication:
		var m publicationv1.PublicationEvent
		if err := kafkax.Decode(rec, &m); err != nil {
			return err
		}
		if e := m.GetDeleted(); e != nil {
			return h.App.PublicationDeleted(ctx, e.GetPublicationId())
		}
	case topics.Moderation:
		var m moderationv1.ModerationEvent
		if err := kafkax.Decode(rec, &m); err != nil {
			return err
		}
		if e := m.GetReportResolved(); e.GetRemove() && e.GetTargetType() == moderationv1.TargetType_TARGET_TYPE_POST {
			return h.App.RemoveReported(ctx, e.GetResolvedBy(), e.GetTargetId())
		}
	case topics.AccountPurge:
		userID, ok, err := purgeack.Requested(rec, "content")
		if err != nil || !ok {
			return err
		}
		return h.App.PurgeUser(ctx, userID)
	default:
		return kafkax.Permanent(fmt.Errorf("content: unexpected topic %s", rec.Topic))
	}
	return nil
}

// emailVerified records identity's EmailVerified; other user events are
// not this service's concern. Recording twice is a no-op.
func emailVerified(ctx context.Context, app *application.Service, rec *kgo.Record) error {
	var m identityv1.UserEvent
	if err := kafkax.Decode(rec, &m); err != nil {
		return err
	}
	if e := m.GetEmailVerified(); e != nil {
		return app.EmailVerified(ctx, e.GetUserId())
	}
	return nil
}
