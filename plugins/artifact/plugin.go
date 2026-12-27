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
	"github.com/cocofhu/grasp/plugins/artifact/httpapi"
	"github.com/cocofhu/grasp/plugins/artifact/internal/app"
	"github.com/cocofhu/grasp/plugins/artifact/internal/delivery"
	conversationapi "github.com/cocofhu/grasp/plugins/conversation/records/api"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/attachments"
)

//go:embed assets/artifact-upload
var artifactUploadScript string

// Project resolves the live conversation and sandbox for each file operation.
type Project interface {
	RequireTool(context.Context, string, string, string) error
	ActiveWorkspace(context.Context, string) (attachments.Workspace, bool)
	CurrentConversationTurn(context.Context, string) (attachments.Turn, error)
	NotifySession(string)
}

type Inputs struct {
	Project          Project `cap:"agent-loop.project"`
	Replies          conversationapi.FileDeliveryReplies
	DB               *gorm.DB
	MaxFileBytes     int64                                           `cap:"storage.max-file-bytes"`
	ArtifactPins     conversationapi.ArtifactPins                    `cap:"conversation.artifact-pins"`
	ArtifactSessions func(context.Context, string) clause.Expression `cap:"conversation.artifact-sessions"`
	LockSession      func(context.Context, string) error             `cap:"conversation.lock-session"`
}

type Outputs struct {
	Service    attachments.Service  `cap:"artifact.service"`
	Delivery   attachments.Delivery `cap:"artifact.delivery"`
	Downloads  httpapi.Downloads    `cap:"artifact.downloads"`
	References attachments.ReferenceAccess
	Provider   *attachments.Capabilities
}

func Register(_ registry.Env, in Inputs) (Outputs, error) {
	m, err := New(in)
	if err != nil {
		return Outputs{}, err
	}
	if registry.IsNil(in.Project) || registry.IsNil(in.Replies) {
		return Outputs{}, errors.New("artifact requires a project and a reply writer")
	}
	service := m.API()
	files := m.Store.NewDelivery(attachments.DeliveryOptions{
		Open: BindWorkspace(in.Project.ActiveWorkspace), Replies: in.Replies,
		CurrentTurn: in.Project.CurrentConversationTurn, NotifySession: in.Project.NotifySession,
	}, delivery.Commit)
	out := Outputs{
		Service:    service,
		Delivery:   files,
		Downloads:  httpapi.Downloads{Files: service},
		References: referenceAccess{ReferenceReader: m.Store, Files: service},
		Provider: &attachments.Capabilities{
			UploadScript: artifactUploadScript, Reads: ConversationReads(in.DB),
			Service: service, Delivery: files,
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
