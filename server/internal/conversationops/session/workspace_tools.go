package session

import (
	"bytes"
	"context"
	"crypto/subtle"
	"encoding/json"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"

	"github.com/cocofhu/grasp/internal/apperr"
	"github.com/cocofhu/grasp/internal/chatcmd"
	conversationapi "github.com/cocofhu/grasp/internal/conversation/api"
	"github.com/cocofhu/grasp/internal/conversationops"
	"github.com/cocofhu/grasp/internal/models"
	projectapi "github.com/cocofhu/grasp/internal/projects/api"
)

// Only the source session can supply the owner, project and parent directory.
type workspaceFields struct {
	Name   string            `json:"name"`
	Branch string            `json:"branch,omitempty"`
	Repos  []projectapi.Pick `json:"repos"`
}

type handoffInput struct {
	RequestID string           `json:"requestId,omitempty"`
	AgentName string           `json:"agentName"`
	Prompt    string           `json:"prompt"`
	SpaceID   string           `json:"spaceId,omitempty"`
	Workspace *workspaceFields `json:"workspace,omitempty"`
}

type workspaceResult struct {
	SpaceID         string `json:"spaceId"`
	Ready           bool   `json:"ready"`
	TargetSessionID string `json:"targetSessionId,omitempty"`
}

func invalidWorkspaceTool() error {
	return conversationErr(http.StatusBadRequest, apperr.InvalidRequestBody, "invalid workspace tool input")
}

func (s *ConversationService) toolSource(id, token string, kind models.WorkspaceToolKind, create bool) (*conversationapi.Session, error) {
	denied := conversationErr(http.StatusForbidden, apperr.AccessDenied, "workspace tool permission denied")
	source, err := s.Load(id)
	if err != nil || token == "" || subtle.ConstantTimeCompare([]byte(source.ToolToken), []byte(token)) != 1 {
		return nil, denied
	}
	if source.WorkspaceDeleted || source.Status != models.ConversationStatusRunning {
		return nil, sessionClosed()
	}
	a, ok := s.agents.Get(source.AgentName)
	if !ok || !a.Capabilities.HasTool(string(kind)) || (create && !a.Capabilities.HasTool(string(models.WorkspaceToolCreate))) {
		return nil, denied
	}
	return source, nil
}

