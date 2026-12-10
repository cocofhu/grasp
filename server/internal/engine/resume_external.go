package engine

import (
	"errors"
	"strings"

	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/run/sharefacts"
	shareapi "github.com/cocofhu/grasp/internal/share/api"
	gateshare "github.com/cocofhu/grasp/internal/share/presentation"
)

// ExternalResumeResult is returned after an external share-link decision.
type ExternalResumeResult struct {
	Status           models.ExternalResumeStatus
	Action           string
	AlreadyProcessed bool
	Conflict         bool
	Link             *shareapi.Link
	Gate             sharefacts.Gate
}

// ResumeGateExternal consumes a share link (CAS) then resumes the bound human_gate.
// External confirm and reject both require non-empty name + comment (audit).
func (e *Engine) ResumeGateExternal(share shareapi.ApprovalLinks, token, action, comment, externalName string) (*ExternalResumeResult, error) {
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
	switch st {
	case shareapi.StateExpired:
		return &ExternalResumeResult{Status: models.ExternalResumeStatusExpired, Link: &lookup.Link, Gate: lookup.Gate}, gateshare.ErrNotActive
	case shareapi.StateRevoked:
		return &ExternalResumeResult{Status: models.ExternalResumeStatusRevoked, Link: &lookup.Link, Gate: lookup.Gate}, gateshare.ErrNotActive
	case shareapi.StateUsed:
		if strings.TrimSpace(lookup.Link.UsedAction) != "" && lookup.Link.UsedAction == action {
			return completedGateDecision(action, &lookup.Link, lookup.Gate, true), nil
		}
		return &ExternalResumeResult{
			Status: models.ExternalResumeStatusUsed, Action: lookup.Link.UsedAction, Conflict: lookup.Link.UsedAction != "" && lookup.Link.UsedAction != action,
			Link: &lookup.Link, Gate: lookup.Gate,
		}, gateshare.ErrActionConflict
	case shareapi.StateNone:
		return nil, gateshare.ErrTokenInvalid
	case shareapi.StateUnset, shareapi.StateActive:
	}
	if lookup.Node == nil || lookup.Node.Type != models.NodeTypeHumanGate {
		return nil, gateshare.ErrNotHumanGate
	}
	if !gateshare.IsWhitelistedExternalAction(action, lookup.Gate.Actions) {
		return nil, gateshare.ErrNoStandardAction
	}
	if strings.TrimSpace(externalName) == "" || strings.TrimSpace(comment) == "" {
		return nil, gateshare.ErrAuditRequired
	}

	unlock := e.lockResume(lookup.Link.RunID + ":" + lookup.Link.NodeID)
	defer unlock()

	lookup2, st2, err := share.LookupByToken(e.db.Statement.Context, token)
	if err != nil || lookup2 == nil {
		return nil, gateshare.ErrTokenInvalid
	}
	lookup = lookup2
	if st2 == shareapi.StateUsed {
		if lookup.Link.UsedAction == action {
			return completedGateDecision(action, &lookup.Link, lookup.Gate, true), nil
		}
		return &ExternalResumeResult{
			Status: models.ExternalResumeStatusUsed, Action: lookup.Link.UsedAction, Conflict: true,
			Link: &lookup.Link, Gate: lookup.Gate,
		}, gateshare.ErrActionConflict
	}
	if st2 != shareapi.StateActive {
		return &ExternalResumeResult{Status: models.ExternalResumeStatus(st2), Link: &lookup.Link, Gate: lookup.Gate}, gateshare.ErrNotActive
	}
	if lookup.Gate.Resolved {
		return &ExternalResumeResult{Status: models.ExternalResumeStatusUsed, Link: &lookup.Link, Gate: lookup.Gate}, gateshare.ErrActionConflict
	}

	consumed, usedLink, err := share.ConsumeCAS(e.db.Statement.Context, lookup.Link.ID, action)
	if err != nil {
		return nil, err
	}
	if !consumed {
		if usedLink != nil && usedLink.UsedAction == action {
			return completedGateDecision(action, usedLink, lookup.Gate, true), nil
		}
		conflict := usedLink != nil && usedLink.UsedAction != "" && usedLink.UsedAction != action
		return &ExternalResumeResult{
			Status: models.ExternalResumeStatusUsed, Action: usedLinkAction(usedLink), Conflict: conflict,
			Link: usedLink, Gate: lookup.Gate,
		}, gateshare.ErrActionConflict
	}

	// Both standard actions preserve the validated comment for downstream vars.
	form := map[string]any{externalGateFormFieldComment: comment}
	err = e.resumeGateLocked(lookup.Link.RunID, lookup.Link.NodeID, action, form, "", resumeGateOpts{
		skipFormValidate: true,
		callerKind:       models.CallerKindExternal,
		externalName:     strings.TrimSpace(externalName),
	})
	return e.finishExternalGate(share, action, lookup.Gate, usedLink, err)
}

func (e *Engine) finishExternalGate(share shareapi.ApprovalLinks, action string, gate sharefacts.Gate, link *shareapi.Link, err error) (*ExternalResumeResult, error) {
	if err == nil {
		return completedGateDecision(action, link, gate, false), nil
	}
	if errors.Is(err, errGateAlreadyResolved) || errors.Is(err, errRunAlreadyEnded) {
		if link != nil && link.UsedAction == action {
			return completedGateDecision(action, link, gate, true), nil
		}
		return &ExternalResumeResult{Status: models.ExternalResumeStatusUsed, Link: link, Gate: gate, Conflict: true}, gateshare.ErrActionConflict
	}
	// A pending gate keeps its one-shot link if the resume failed.
	if link != nil {
		_ = share.RollbackConsume(e.db.Statement.Context, link.ID)
	}
	return nil, err
}

func completedGateDecision(action string, link *shareapi.Link, gate sharefacts.Gate, alreadyProcessed bool) *ExternalResumeResult {
	kind := models.ExternalResumeStatusApproved
	if gateshare.IsFailAction(action) {
		kind = models.ExternalResumeStatusRejected
	}
	return &ExternalResumeResult{Status: kind, Action: action, Link: link, Gate: gate, AlreadyProcessed: alreadyProcessed}
}

func usedLinkAction(link *shareapi.Link) string {
	if link == nil {
		return ""
	}
	return link.UsedAction
}
