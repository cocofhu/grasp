// Package artifact publishes file access for references and conversation delivery.
package artifact

import (
	"context"
	_ "embed"
	"errors"
	"fmt"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/cocofhu/grasp/kernel/registry"
	"github.com/cocofhu/grasp/plugins/artifact/internal/app"
	"github.com/cocofhu/grasp/plugins/artifact/internal/delivery"
	conversationapi "github.com/cocofhu/grasp/plugins/conversation/records/api"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/attachments"
)

//go:embed assets/artifact-upload
var artifactUploadScript string

type Inputs struct {
	DB               *gorm.DB
	MaxFileBytes     int64                                           `cap:"storage.max-file-bytes"`
	ArtifactPins     conversationapi.ArtifactPins                    `cap:"conversation.artifact-pins"`
	ArtifactSessions func(context.Context, string) clause.Expression `cap:"conversation.artifact-sessions"`
	LockSession      func(context.Context, string) error             `cap:"conversation.lock-session"`
}

type Outputs struct {
	Service    attachments.Service `cap:"artifact.service"`
	References attachments.ReferenceAccess
	Provider   *attachments.Capabilities
}

func Register(_ registry.Env, in Inputs) (Outputs, error) {
	m, err := New(in)
	if err != nil {
		return Outputs{}, err
	}
	service := m.API()
	out := Outputs{
		Service:    service,
		References: referenceAccess{ReferenceReader: m.Store, Files: service},
		Provider: &attachments.Capabilities{
			BindWorkspace: BindWorkspace, UploadScript: artifactUploadScript,
			Service: service, Reads: ConversationReads(in.DB), Delivery: func(options attachments.DeliveryOptions) attachments.Delivery {
				return m.Store.NewDelivery(options, delivery.Commit)
			},
		},
	}
	return out, nil
}

func ConversationReads(db *gorm.DB) attachments.ConversationReads { return app.NewReads(db) }

type referenceAccess struct {
	attachments.ReferenceReader
	attachments.Files
}

func (r referenceAccess) ArtifactReferenceRecord(ctx context.Context, userID, id string) (attachments.Artifact, error) {
	record, err := r.ReferenceReader.ArtifactReferenceRecord(ctx, userID, id)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		err = fmt.Errorf("%w: %w", attachments.ErrReferenceNotFound, err)
	}
	return record, err
}
