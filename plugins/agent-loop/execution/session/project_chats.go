package session

import (
	"context"
	"net/http"
	"strings"
	"time"

	apperr "github.com/cocofhu/grasp/kernel/errors"
	conversationcodes "github.com/cocofhu/grasp/plugins/conversation/api/errcodes"
	conversationapi "github.com/cocofhu/grasp/plugins/conversation/records/api"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/chatref"
	messageapi "github.com/cocofhu/grasp/plugins/conversation/records/api/message"
	projectapi "github.com/cocofhu/grasp/plugins/projects/workspaces/api"
)

// Execution grants allow use of one project's runtime, never account-wide
// access to the owner's conversations, settings or credentials.
type projectCollaboration interface {
	ExecutionOwner(context.Context, string, string) (string, error)
	SharedExecutionProjects(context.Context, string) (map[string]string, error)
	CollaborationEnabled(context.Context, string) (bool, error)
}

func collaborationUnavailable() error {
	return conversationErr(http.StatusServiceUnavailable, apperr.APIServiceUnavailable, "project collaboration unavailable during rollout")
}

func hiddenChat() error {
	return conversationErr(http.StatusNotFound, conversationcodes.SessionNotFound, "conversation not found")
}

func (s *Service) visibleSessions(ctx context.Context, user string, active bool) ([]conversationapi.Session, error) {
	projects, ok := s.projects.(projectCollaboration)
	if !ok || user == "" {
		return s.ListOwned(user, active)
	}
	grants, err := projects.SharedExecutionProjects(ctx, user)
	if err != nil {
		return nil, err
	}
	return s.ListVisible(ctx, user, active, grants)
}

// Require authorizes a single stored chat. Storage.Require remains strictly
// owner-only for callers such as permanent deletion and account settings.
func (s *Service) Require(id, actor string) (*conversationapi.Session, error) {
	if !messageapi.IsProjectChat(id) {
		return s.Records.Require(id, actor)
	}
	return s.visibleChat(context.Background(), id, actor)
}

func (s *Service) visibleChat(ctx context.Context, id, actor string) (*conversationapi.Session, error) {
	row, err := s.LoadContext(ctx, id)
	if err != nil {
		return nil, err
	}
	if actor == "" || row.ID != id || row.UserID == "" {
		return nil, hiddenChat()
	}
	if row.UserID == actor {
		return row, nil
	}
	p, ok := s.projects.(projectCollaboration)
	if !ok || row.ProjectID == "" || !messageapi.IsProjectChat(row.ID) {
		return nil, hiddenChat()
	}
	owner, err := p.ExecutionOwner(ctx, actor, row.ProjectID)
	if err != nil || owner != row.UserID {
		return nil, hiddenChat()
	}
	return row, nil
}

// Keep a side chat or handoff in its parent's audience. Fresh top-level
// conversations adopt the project policy only after explicit execution grants.
func (s *Service) setChatScope(ctx context.Context, row *conversationapi.Session, loc projectapi.Location, source string) error {
	p, ok := s.projects.(projectCollaboration)
	if !ok {
		return nil
	}
	var shared bool
	if source != "" {
		shared = messageapi.IsProjectChat(source)
	} else {
		var err error
		shared, err = p.CollaborationEnabled(ctx, loc.ProjectID)
		if err != nil {
			return err
		}
	}
	if !shared {
		if row.UserID != loc.ProjectOwner {
			return hiddenChat()
		}
		return nil
	}
	if loc.ProjectOwner == "" {
		return hiddenChat()
	}
	if s.legacyProjectWriters {
		return collaborationUnavailable()
	}
	row.ID = messageapi.ProjectIDPrefix + strings.TrimPrefix(row.ID, messageapi.IDPrefix)
	row.UserID = loc.ProjectOwner
	return nil
}

// Re-read the policy under the same lock as session publication. A change
// during sandbox startup requires a fresh request with the new audience.
func (s *Service) checkChatScope(ctx context.Context, row *conversationapi.Session) error {
	p, ok := s.projects.(projectCollaboration)
	if !ok {
		return nil
	}
	shared, err := p.CollaborationEnabled(ctx, row.ProjectID)
	if err != nil {
		return err
	}
	if shared != messageapi.IsProjectChat(row.ID) {
		return projectapi.ErrSharingChanged
	}
	return nil
}

func (s *Service) checkSender(ctx context.Context, id string, q *conversationTurn) error {
	if q.Sender == "" {
		return nil
	}
	row, err := s.visibleChat(ctx, id, q.Sender)
	if err != nil {
		return err
	}
	if row.WorkspaceDeleted || !messageapi.IsProjectChat(row.ID) {
		return hiddenChat()
	}
	return s.authorize(ctx, q.Sender)
}

// A second node may revoke the member while a turn is running. Recheck the
// persisted author on activation, during execution, and on dispatch/replay.
func (s *Service) watchSender(ctx context.Context, id string, q *conversationTurn) (context.Context, context.CancelFunc) {
	guarded, cancel := context.WithCancel(ctx)
	// The worker can replace its execution copy; the authenticated author is immutable.
	grant := &conversationTurn{Sender: q.Sender}
	if s.checkSender(guarded, id, grant) != nil {
		cancel()
		return guarded, cancel
	}
	go func() {
		ticker := time.NewTicker(3 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-guarded.Done():
				return
			case <-ticker.C:
				check, stop := context.WithTimeout(guarded, 3*time.Second)
				err := s.checkSender(check, id, grant)
				stop()
				if err != nil {
					cancel()
					return
				}
			}
		}
	}()
	return guarded, cancel
}

// A shared chat cannot use the execution account to pin private history.
func (s *Service) checkProjectReferences(ctx context.Context, row *conversationapi.Session, refs []chatref.ReferenceInput) error {
	if !messageapi.IsProjectChat(row.ID) {
		return nil
	}
	for _, ref := range refs {
		if strings.TrimSpace(ref.Kind) != string(chatref.ReferenceKindConversation) {
			continue
		}
		target, err := s.LoadContext(ctx, strings.TrimSpace(ref.Target))
		if err != nil || !messageapi.IsProjectChat(target.ID) || target.ProjectID != row.ProjectID || target.UserID != row.UserID {
			return hiddenChat()
		}
	}
	return nil
}
