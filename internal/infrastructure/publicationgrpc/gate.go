// Package publicationgrpc asks the publication service about membership.
package publicationgrpc

import (
	"context"

	publicationv1 "github.com/iBlog/iblog-ms-go-content/gen/iblog/publication/v1"
	"github.com/iBlog/iblog-ms-go-content/internal/application"
)

type Gate struct {
	Client publicationv1.PublicationServiceClient
}

var _ application.PublicationGate = Gate{}

func (g Gate) Role(ctx context.Context, publicationID, userID int64) (string, error) {
	r, err := g.Client.CanPublish(ctx, &publicationv1.CanPublishRequest{PublicationId: publicationID, UserId: userID})
	if err != nil {
		return "", err
	}
	if !r.GetAllowed() {
		return "", nil
	}
	switch r.GetRole() {
	case publicationv1.MemberRole_MEMBER_ROLE_OWNER:
		return "owner", nil
	case publicationv1.MemberRole_MEMBER_ROLE_EDITOR:
		return "editor", nil
	default:
		return "writer", nil
	}
}
