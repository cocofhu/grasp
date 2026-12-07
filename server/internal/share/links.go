package share

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/cocofhu/grasp/internal/apperr"
	"github.com/cocofhu/grasp/internal/share/api"
	links "github.com/cocofhu/grasp/internal/share/internal/links"
	"github.com/cocofhu/grasp/internal/share/internal/store"
)

type managedLinks struct {
	status     func(runID, nodeID string) (links.InboxShareStatus, error)
	create     func(runID, nodeID, ttlTier, permissionPreset, createdBy, origin string) (*links.CreateResult, error)
	regenerate func(runID, nodeID, createdBy, origin string) (*links.CreateResult, error)
	revoke     func(runID, nodeID, actor string) error
}

type linkAPI struct {
	service *links.Service
}

// newLinkAPI keeps the statement context established by the service for link operations.
func newLinkAPI(service *links.Service) *api.Links {
	operations := linkAPI{service: service}
	return &api.Links{
		Gate: managedLinks{
			status: service.Status, create: service.Create,
			regenerate: service.Regenerate, revoke: service.Revoke,
		},
		Review: managedLinks{
			status: service.StatusReview, create: service.CreateReview,
			regenerate: service.RegenerateReview, revoke: service.RevokeReview,
		},
		Approval: operations, AppPreviews: operations,
		Revocations: operations, Inbox: operations,
	}
}

func (m managedLinks) Status(_ context.Context, runID, nodeID string) (api.Status, error) {
	status, err := m.status(runID, nodeID)
	return statusDTO(status), wrapLinkError(err)
}

func (m managedLinks) Create(_ context.Context, runID, nodeID, ttlTier, permissionPreset, createdBy, origin string) (*api.CreatedLink, error) {
	link, err := m.create(runID, nodeID, ttlTier, permissionPreset, createdBy, origin)
	return createdLinkDTO(link), wrapLinkError(err)
}

func (m managedLinks) Regenerate(_ context.Context, runID, nodeID, createdBy, origin string) (*api.CreatedLink, error) {
	link, err := m.regenerate(runID, nodeID, createdBy, origin)
	return createdLinkDTO(link), wrapLinkError(err)
}

func (m managedLinks) Revoke(_ context.Context, runID, nodeID, actor string) error {
	return wrapLinkError(m.revoke(runID, nodeID, actor))
}

func (a linkAPI) LookupByToken(_ context.Context, token string) (*api.Lookup, api.LinkState, error) {
	result, state, err := a.service.LookupByToken(token)
	return lookupDTO(result), api.LinkState(state), wrapLinkError(err)
}

func (a linkAPI) LoadLinkByTokenHash(_ context.Context, hash string) (*api.Link, error) {
	link, err := a.service.LoadLinkByTokenHash(hash)
	return linkDTO(link), wrapLinkError(err)
}

func (a linkAPI) ConsumeCAS(_ context.Context, linkID, action string) (bool, *api.Link, error) {
	consumed, link, err := a.service.ConsumeCAS(linkID, action)
	return consumed, linkDTO(link), wrapLinkError(err)
}

func (a linkAPI) RollbackConsume(_ context.Context, linkID string) error {
	return wrapLinkError(a.service.RollbackConsume(linkID))
}

func (a linkAPI) RecordUsedLane(_ context.Context, linkID, lane string) {
	a.service.RecordUsedLane(linkID, lane)
}

func (a linkAPI) RecordUseAudit(_ context.Context, runID, nodeID, action, externalName, maskedIP, uaSummary string,
	createdAt, expiresAt time.Time, revokedAt, usedAt *time.Time) {
	a.service.RecordUseAudit(runID, nodeID, action, externalName, maskedIP, uaSummary, createdAt, expiresAt, revokedAt, usedAt)
}

func (a linkAPI) CreateAppPreview(_ context.Context, runID, nodeID string, sandboxID uint, port, iteration int, mode, owner, origin string) (*api.CreatedLink, error) {
	link, err := a.service.CreateAppPreview(runID, nodeID, sandboxID, port, iteration, mode, owner, origin)
	return createdLinkDTO(link), wrapLinkError(err)
}

func (a linkAPI) RevokeAppPreview(_ context.Context, runID, nodeID string, sandboxID uint, port int, mode string) error {
	return wrapLinkError(a.service.RevokeAppPreview(runID, nodeID, sandboxID, port, mode))
}

func (a linkAPI) LookupAppPreview(_ context.Context, token string) (*api.Link, bool) {
	link, ok := a.service.LookupAppPreview(token)
	return linkDTO(link), ok
}

func (a linkAPI) LookupAppPreviewByHash(_ context.Context, hash string) (*api.Link, bool) {
	link, ok := a.service.LookupAppPreviewByHash(hash)
	return linkDTO(link), ok
}

func (a linkAPI) RevokeUnusedForRun(_ context.Context, runID string) {
	a.service.RevokeUnusedForRun(runID)
}

func (a linkAPI) RevokeUnusedForGate(_ context.Context, runID, nodeID string, iteration int) {
	a.service.RevokeUnusedForGate(runID, nodeID, iteration)
}

