// Package handoff admits an explicit task to a new Agent session.
// No tool is given access to the source transcript or to a sandbox client.
package handoff

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"unicode/utf8"

	"github.com/google/uuid"

	apperr "github.com/cocofhu/grasp/kernel/errors"
	"github.com/cocofhu/grasp/plugins/agent-loop/chatcmd"
	conversationops "github.com/cocofhu/grasp/plugins/agent-loop/execution"
	opsapi "github.com/cocofhu/grasp/plugins/agent-loop/execution/api"
	"github.com/cocofhu/grasp/plugins/agent/api/grants"
	conversationapi "github.com/cocofhu/grasp/plugins/conversation/records/api"
	projectapi "github.com/cocofhu/grasp/plugins/projects/workspaces/api"
	workspaceapi "github.com/cocofhu/grasp/plugins/projects/workspaces/api/workspace"
)

type records interface {
	LockWorkspaceAdmission(context.Context, uint) error
	LockHandoffSource(context.Context, *conversationapi.Session) error
	CreateSessionWithKey(context.Context, string, *conversationapi.Session) error
	SaveHandoffMessage(context.Context, *conversationapi.Session, string, string) error
	ReserveCreation(context.Context, string, string) error
	CreationSessionID(context.Context, string, string) (string, error)
}

type firstTurnQueue interface {
	AdmitFirst(string, *conversationops.Turn, func(save func(context.Context) error) error) error
}

type publication func(context.Context, string, projectapi.Location, func(context.Context) error) error

// Executor can only start a new session with a single explicit task.
type Executor struct {
	Records        records
	Source         func(context.Context, string, string, ...grants.WorkspaceToolKind) (*conversationapi.Session, error)
	ValidateTarget func(string) error
	Projects       interface {
		CreateSpace(context.Context, string, string, projectapi.SpaceInput) (projectapi.Space, error)
	}
	Existing func(ctx context.Context, key, user, source, digest string) (*conversationapi.Session, error)
	Reserve  func(context.Context, string, opsapi.CreateInput, string, *Task) (*conversationapi.Session, error)
	Notify   func(string)
}

type handoffInput struct {
	RequestID     string                     `json:"requestId,omitempty"`
	AgentName     string                     `json:"agentName"`
	Prompt        string                     `json:"prompt"`
	WorkspaceMode workspaceapi.WorkspaceMode `json:"workspaceMode"`
}

// Result identifies the checkout and, after admission, its target session.
type Result struct {
	TaskID           string                     `json:"taskId"`
	WorkspaceKind    workspaceapi.WorkspaceKind `json:"workspaceKind"`
	SpaceID          string                     `json:"spaceId"`
	Ready            bool                       `json:"ready"`
	NestedRepository string                     `json:"nestedRepository,omitempty"`
	TargetSessionID  string                     `json:"targetSessionId,omitempty"`
}

func (s Executor) source(ctx context.Context, id, token string, isolated bool) (*conversationapi.Session, error) {
	if isolated {
		return s.Source(ctx, id, token, grants.WorkspaceToolHandoff, grants.WorkspaceToolCreate)
	}
	return s.Source(ctx, id, token, grants.WorkspaceToolHandoff)
}

// A case-folded property or null can silently change a retry's destination.
const (
	requestIDProperty     = "requestId"
	agentNameProperty     = "agentName"
	promptProperty        = "prompt"
	workspaceModeProperty = "workspaceMode"
)

