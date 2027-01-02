package session

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/google/uuid"

	conversationops "github.com/cocofhu/grasp/plugins/agent-loop/execution"
	conversationopsapi "github.com/cocofhu/grasp/plugins/agent-loop/execution/api"
	grantsapi "github.com/cocofhu/grasp/plugins/agent/api/grants"
	turnqueue "github.com/cocofhu/grasp/plugins/conversation/queue"
	conversationapi "github.com/cocofhu/grasp/plugins/conversation/records/api"
	messageapi "github.com/cocofhu/grasp/plugins/conversation/records/api/message"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/sessionstate"
	conversationschema "github.com/cocofhu/grasp/plugins/conversation/records/schema"
	projectapi "github.com/cocofhu/grasp/plugins/projects/workspaces/api"
	workspaceapi "github.com/cocofhu/grasp/plugins/projects/workspaces/api/workspace"
	"github.com/cocofhu/grasp/plugins/storage/database"
)

// RC1 could publish a session, a recorded user message and its waiting
// turn in one transaction. Recreate that state for recovery tests without
// implementing an MCP handler. Preserve the original request digest layout.
type legacyTask struct {
	RequestID     string                     `json:"requestId,omitempty"`
	AgentName     string                     `json:"agentName,omitempty"`
	Prompt        string                     `json:"prompt"`
	WorkspaceMode workspaceapi.WorkspaceMode `json:"workspaceMode"`
}

type legacyReceipt struct {
	SpaceID, TaskID, TargetSessionID, NestedRepository string
	Ready                                              bool
	WorkspaceKind                                      workspaceapi.WorkspaceKind
}

func legacyTarget(row *conversationapi.Session) legacyReceipt {
	return legacyReceipt{SpaceID: row.SpaceID, TaskID: row.TaskID, TargetSessionID: row.ID, Ready: true, WorkspaceKind: row.WorkspaceKind}
}

func seedLegacyTurn(t *testing.T, s *Service, source *conversationapi.Session, task legacyTask) legacyReceipt {
	t.Helper()
	result, err := s.legacyHandoff().seed(t.Context(), source, task)
	if err != nil || result.SpaceID == "" {
		t.Fatalf("seed first turn: %+v, %v", result, err)
	}
	return result
}

// Hooks let tests interrupt the old publisher before checkout or after
// commit, without injecting faults into the live side chat implementation.
type legacyPublisher struct {
	*Service
	checkout projectapi.Service
	existing func(context.Context, string, string, string, string) (*conversationapi.Session, error)
	notify   func(string)
}

func (s *Service) legacyHandoff() legacyPublisher {
	return legacyPublisher{s, s.projects, (&creationAttempt{Service: s}).existingSession, s.workspaceChanged}
}