func (a linkAPI) RevokeUnusedForNode(_ context.Context, runID, nodeID string) {
	a.service.RevokeUnusedForNode(runID, nodeID)
}

func (a linkAPI) InboxStatuses(_ context.Context, keys []api.InboxKey, targets []api.InboxTarget) []api.Status {
	linkKeys := make([]links.InboxKey, len(keys))
	for i, key := range keys {
		linkKeys[i] = links.InboxKey(key)
	}
	linkTargets := make([]links.InboxTarget, len(targets))
	for i, target := range targets {
		linkTargets[i] = links.InboxTarget{
			Key: links.InboxKey(target.Key), Review: target.Review, Done: target.Done, Actions: target.Actions,
		}
	}
	statuses := a.service.InboxStatuses(linkKeys, linkTargets)
	if statuses == nil {
		return nil
	}
	results := make([]api.Status, len(statuses))
	for i, status := range statuses {
		results[i] = statusDTO(status)
	}
	return results
}

func linkDTO(link *store.GateShareLink) *api.Link {
	if link == nil {
		return nil
	}
	return &api.Link{
		ID:               link.ID,
		TokenHash:        link.TokenHash,
		Kind:             api.LinkKind(link.Kind),
		RunID:            link.RunID,
		NodeID:           link.NodeID,
		Iteration:        link.Iteration,
		GateID:           link.GateID,
		PreviewPort:      link.PreviewPort,
		PreviewSandboxID: link.PreviewSandboxID,
		PreviewChatMode:  link.PreviewChatMode,
		CreatedBy:        link.CreatedBy,
		TTLTier:          link.TTLTier,
		PermissionPreset: link.PermissionPreset,
		ExpiresAt:        link.ExpiresAt,
		RevokedAt:        link.RevokedAt,
		UsedAt:           link.UsedAt,
		UsedAction:       link.UsedAction,
		UsedLane:         link.UsedLane,
		CreatedAt:        link.CreatedAt,
	}
}

func lookupDTO(result *links.LookupResult) *api.Lookup {
	if result == nil {
		return nil
	}
	return &api.Lookup{
		Link: *linkDTO(&result.Link),
		Kind: api.LinkKind(result.Kind),
		Gate: result.Gate,
		Run:  result.Run,
		Node: result.Node,
	}
}

func statusDTO(status links.InboxShareStatus) api.Status {
	return api.Status{
		State:            api.LinkState(status.State),
		TTLTier:          status.TTLTier,
		PermissionPreset: status.PermissionPreset,
		ExpiresAt:        status.ExpiresAt,
		RemainingSec:     status.RemainingSec,
		UsedAt:           status.UsedAt,
		RevokedAt:        status.RevokedAt,
		CanCreate:        status.CanCreate,
		CanManage:        status.CanManage,
		HasPass:          status.HasPass,
		HasFail:          status.HasFail,
	}
}

func createdLinkDTO(link *links.CreateResult) *api.CreatedLink {
	if link == nil {
		return nil
	}
	return &api.CreatedLink{
		ID:               link.ID,
		URL:              link.URL,
		TTLTier:          link.TTLTier,
		PermissionPreset: link.PermissionPreset,
		ExpiresAt:        link.ExpiresAt,
		State:            api.LinkState(link.State),
	}
}

func wrapLinkError(err error) error {
	var coded *apperr.Error
	if err == nil || errors.As(err, &coded) {
		return err
	}
	var status int
	var code apperr.Code
	switch {
	case errors.Is(err, links.ErrNoStandardAction):
		status, code = http.StatusBadRequest, apperr.NoStandardAction
	case errors.Is(err, links.ErrNotHumanGate):
		status, code = http.StatusBadRequest, apperr.NotHumanGate
	case errors.Is(err, links.ErrGateNotPending):
		status, code = http.StatusNotFound, apperr.GateNotPending
	case errors.Is(err, links.ErrRunEnded):
		status, code = http.StatusConflict, apperr.RunEnded
	case errors.Is(err, links.ErrUsedReadonly):
		status, code = http.StatusConflict, apperr.UsedReadonly
	case errors.Is(err, links.ErrInvalidTTL):
		status, code = http.StatusBadRequest, apperr.InvalidTTL
	case errors.Is(err, links.ErrInvalidPermissionPreset):
		status, code = http.StatusBadRequest, apperr.InvalidPermissionPreset
	case errors.Is(err, links.ErrNotActive):
		status, code = http.StatusConflict, apperr.ShareNotActive
	case errors.Is(err, links.ErrNotFound), errors.Is(err, links.ErrTokenInvalid):
		status, code = http.StatusNotFound, apperr.ShareNotFound
	case errors.Is(err, links.ErrNotReviewSession):
		status, code = http.StatusBadRequest, apperr.NotReviewSession
	case errors.Is(err, links.ErrReviewNotPending):
		status, code = http.StatusNotFound, apperr.ReviewNotPending
	default:
		return err
	}
	return apperr.Wrap(err, status, code, err.Error(), nil)
}
