package session

import (
	"context"
	"net/http"
	"strings"

	apperr "github.com/cocofhu/grasp/kernel/errors"
	agentloopcodes "github.com/cocofhu/grasp/plugins/agent-loop/api/errcodes"
	conversationapi "github.com/cocofhu/grasp/plugins/conversation/records/api"
	conversationrecords "github.com/cocofhu/grasp/plugins/conversation/records/api/storage"
)

// SessionRecord reads the saved session after checking its owner.
func (s *Service) SessionRecord(id, user string) (conversationapi.SessionRecord, error) {
	row, err := s.Require(id, user)
	if err != nil {
		return conversationapi.SessionRecord{}, err
	}
	return conversationrecords.PresentSession(row), nil
}

// SandboxResources keeps the artifact pin scoped to the owned conversation.
func (s *Service) SandboxResources(id, user string) (conversationapi.SandboxResources, error) {
	row, err := s.Require(id, user)
	if err != nil {
		return conversationapi.SandboxResources{}, err
	}
	running, err := s.sessionSandboxRunning(context.Background(), row)
	if err != nil {
		return conversationapi.SandboxResources{}, err
	}
	return conversationapi.SandboxResources{
		SessionID: row.ID, Running: running, PreviewArtifact: row.PreviewArtifact,
	}, nil
}

// PatchSession validates the full request before writing its presentation fields.
func (s *Service) PatchSession(ctx context.Context, id, user string, patch conversationapi.SessionPatch) (conversationapi.SessionRecord, error) {
	row, err := s.requireWritable(id, user)
	if err != nil {
		return conversationapi.SessionRecord{}, err
	}
	if patch.Title == nil && patch.Avatar == nil || patch.Avatar != nil && !patch.Avatar.Valid() {
		return conversationapi.SessionRecord{}, conversationErr(http.StatusBadRequest, apperr.InvalidRequestBody, "expected a title or a valid avatar")
	}
	if patch.Title != nil {
		title := strings.TrimSpace(*patch.Title)
		if title == "" {
			return conversationapi.SessionRecord{}, conversationErr(http.StatusBadRequest, agentloopcodes.TitleRequired, "title is required")
		}
		title = truncRunes(title, 60)
		patch.Title = &title
	}
	if err := s.UpdatePresentation(ctx, row.ID, row.UserID, patch); err != nil {
		return conversationapi.SessionRecord{}, err
	}
	updated, err := s.requireWritable(row.ID, user)
	if err != nil {
		return conversationapi.SessionRecord{}, err
	}
	if row.SourceSessionID != "" && row.Title != updated.Title {
		s.workspaceChanged(row.SourceSessionID)
	}
	return conversationrecords.PresentSession(updated), nil
}

// MessagePage returns a bounded window of saved messages, oldest first.
func (s *Service) MessagePage(id, user, before string, limit int) (conversationapi.MessagePage, error) {
	row, err := s.Require(id, user)
	if err != nil {
		return conversationapi.MessagePage{}, err
	}
	rows, more, err := s.ReadMessagePage(row.ID, row.UserID, before, limit)
	if err != nil {
		return conversationapi.MessagePage{}, err
	}
	return conversationapi.MessagePage{Messages: conversationrecords.PresentMessages(rows), HasMore: more}, nil
}