func (p legacyPublisher) seed(ctx context.Context, source *conversationapi.Session, task legacyTask) (legacyReceipt, error) {
	if err := ctx.Err(); err != nil {
		return legacyReceipt{}, err
	}
	if task.WorkspaceMode == "" {
		task.WorkspaceMode = workspaceapi.WorkspaceInherit
	}
	isolated := task.WorkspaceMode == workspaceapi.WorkspaceIsolate
	authorized := func() bool {
		a, ok := p.agents.Get(source.AgentName)
		return ok && a.Capabilities.HasTool(grantsapi.ToolSendMessage) && (!isolated || a.Capabilities.HasTool(grantsapi.ToolCreateSession))
	}
	if !authorized() {
		return legacyReceipt{}, errHandoffTarget
	}
	digest, err := conversationops.ContentDigest(task)
	if err != nil {
		return legacyReceipt{}, err
	}
	request := "request/" + task.RequestID
	if task.RequestID == "" {
		request = "content/" + digest
	}
	id := uuid.NewSHA1(uuid.NameSpaceURL, []byte(grantsapi.ToolAgentHandoff+"/"+source.ID+"/"+request)).String()
	key, err := conversationops.CreationKey(source.UserID, "handoff/"+id)
	if err != nil {
		return legacyReceipt{}, err
	}
	if existing, err := p.existing(ctx, key, source.UserID, source.ID, digest); err != nil {
		return legacyReceipt{}, err
	} else if existing != nil {
		return legacyTarget(existing), nil
	}
	spaceID := source.SpaceID
	if isolated {
		space, err := p.checkout.CreateSpace(ctx, source.UserID, source.ProjectID, projectapi.SpaceInput{
			RequestID: id, SourceSpaceID: source.SpaceID, Isolated: true, Name: task.AgentName, HandoffDigest: digest,
			ReserveSession: func(tx context.Context) error { return p.ReserveCreation(tx, key, digest) },
		})
		if err != nil {
			return legacyReceipt{}, err
		}
		if !space.Ready {
			return legacyReceipt{SpaceID: space.ID, TaskID: space.TaskID, WorkspaceKind: space.Kind, NestedRepository: space.NestedRepositoryPath()}, nil
		}
		if !authorized() {
			return legacyReceipt{}, errHandoffTarget
		}
		spaceID = space.ID
	}
	in := conversationopsapi.CreateInput{AgentName: task.AgentName, ProjectID: source.ProjectID, SourceSessionID: source.ID, SpaceID: spaceID}
	loc, err := (&creationAttempt{Service: p.Service}).resolveSessionLocation(ctx, source.UserID, in)
	if err != nil {
		return legacyReceipt{}, err
	}
	row, err := p.openingSession(source.UserID, in)
	if err != nil {
		return legacyReceipt{}, err
	}
	row.CreateDigest, row.SourceSessionID = digest, source.ID
	if err := p.bindProjectSandbox(ctx, loc, row); err != nil {
		return legacyReceipt{}, err
	}
	input := archivedInput{
		ID: uuid.NewString(), Claim: uuid.NewString(), Text: task.Prompt,
		ClientMessageID: id, RequestDigest: digest, RecordedContext: new(row.ContextID),
	}
	if err := p.restoreFixture(ctx, source, row, loc, key, input); err != nil {
		if existing, lookupErr := (&creationAttempt{Service: p.Service}).existingSession(ctx, key, source.UserID, source.ID, digest); lookupErr == nil && existing != nil {
			return legacyTarget(existing), nil
		}
		return legacyReceipt{}, err
	}
	if row.Status == sessionstate.Starting {
		p.syncStartup(row)
	}
	p.notify(source.ID)
	return legacyTarget(row), nil
}

// These are stored fields from RC1, independent of the current Turn encoder.
type archivedInput struct {
	ID, Claim, Text, ClientMessageID, RequestDigest string
	RecordedContext                                 *string `json:"HandoffContextID,omitempty"`
}

func (p legacyPublisher) restoreFixture(ctx context.Context, source, row *conversationapi.Session, loc projectapi.Location, key string, input archivedInput) error {
	payload, err := json.Marshal(input)
	if err != nil {
		return err
	}
	stored := []turnqueue.PendingTurn{{ID: input.ID, Payload: payload, RequestID: input.ClientMessageID, Digest: input.RequestDigest}}
	err = p.publishSession(ctx, source.UserID, loc, func(ctx context.Context) error {
		if err := p.LockWorkspaceAdmission(ctx, row.SandboxID); err != nil {
			return err
		}
		if err := p.LockHandoffSource(ctx, source); err != nil {
			return err
		}
		if err := p.CreateSessionWithKey(ctx, key, row); err != nil {
			return err
		}
		tx := database.NewHandle(p.db).For(ctx).WithContext(ctx)
		if err := turnqueue.NewPendingStore(tx).Save(row.ID, stored); err != nil {
			return err
		}
		write := tx.Create(&conversationschema.ConversationMessage{
			ID: input.ID, SessionID: row.ID, ContextID: row.ContextID,
			Role: messageapi.ConversationMessageRoleUser, Content: input.Text,
		})
		if write.Error != nil {
			return write.Error
		}
		if write.RowsAffected != 1 {
			return errors.New("failed to seed recorded user input")
		}
		return nil
	})
	if err != nil {
		return err
	}
	var turn conversationTurn
	if err := json.Unmarshal(payload, &turn); err != nil {
		return err
	}
	p.runtime.Acquire(row.ID).sess.RestoreSaved([]*conversationTurn{&turn}, stored)
	return nil
}
