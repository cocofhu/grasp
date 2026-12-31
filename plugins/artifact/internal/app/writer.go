package app

import (
	"context"
	"errors"
	"net/http"
	"strings"

	"gorm.io/gorm"

	apperr "github.com/cocofhu/grasp/kernel/errors"
	artifactapi "github.com/cocofhu/grasp/plugins/artifact/api"
	artifactcodes "github.com/cocofhu/grasp/plugins/artifact/api/errcodes"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/attachments"
	"github.com/cocofhu/grasp/plugins/storage/database"
)

type editProject interface {
	ArtifactWriteScope(context.Context, string, string) (attachments.Turn, error)
	ArtifactChanged(string, string, int)
}

type versionWriter struct {
	store   *ArtifactService
	project editProject
}

type writeBase struct {
	id       string
	revision int
}

func (s *ArtifactService) NewWriter(project editProject) artifactapi.Writer {
	return versionWriter{s, project}
}

func revisionConflict() error {
	return apperr.New(http.StatusConflict, artifactcodes.ArtifactRevisionConflict, "artifact revision changed", nil)
}

func (w versionWriter) Write(ctx context.Context, id, actor string, in artifactapi.Change) (attachments.ArtifactAttachment, error) {
	if strings.TrimSpace(actor) == "" {
		return attachments.ArtifactAttachment{}, apperr.New(http.StatusForbidden, apperr.AccessDenied, "missing actor", nil)
	}
	return w.save(ctx, id, actor, in)
}

func (w versionWriter) WriteTurn(ctx context.Context, id string, in artifactapi.Change) (attachments.ArtifactAttachment, error) {
	return w.save(ctx, id, "", in)
}

func (w versionWriter) save(ctx context.Context, id, actor string, in artifactapi.Change) (attachments.ArtifactAttachment, error) {
	var empty attachments.ArtifactAttachment
	if database.InTransaction(ctx) {
		return empty, errors.New("artifact writer must own its transaction")
	}
	if id == "" || in.Body == nil || in.BaseRevision == nil || *in.BaseRevision < 0 || (*in.BaseRevision == 0) != (in.ArtifactID == "") {
		return empty, apperr.New(http.StatusBadRequest, apperr.InvalidRequestBody, "invalid artifact write", nil)
	}
	base := writeBase{in.ArtifactID, *in.BaseRevision}
	scope, err := w.project.ArtifactWriteScope(ctx, id, actor)
	if err != nil {
		return empty, err
	}
	if scope.SessionID != id || (actor == "" && scope.TurnID == "") {
		return empty, apperr.New(http.StatusForbidden, apperr.AccessDenied, "invalid artifact scope", nil)
	}
	// Stage a bounded stream without holding the session lock. Recheck the
	// original permission and turn before comparing the locked head.
	file, err := w.store.prepare(fileTurn(ctx, scope), id, in.Name, in.Body)
	if err != nil {
		return empty, err
	}
	err = w.store.db.For(ctx).WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := w.store.lockArtifactNamespace(ctx, tx, id); err != nil {
			return err
		}
		current, err := w.project.ArtifactWriteScope(database.WithTx(ctx, tx), id, actor)
		if err != nil {
			return err
		}
		if current != scope {
			return apperr.New(http.StatusForbidden, apperr.AccessDenied, "artifact scope changed", nil)
		}
		return file.publish(ctx, tx, &base)
	})
	if err != nil {
		return empty, err
	}
	if file.Revision != base.revision {
		w.project.ArtifactChanged(id, file.ID, file.Revision)
	}
	return attachmentOf(file.Artifact), nil
}
