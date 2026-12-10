package engine

import (
	"errors"
	"strings"

	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/prompts"
	shareapi "github.com/cocofhu/grasp/internal/share/api"
	gateshare "github.com/cocofhu/grasp/internal/share/presentation"
)

// ResumeReviewExternalOpts consumes a review share link (CAS) then
// force-confirms the bound inbox review via ReactReply(force=true). Busy /
// validation failures roll back CAS so the token is not burned. abortRunning
// cancels an orphan sandbox turn before confirming (public 「中止当前回合并确认」).
func (e *Engine) ResumeReviewExternalOpts(share shareapi.ApprovalLinks, token, action string, abortRunning bool) (*ExternalResumeResult, error) {
	if e.IsHalted() {
		return nil, errServerHalting
	}
	if share == nil {
		return nil, errors.New("share service unavailable")
	}
	lookup, st, err := share.LookupByToken(e.db.Statement.Context, token)
	if err != nil || lookup == nil {
		return nil, gateshare.ErrTokenInvalid
	}
	if normalizeLookupKind(lookup) != shareapi.KindReview {
		return nil, gateshare.ErrNotReviewSession
	}
	switch st {
	case shareapi.StateExpired:
		return &ExternalResumeResult{Status: models.ExternalResumeStatusExpired, Link: &lookup.Link}, gateshare.ErrNotActive
	case shareapi.StateRevoked:
		return &ExternalResumeResult{Status: models.ExternalResumeStatusRevoked, Link: &lookup.Link}, gateshare.ErrNotActive
	case shareapi.StateUsed:
		if strings.TrimSpace(lookup.Link.UsedAction) != "" && isReviewConfirmAction(lookup.Link.UsedAction) && isReviewConfirmAction(action) {
			if !shareConfirmSettled(e, lookup.Link.RunID, lookup.Link.NodeID, lookup.Link.Iteration) {
				return &ExternalResumeResult{Status: models.ExternalResumeStatusBusy, Link: &lookup.Link}, gateshare.ErrReviewBusy
			}
			return &ExternalResumeResult{
				Status: models.ExternalResumeStatusConfirmed, Action: lookup.Link.UsedAction, AlreadyProcessed: true,
				Link: &lookup.Link,
			}, nil
		}
		return &ExternalResumeResult{
			Status: models.ExternalResumeStatusUsed, Action: lookup.Link.UsedAction,
			Conflict: lookup.Link.UsedAction != "" && !isReviewConfirmAction(action),
			Link:     &lookup.Link,
		}, gateshare.ErrActionConflict
	case shareapi.StateNone:
		return nil, gateshare.ErrTokenInvalid
	case shareapi.StateUnset, shareapi.StateActive:
	}
	if !isReviewConfirmAction(action) {
		return nil, gateshare.ErrNoStandardAction
	}
	if lookup.Node == nil || !isShareableReviewConfirmNode(lookup.Node) {
		return nil, gateshare.ErrNotReviewSession
	}

	// Check busy before CAS so a mid-stream confirm does not flicker consume/rollback.
	if !e.ReviewSessionReady(lookup.Link.RunID, lookup.Link.NodeID) {
		return &ExternalResumeResult{Status: models.ExternalResumeStatusBusy, Link: &lookup.Link}, gateshare.ErrReviewBusy
	}
	if err := e.ensureSandboxIdleForConfirm(lookup.Link.RunID, lookup.Link.NodeID, abortRunning); err != nil {
		var busy *SandboxBusyError
		if errors.As(err, &busy) {
			return &ExternalResumeResult{Status: models.ExternalResumeStatusSandboxBusy, Link: &lookup.Link}, err
		}
		return &ExternalResumeResult{Status: models.ExternalResumeStatusBusy, Link: &lookup.Link}, err
	}

	consumed, usedLink, err := share.ConsumeCAS(e.db.Statement.Context, lookup.Link.ID, "confirm")
	if err != nil {
		return nil, err
	}
	if !consumed {
		if usedLink != nil && isReviewConfirmAction(usedLink.UsedAction) {
			if !shareConfirmSettled(e, lookup.Link.RunID, lookup.Link.NodeID, lookup.Link.Iteration) {
				return &ExternalResumeResult{Status: models.ExternalResumeStatusBusy, Link: usedLink}, gateshare.ErrReviewBusy
			}
			return &ExternalResumeResult{
				Status: models.ExternalResumeStatusConfirmed, Action: usedLink.UsedAction, AlreadyProcessed: true,
				Link: usedLink,
			}, nil
		}
		return &ExternalResumeResult{
			Status: models.ExternalResumeStatusUsed, Action: usedLinkAction(usedLink), Conflict: true,
			Link: usedLink,
		}, gateshare.ErrActionConflict
	}

	if !e.ReviewSessionReady(lookup.Link.RunID, lookup.Link.NodeID) {
		_ = share.RollbackConsume(e.db.Statement.Context, usedLink.ID)
		return &ExternalResumeResult{Status: models.ExternalResumeStatusBusy, Link: usedLink}, gateshare.ErrReviewBusy
	}

	confirm := prompts.Text(e.nodeLanguageOf(lookup.Link.RunID, lookup.Link.NodeID), prompts.EngineConfirmAndContinue, nil)
	err = e.ReactConfirmAs("", lookup.Link.RunID, lookup.Link.NodeID, confirm, nil, nil, abortRunning)
	return e.finishExternalReview(share, lookup, usedLink, err)
}

