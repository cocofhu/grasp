package services

import (
	"cmp"
	"context"
	"errors"
	"net/http"
	"strconv"

	"github.com/cocofhu/grasp/internal/apperr"
	"github.com/cocofhu/grasp/internal/artifact"
	"github.com/cocofhu/grasp/internal/artifact/api"
	"github.com/cocofhu/grasp/internal/models"
	"gorm.io/gorm"
)

type artifactReferenceItem struct {
	Kind     models.ReferenceKind `json:"kind"`
	Target   string               `json:"target"`
	Title    string               `json:"title"`
	FileKind models.ArtifactKind  `json:"fileKind"`
	Source   string               `json:"source,omitempty"`
}

func (s *SoloService) searchArtifactReferences(ctx context.Context, q ReferenceSearchQuery) (ReferenceSearchResult, error) {
	page, err := artifact.ReferenceReads(s.db).SearchArtifactReferences(ctx, q.Query, q.Page)
	if err != nil {
		return ReferenceSearchResult{}, err
	}
	items := make([]artifactReferenceItem, 0, len(page.Items))
	for _, a := range page.Items {
		items = append(items, artifactReferenceItem{Kind: models.ReferenceKindArtifact, Target: a.ID, Title: a.Name, FileKind: models.ArtifactKind(a.Kind),
			Source: cmp.Or(a.RunTitle, a.WorkflowName, a.RunID)})
	}
	return ReferenceSearchResult{Lane: "artifact", Items: items, Total: &page.Total, NextPage: page.NextPage, Source: string(referenceSearchSourceSearch)}, nil
}

func (s *SoloService) artifactReferenceRecord(ctx context.Context, id string) (api.Artifact, error) {
	return artifact.ReferenceReads(s.db).ArtifactReferenceRecord(ctx, id)
}

// prepareArtifactReference pins the requested revision, or the current one
// when revision is 0.
func (s *SoloService) prepareArtifactReference(ctx context.Context, id string, revision int) (models.MessageReference, error) {
	if revision < 0 {
		return models.MessageReference{}, soloErrParams(http.StatusBadRequest, apperr.ReferenceRevisionInvalid,
			"invalid artifact revision %d", map[string]any{"revision": revision}, revision)
	}
	a, err := s.artifactReferenceRecord(ctx, id)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return models.MessageReference{}, soloErr(http.StatusNotFound, apperr.ReferenceArtifactNotFound, "referenced artifact not found")
	}
	if err != nil {
		return models.MessageReference{}, err
	}
	current := max(a.Revision, 1)
	if revision > 0 && revision != current {
		exists, err := artifact.ReferenceReads(s.db).HasArtifactRevision(ctx, a.ID, revision)
		if err != nil {
			return models.MessageReference{}, err
		}
		if !exists {
			return models.MessageReference{}, soloErrParams(http.StatusNotFound, apperr.ReferenceRevisionNotFound,
				"referenced artifact revision v%d not found", map[string]any{"revision": revision}, revision)
		}
		current = revision
	}
	return models.MessageReference{Kind: models.ReferenceKindArtifact, Target: a.ID, Title: a.Name, Anchor: strconv.Itoa(current)}, nil
}
