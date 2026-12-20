package session

import (
	"context"
	"net/http"

	"github.com/cocofhu/grasp/internal/apperr"
	"github.com/cocofhu/grasp/internal/conversationops"
	"github.com/cocofhu/grasp/internal/conversationops/selection"
	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/turnqueue"
)

// SetCurrentModelRouteSettings stores a group-qualified choice without interrupting
// the active turn. Omitted group keeps the current group; empty selects the default.
// An omitted speed tier is kept while the selected model still offers it.
func (s *Service) SetCurrentModelRouteSettings(ctx context.Context, id, user string, requestedConfiguration, requested, requestedEffort, requestedServiceTier *string) (*ConversationView, error) {
	row, err := s.requireWritable(id, user)
	if err != nil {
		return nil, err
	}
	if row.Status == models.ConversationStatusClosed {
		return nil, conversationops.SessionClosed()
	}
	if row.Status == models.ConversationStatusError {
		return nil, conversationErr(http.StatusConflict, apperr.SessionError, "sandbox is unavailable; restart the session")
	}
	route, err := s.selection.Change(ctx, row, selection.Patch{
		ConfigurationID: requestedConfiguration, ModelID: requested,
		ReasoningEffort: requestedEffort, ServiceTier: requestedServiceTier,
	})
	if err != nil {
		return nil, err
	}
	if err := s.SaveCurrentModelSelection(row.ID, route.ConfigurationID, route.ModelID, route.ReasoningEffort, route.ServiceTier); err != nil {
		return nil, err
	}
	c := s.lookup(row.ID)
	if c == nil {
		return s.Get(ctx, row.ID, user)
	}
	c.settingsMu.Lock()
	defer c.settingsMu.Unlock()
	view, err := s.Get(ctx, row.ID, user)
	if err != nil {
		return nil, err
	}
	// This only announces the next-turn selection. The active CLI and its
	// applied route stay untouched until alignSessionModel runs at a boundary.
	pendingChange := ""
	if selection.ConfigurationID(&view.Session) != selection.AppliedConfigurationID(&view.Session) || selection.ModelID(&view.Session) != selection.AppliedModelID(&view.Session) {
		pendingChange = "model"
	} else if view.CurrentReasoningEffort != view.AppliedReasoningEffort {
		pendingChange = "effort"
	} else if view.CurrentServiceTier != view.AppliedServiceTier {
		pendingChange = "serviceTier"
	}
	c.stream.Session(string(ConversationEventModel), map[string]any{
		"currentConfigurationId": view.CurrentConfigurationID, "currentModelId": view.CurrentModelID,
		"reasoningEffort": view.CurrentReasoningEffort, "reasoningEfforts": view.ReasoningEfforts,
		"serviceTier": view.CurrentServiceTier, "serviceTiers": view.ServiceTiers,
		"backend": string(view.Backend), "modelNotice": string(view.ModelNotice), "pendingChange": pendingChange,
	}, turnqueue.KeepNone)
	return view, nil
}