func decodeHandoff(in *handoffInput, args map[string]any) bool {
	in.WorkspaceMode = workspaceapi.WorkspaceInherit
	for key, value := range args {
		text, ok := value.(string)
		if !ok {
			return false
		}
		switch key {
		case requestIDProperty:
			in.RequestID = text
		case agentNameProperty:
			in.AgentName = text
		case promptProperty:
			in.Prompt = text
		case workspaceModeProperty:
			in.WorkspaceMode = workspaceapi.WorkspaceMode(text)
		default:
			return false
		}
	}
	return len(in.RequestID) <= 128 && (in.RequestID == "" || strings.TrimSpace(in.RequestID) != "") &&
		(in.WorkspaceMode == workspaceapi.WorkspaceInherit || in.WorkspaceMode == workspaceapi.WorkspaceIsolate) &&
		strings.TrimSpace(in.AgentName) != "" && !strings.ContainsAny(in.AgentName, `/\`) &&
		strings.TrimSpace(in.Prompt) != "" &&
		utf8.RuneCountInString(in.Prompt) <= grants.HandoffPromptLimit && chatcmd.Parse(in.Prompt).Name == ""
}

// Execute returns after checkout or durable turn admission. No delivery
// path reads the source transcript, waits for a reply, or forwards a result.
func (s Executor) Execute(ctx context.Context, id, token string, args map[string]any) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}
	var in handoffInput
	if !decodeHandoff(&in, args) {
		return "", apperr.New(http.StatusBadRequest, apperr.InvalidRequestBody, "invalid workspace tool input", nil)
	}
	source, err := s.source(ctx, id, token, in.WorkspaceMode == workspaceapi.WorkspaceIsolate)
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
	request := uuid.NewSHA1(uuid.NameSpaceURL, []byte(grants.ToolAgentHandoff+"/"+id+"/"+key)).String()
	result, err := s.deliver(ctx, source, in, request, digest, token)
	if err != nil {
		return "", err
	}
	// Trigger an owner-scoped refresh without attaching any conversation
	// information to the stream that may also have preview subscribers.
	s.Notify(source.ID)
	out, err := json.Marshal(result)
	return string(out), err
}

func (s Executor) deliver(ctx context.Context, source *conversationapi.Session, in handoffInput, request, digest, token string) (Result, error) {
	creationID := "handoff/" + request
	result := Result{TaskID: source.TaskID, WorkspaceKind: source.WorkspaceKind, SpaceID: source.SpaceID, Ready: true}
	isolated := in.WorkspaceMode == workspaceapi.WorkspaceIsolate
	if isolated {
		// Check the receipt before validating the current catalog or creating
		// a checkout. A replay must never recreate a removed workspace.
		key, err := conversationops.CreationKey(source.UserID, creationID)
		if err != nil {
			return Result{}, err
		}
		existing, err := s.Existing(ctx, key, source.UserID, source.ID, digest)
		if err != nil {
			return Result{}, err
		}
		if existing != nil {
			return Result{TaskID: existing.TaskID, WorkspaceKind: existing.WorkspaceKind, SpaceID: existing.SpaceID, Ready: true, TargetSessionID: existing.ID}, nil
		}
		if err := s.ValidateTarget(in.AgentName); err != nil {
			return Result{}, err
		}
		input := projectapi.SpaceInput{
			RequestID: request, SourceSpaceID: source.SpaceID, Isolated: true, Name: in.AgentName,
			HandoffDigest: digest, ReserveSession: func(tx context.Context) error { return s.Records.ReserveCreation(tx, key, digest) },
		}
		space, err := s.Projects.CreateSpace(ctx, source.UserID, source.ProjectID, input)
		if err != nil {
			return Result{}, err
		}
		result.TaskID, result.WorkspaceKind = space.TaskID, space.Kind
		result.SpaceID, result.Ready = space.ID, space.Ready
		if !space.Ready {
			result.NestedRepository = space.NestedRepositoryPath()
			return result, nil
		}
	}
	first := &Task{source: source, recheck: func(ctx context.Context) error {
		_, err := s.source(ctx, source.ID, token, isolated)
		return err
	}}
	first.turn.ClientMessageID, first.turn.Text = request, in.Prompt
	turnDigest, err := conversationops.ContentDigest(opsapi.TurnInput{ClientMessageID: request, Text: in.Prompt})
	if err != nil {
		return Result{}, err
	}
	first.turn.RequestDigest = turnDigest
	target, err := s.Reserve(ctx, source.UserID, opsapi.CreateInput{
		RequestID: creationID, SourceSessionID: source.ID, ProjectID: source.ProjectID,
		SpaceID: result.SpaceID, AgentName: in.AgentName,
	}, digest, first)
	if err != nil {
		return Result{}, err
	}
	result.TargetSessionID = target.ID
	return result, nil
}
