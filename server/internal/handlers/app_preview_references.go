package handlers

import (
	"context"
	"net/http"

	sandboxapi "github.com/cocofhu/grasp/internal/sandbox/api"

	"github.com/cocofhu/grasp/internal/apperr"
	"github.com/cocofhu/grasp/internal/models"
	refapi "github.com/cocofhu/grasp/internal/reference/api"
	"github.com/cocofhu/grasp/internal/services"
	shareapi "github.com/cocofhu/grasp/internal/share/api"
	gateshare "github.com/cocofhu/grasp/internal/share/presentation"
	"github.com/gin-gonic/gin"
)

func (h *Handlers) appPreviewReferenceScope(link *shareapi.Link, sb sandboxapi.PreviewBinding) (refapi.Scope, bool) {
	if h.Solo == nil {
		return refapi.Scope{}, false
	}
	if sb.Solo {
		row, err := h.Solo.Require(sb.ThreadID, link.CreatedBy)
		if err != nil {
			return refapi.Scope{}, false
		}
		return refapi.Scope{SessionID: row.ID, UserID: row.UserID, Repos: row.Repos}, true
	}
	scope, ok := h.runReferenceScope("", link.RunID, link.NodeID)
	if ok {
		scope.AgentName = ""
	}
	return scope, ok
}

func (h *Handlers) PublicAppPreviewReferences(c *gin.Context) {
	if !h.publicRateLimit(c, gateshare.RateBucketPreview) {
		return
	}
	link, sb := h.publicAppShare(c)
	if link == nil {
		return
	}
	q := referenceQuery(c)
	scope, ok := h.appPreviewReferenceScope(link, sb)
	if !ok || q.Lane != models.ReferenceSearchLaneGitHub {
		writeError(c, apperr.New(http.StatusBadRequest, apperr.ReferenceScopeUnavailable, "reference scope unavailable", nil))
		return
	}
	res, err := h.Solo.SearchScopedReferences(c.Request.Context(), scope, q)
	if err != nil {
		writePublicServiceError(c, http.StatusInternalServerError, err)
		return
	}
	c.JSON(http.StatusOK, res)
}

func (h *Handlers) prepareAppPreviewReferences(ctx context.Context, link *shareapi.Link, sb sandboxapi.PreviewBinding, inputs []services.ReferenceInput) ([]models.MessageReference, error) {
	if len(inputs) == 0 {
		return nil, nil
	}
	scope, ok := h.appPreviewReferenceScope(link, sb)
	if !ok {
		return nil, apperr.New(http.StatusBadRequest, apperr.ReferenceScopeUnavailable, "reference scope unavailable", nil)
	}
	for _, input := range inputs {
		if models.ReferenceKind(input.Kind) != models.ReferenceKindGitHubIssue && models.ReferenceKind(input.Kind) != models.ReferenceKindGitHubPR {
			return nil, apperr.New(http.StatusBadRequest, apperr.PreviewReferenceKindInvalid, "preview shares can reference public GitHub issues and pull requests", nil)
		}
	}
	refs, err := h.Solo.PrepareScopedReferences(ctx, scope, inputs)
	if err != nil {
		return nil, err
	}
	for _, ref := range refs {
		if ref.Access != models.ReferenceAccessOK {
			return nil, apperr.New(http.StatusBadRequest, apperr.PreviewReferencePrivate, "GitHub reference is not publicly accessible", nil)
		}
	}
	return refs, nil
}
