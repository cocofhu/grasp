package session

import (
	"context"
	"net/http"

	apperr "github.com/cocofhu/grasp/kernel/errors"
	conversationops "github.com/cocofhu/grasp/plugins/agent-loop/execution"
	"github.com/cocofhu/grasp/plugins/agent-loop/execution/selection"
	turnqueue "github.com/cocofhu/grasp/plugins/conversation/queue"
	conversationapi "github.com/cocofhu/grasp/plugins/conversation/records/api"
)

// SetCurrentModelRouteSettings stores a group-qualified choice without interrupting
// the active turn. Omitted group keeps the current group; empty selects the default.
// An omitted speed tier is kept while the selected model still offers it.
func (s *Service) SetCurrentModelRouteSettings(ctx context.Context, id, user string, requestedConfiguration, requested, requestedEffort, requestedServiceTier *string) (*ConversationView, error) {
	row, err := s.requireWritable(id, user)
	if err != nil {
		return nil, err
	}
	if err := s.saveModelPatch(ctx, row, selection.Patch{
		ConfigurationID: requestedConfiguration, ModelID: requested,
		ReasoningEffort: requestedEffort, ServiceTier: requestedServiceTier,
	}); err != nil {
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

// Only retry a concurrent settings edit within the original session. Each
// attempt revalidates the supplied fields and keeps all omitted choices.
func (s *Service) saveModelPatch(ctx context.Context, row *conversationapi.Session, patch selection.Patch) error {
	version := row.ChatVersion
	for attempt := range 3 {
		if attempt > 0 {
			current, err := s.requireWritable(row.ID, row.UserID)
			if err != nil {
				return err
			}
			if current.ChatVersion != version {
				break
			}
			row = current
		}
		if err := conversationops.CheckSessionStatus(row.Status); err != nil {
			return err
		}
		route, err := s.selection.Change(ctx, row, patch)
		if err != nil {
			return err
		}
		saved, err := s.SaveCurrentModelSelection(ctx, row, route.ConfigurationID, route.ModelID, route.ReasoningEffort, route.ServiceTier)
		if err != nil || saved {
			return err
		}
	}
	return conversationErr(http.StatusConflict, apperr.RequestConflict, "session settings changed during update")
}
