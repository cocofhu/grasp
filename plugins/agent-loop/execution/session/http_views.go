package session

import (
	"context"
	"net/http"
	"strings"

	apperr "github.com/cocofhu/grasp/kernel/errors"
	agentloopcodes "github.com/cocofhu/grasp/plugins/agent-loop/api/errcodes"
	conversationapi "github.com/cocofhu/grasp/plugins/conversation/records/api"
	conversationrecords "github.com/cocofhu/grasp/plugins/conversation/records/api/storage"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/transcript"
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

// SearchMessages uses the same private and shared chat scope as the sidebar.
// The client supplies no session IDs, even when it requests an older page.
func (s *Service) SearchMessages(ctx context.Context, user, project, query, cursor string) (transcript.SearchPage, error) {
	rows, err := s.visibleSessions(ctx, user, false)
	if err != nil {
		return transcript.SearchPage{}, err
	}
	var ids []string
	for _, row := range rows {
		if project != "" && row.ProjectID == project {
			ids = append(ids, row.ID)
		}
	}
	return s.FindMessages(ctx, ids, query, cursor)
}

// MessagePage returns a bounded window of saved messages, oldest first.
func (s *Service) MessagePage(id, user, before string, limit int) (conversationapi.MessagePage, error) {
	return s.MessageWindow(context.Background(), id, user, before, "", limit)
}

// MessageWindow resolves the owner before reading the selected transcript.
func (s *Service) MessageWindow(ctx context.Context, id, user, before, around string, limit int) (conversationapi.MessagePage, error) {
	row, err := s.Require(id, user)
	if err != nil {
		return conversationapi.MessagePage{}, err
	}
	rows, more, err := s.ReadMessageWindow(ctx, row.ID, row.UserID, before, around, limit)
	if err != nil {
		return conversationapi.MessagePage{}, err
	}
	return conversationapi.MessagePage{Messages: conversationrecords.PresentMessages(rows), HasMore: more}, nil
}