func (e *Engine) finishExternalReview(share shareapi.ApprovalLinks, lookup *shareapi.Lookup, usedLink *shareapi.Link, err error) (*ExternalResumeResult, error) {
	if err != nil {
		_ = share.RollbackConsume(e.db.Statement.Context, usedLink.ID)
		if errors.Is(err, ErrSandboxBusy) {
			return &ExternalResumeResult{Status: models.ExternalResumeStatusSandboxBusy, Link: usedLink}, err
		}
		if isReviewBusyError(err) || !e.ReviewSessionReady(lookup.Link.RunID, lookup.Link.NodeID) {
			return &ExternalResumeResult{Status: models.ExternalResumeStatusBusy, Link: usedLink}, gateshare.ErrReviewBusy
		}
		if stillWaitingHuman(e, lookup.Link.RunID, lookup.Link.NodeID, lookup.Link.Iteration) {
			return &ExternalResumeResult{Status: models.ExternalResumeStatusValidationFailed, Link: usedLink}, gateshare.ErrReviewValidation
		}
		if errors.Is(err, ErrReactAlreadyDone) {
			if !shareConfirmSettled(e, lookup.Link.RunID, lookup.Link.NodeID, lookup.Link.Iteration) {
				return &ExternalResumeResult{Status: models.ExternalResumeStatusBusy, Link: usedLink}, gateshare.ErrReviewBusy
			}
			return &ExternalResumeResult{
				Status: models.ExternalResumeStatusConfirmed, Action: "confirm", AlreadyProcessed: true, Link: usedLink,
			}, nil
		}
		return nil, err
	}
	if !shareConfirmSettled(e, lookup.Link.RunID, lookup.Link.NodeID, lookup.Link.Iteration) {
		_ = share.RollbackConsume(e.db.Statement.Context, usedLink.ID)
		return &ExternalResumeResult{Status: models.ExternalResumeStatusValidationFailed, Link: usedLink}, gateshare.ErrReviewValidation
	}
	return &ExternalResumeResult{Status: models.ExternalResumeStatusConfirmed, Action: "confirm", Link: usedLink}, nil
}

// isShareableReviewConfirmNode allows review-enabled and clarify Agents.
// Must not flip isReviewNode (that would skip Agent wrap-up).
func isShareableReviewConfirmNode(node *models.Node) bool {
	if node == nil {
		return false
	}
	return node.Caps.Clarify() || isReviewNode(node)
}

// shareConfirmSettled is the only success condition for burning a review share
// link: the bound conversation must be Done and the node must have left waiting_human.
func shareConfirmSettled(e *Engine, runID, nodeID string, iteration int) bool {
	if stillWaitingHuman(e, runID, nodeID, iteration) {
		return false
	}
	var conv models.ReactConversation
	if err := e.db.Where("run_id = ? AND node_id = ?", runID, nodeID).
		Order("iteration desc, id desc").First(&conv).Error; err != nil {
		return false
	}
	return conv.Done
}

func normalizeLookupKind(lookup *shareapi.Lookup) shareapi.LinkKind {
	if lookup == nil {
		return shareapi.KindHumanGate
	}
	if strings.TrimSpace(string(lookup.Kind)) != "" {
		return lookup.Kind
	}
	if shareapi.LinkKind(strings.TrimSpace(string(lookup.Link.Kind))) == shareapi.KindReview {
		return shareapi.KindReview
	}
	return shareapi.KindHumanGate
}

func isReviewConfirmAction(action string) bool {
	a := strings.ToLower(strings.TrimSpace(action))
	return a == string(models.GateActionKeywordConfirm) || a == string(models.GateActionKeywordPass)
}

func isReviewBusyError(err error) bool {
	return errors.Is(err, ErrReviewBusy) || errors.Is(err, ErrClarifyBusy)
}

func stillWaitingHuman(e *Engine, runID, nodeID string, iteration int) bool {
	var sr models.StateRun
	if err := e.db.Where("run_id = ? AND node_id = ? AND iteration = ?", runID, nodeID, iteration).
		Order("id desc").First(&sr).Error; err != nil {
		return false
	}
	return sr.Status == models.NodeRunStatusWaitingHuman
}