func decodeWorkspaceTool(kind models.WorkspaceToolKind, args map[string]any) (handoffInput, error) {
	var in handoffInput
	data, err := json.Marshal(args)
	if err != nil {
		return in, invalidWorkspaceTool()
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	switch kind {
	case models.WorkspaceToolCreate:
		var create struct {
			RequestID string `json:"requestId,omitempty"`
			workspaceFields
		}
		if decoder.Decode(&create) != nil {
			return in, invalidWorkspaceTool()
		}
		in.RequestID, in.Workspace = create.RequestID, &create.workspaceFields
	case models.WorkspaceToolHandoff:
		if decoder.Decode(&in) != nil || strings.TrimSpace(in.AgentName) == "" ||
			strings.TrimSpace(in.Prompt) == "" || utf8.RuneCountInString(in.Prompt) > models.HandoffPromptLimit ||
			chatcmd.Parse(in.Prompt).Name != "" || (in.Workspace != nil && in.SpaceID != "") {
			return in, invalidWorkspaceTool()
		}
	default:
		return in, invalidWorkspaceTool()
	}
	if (in.Workspace != nil && strings.TrimSpace(in.Workspace.Name) == "") ||
		len(in.RequestID) > 128 || (in.RequestID != "" && strings.TrimSpace(in.RequestID) == "") {
		return in, invalidWorkspaceTool()
	}
	return in, nil
}

// WorkspaceTool returns after checkout or durable turn admission. No delivery
// path reads the source transcript, waits for a reply, or forwards a result.
func (s *ConversationService) WorkspaceTool(ctx context.Context, id, token, name string, args map[string]any) (string, error) {
	kind := models.WorkspaceToolKind(name)
	in, err := decodeWorkspaceTool(kind, args)
	if err != nil {
		return "", err
	}
	source, err := s.toolSource(id, token, kind, in.Workspace != nil)
	if err != nil {
		return "", err
	}
	digest, err := conversationops.ContentDigest(in)
	if err != nil {
		return "", err
	}
	// Without an explicit key, identical calls from this source are retries.
	// An explicit key permits intentional repeats of the same prompt.
	key := "request/" + in.RequestID
	if in.RequestID == "" {
		key = "content/" + digest
	}
	request := uuid.NewSHA1(uuid.NameSpaceURL, []byte(name+"/"+id+"/"+key)).String()
	result, err := s.executeWorkspaceTool(ctx, source, kind, in, request, digest)
	if err != nil {
		return "", err
	}
	// Trigger an owner-scoped refresh without attaching any conversation
	// information to the stream that may also have preview subscribers.
	if chat := s.lookup(source.ID); chat != nil {
		chat.publish(string(ConversationEventWorkspaceChanged), map[string]any{})
	}
	out, err := json.Marshal(result)
	return string(out), err
}

func (s *ConversationService) executeWorkspaceTool(ctx context.Context, source *conversationapi.Session, kind models.WorkspaceToolKind, in handoffInput, request, digest string) (workspaceResult, error) {
	creationID := "handoff/" + request
	result := workspaceResult{SpaceID: in.SpaceID, Ready: true}
	if result.SpaceID == "" {
		result.SpaceID = source.SpaceID
	}
	if in.Workspace != nil {
		if kind == models.WorkspaceToolHandoff {
			// Check an earlier admission before a changed request can create
			// another checkout or an old replay can recreate a removed one.
			key, err := creationKey(source.UserID, creationID)
			if err != nil {
				return workspaceResult{}, err
			}
			existing, err := s.existingSession(ctx, key, source.UserID, source.ID, digest)
			if err != nil {
				return workspaceResult{}, err
			}
			if existing != nil {
				return workspaceResult{SpaceID: existing.SpaceID, Ready: true, TargetSessionID: existing.ID}, nil
			}
			if _, ok := s.agents.Get(in.AgentName); !ok {
				return workspaceResult{}, agentNotFound(in.AgentName)
			}
		}
		space, err := s.projects.CreateSpace(ctx, source.UserID, source.ProjectID, projectapi.SpaceInput{
			RequestID: request, ParentID: source.SpaceID, Name: in.Workspace.Name, Branch: in.Workspace.Branch, Repos: in.Workspace.Repos,
		})
		if err != nil {
			return workspaceResult{}, err
		}
		result.SpaceID, result.Ready = space.ID, space.Ready
		if kind == models.WorkspaceToolCreate || !space.Ready {
			return result, nil
		}
	}
	first := &handoffTask{source: source, create: in.Workspace != nil}
	first.turn.ClientMessageID, first.turn.Text = request, in.Prompt
	turnDigest, err := conversationops.ContentDigest(ConversationTurnInput{ClientMessageID: request, Text: in.Prompt})
	if err != nil {
		return workspaceResult{}, err
	}
	first.turn.RequestDigest = turnDigest
	target, err := s.reserveSession(ctx, source.UserID, ConversationCreateInput{
		RequestID: creationID, SourceSessionID: source.ID, ProjectID: source.ProjectID,
		SpaceID: result.SpaceID, AgentName: in.AgentName,
	}, digest, first)
	if err != nil {
		return workspaceResult{}, err
	}
	result.TargetSessionID = target.ID
	return result, nil
}

type handoffTask struct {
	source *conversationapi.Session
	create bool
	turn   conversationTurn
}

func (s *ConversationService) publishHandoff(ctx context.Context, loc projectapi.Location, key string, row *conversationapi.Session, first *handoffTask) error {
	// Checkout may be slow. Recheck grants after preparation, then fence
	// lifecycle changes in the same transaction that admits the first turn.
	if _, err := s.toolSource(first.source.ID, first.source.ToolToken, models.WorkspaceToolHandoff, first.create); err != nil {
		return err
	}
	first.turn.HandoffContextID = new(row.ContextID)
	return s.runtime.AdmitFirst(row.ID, &first.turn, func(save func(context.Context) error) error {
		err := s.publishSession(ctx, row.UserID, loc, func(txCtx context.Context) error {
			if err := s.LockHandoffSource(txCtx, first.source); err != nil {
				return err
			}
			if err := s.CreateSessionWithKey(txCtx, key, row); err != nil {
				return err
			}
			if err := save(txCtx); err != nil {
				return err
			}
			return s.SaveHandoffMessage(txCtx, row, first.turn.ID, first.turn.Text)
		})
		if err != nil {
			// COMMIT may have succeeded without an acknowledgment. The
			// random session ID distinguishes our commit from a concurrent one.
			check, cancel := context.WithTimeout(context.WithoutCancel(ctx), 3*time.Second)
			defer cancel()
			if id, lookupErr := s.CreationSessionID(check, key); lookupErr == nil && id == row.ID {
				return nil
			}
		}
		return err
	})
}
