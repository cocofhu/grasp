// Package handoff admits an explicit task to a new or existing Agent session.
// No tool is given access to the source transcript or to a sandbox client.
package handoff

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"unicode/utf8"

	"github.com/google/uuid"

	apperr "github.com/cocofhu/grasp/kernel/errors"
	"github.com/cocofhu/grasp/plugins/agent-loop/chatcmd"
	conversationops "github.com/cocofhu/grasp/plugins/agent-loop/execution"
	opsapi "github.com/cocofhu/grasp/plugins/agent-loop/execution/api"
	"github.com/cocofhu/grasp/plugins/agent/api/grants"
	toolapi "github.com/cocofhu/grasp/plugins/agent/api/tool"
	turnqueue "github.com/cocofhu/grasp/plugins/conversation/queue"
	conversationapi "github.com/cocofhu/grasp/plugins/conversation/records/api"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/attachments"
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

// Executor admits exactly one explicit task to the selected destination.
type Executor struct {
	Records        records
	Source         func(context.Context, string, string, ...grants.WorkspaceToolKind) (*conversationapi.Session, error)
	ValidateTarget func(string) error
	Projects       interface {
		CreateSpace(context.Context, string, string, projectapi.SpaceInput) (projectapi.Space, error)
	}
	Existing func(ctx context.Context, key, user, source, digest string) (*conversationapi.Session, error)
	Reserve  func(context.Context, string, opsapi.CreateInput, string, *Task) (*conversationapi.Session, error)
	Append   func(context.Context, *conversationapi.Session, string, *conversationops.Turn, []attachments.FileRef) (*conversationapi.Session, error)
	Share    attachments.HandoffSharing
	Notify   func(string)
}

type handoffInput struct {
	RequestID       string                     `json:"requestId,omitempty"`
	AgentName       string                     `json:"agentName,omitempty"`
	TargetSessionID string                     `json:"targetSessionId,omitempty"`
	Artifacts       []attachments.FileRef      `json:"artifacts,omitempty"`
	Prompt          string                     `json:"prompt"`
	WorkspaceMode   workspaceapi.WorkspaceMode `json:"workspaceMode"`
}

// Status reports admission only. It never reflects the outcome of execution.
//
//grasp:enum
type Status string

const (
	Queued    Status = "queued"
	Preparing Status = "preparing"
)

// Result identifies the checkout and, after admission, its target session.
type Result struct {
	HandoffID        string                     `json:"handoffId"`
	Status           Status                     `json:"status"`
	TaskID           string                     `json:"taskId"`
	WorkspaceKind    workspaceapi.WorkspaceKind `json:"workspaceKind"`
	SpaceID          string                     `json:"spaceId"`
	Ready            bool                       `json:"ready"`
	NestedRepository string                     `json:"nestedRepository,omitempty"`
	TargetSessionID  string                     `json:"targetSessionId,omitempty"`
}

func (s Executor) source(ctx context.Context, id, token string, in handoffInput) (*conversationapi.Session, error) {
	required := []grants.WorkspaceToolKind{grants.WorkspaceToolHandoff}
	if in.WorkspaceMode == workspaceapi.WorkspaceIsolate {
		required = append(required, grants.WorkspaceToolCreate)
	}
	if len(in.Artifacts) != 0 {
		if s.Share == nil {
			return nil, errors.New("artifact sharing unavailable")
		}
		required = append(required, grants.WorkspaceToolShare)
	}
	source, err := s.Source(ctx, id, token, required...)
	if err != nil {
		return nil, err
	}
	if source.ID != id || source.UserID == "" || source.ProjectID == "" || source.ChatID == "" || source.ClosedAt != nil {
		return nil, turnqueue.ErrPlatformAccess
	}
	if in.TargetSessionID != "" || len(in.Artifacts) != 0 {
		origin, ok := turnqueue.HandoffOrigin(ctx)
		if !ok || origin.SessionID != id || origin.ChatID != source.ChatID {
			return nil, turnqueue.ErrPlatformAccess
		}
	}
	return source, nil
}

// A case-folded property or null can silently change a retry's destination.
const (
	requestIDProperty     = "requestId"
	agentNameProperty     = "agentName"
	targetProperty        = "targetSessionId"
	artifactsProperty     = "artifacts"
	promptProperty        = "prompt"
	workspaceModeProperty = "workspaceMode"
)

func decodeHandoff(in *handoffInput, args map[string]any) bool {
	in.WorkspaceMode = workspaceapi.WorkspaceInherit
	for key, value := range args {
		if key == artifactsProperty {
			var ok bool
			in.Artifacts, ok = parseArtifacts(value)
			if !ok {
				return false
			}
			continue
		}
		text, ok := value.(string)
		if !ok || strings.ContainsRune(text, 0) {
			return false
		}
		switch key {
		case requestIDProperty:
			in.RequestID = text
		case targetProperty:
			in.TargetSessionID = text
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
		validDestination(in, args) && strings.TrimSpace(in.Prompt) != "" &&
		utf8.RuneCountInString(in.Prompt) <= grants.HandoffPromptLimit && chatcmd.Parse(in.Prompt).Name == ""
}

func validDestination(in *handoffInput, args map[string]any) bool {
	_, named := args[agentNameProperty]
	_, existing := args[targetProperty]
	if named == existing {
		return false
	}
	if existing {
		_, mode := args[workspaceModeProperty]
		id := in.TargetSessionID
		return !mode && id != "" && strings.TrimSpace(id) == id && len(id) <= 64
	}
	return (in.WorkspaceMode == workspaceapi.WorkspaceInherit || in.WorkspaceMode == workspaceapi.WorkspaceIsolate) &&
		strings.TrimSpace(in.AgentName) != "" && !strings.ContainsAny(in.AgentName, `/\`)
}

func parseArtifacts(raw any) ([]attachments.FileRef, bool) {
	items, ok := raw.([]any)
	if !ok || len(items) == 0 || len(items) > grants.HandoffArtifactLimit {
		return nil, false
	}
	refs := make([]attachments.FileRef, 0, len(items))
	seen := make(map[attachments.FileRef]bool)
	for _, item := range items {
		obj, ok := item.(map[string]any)
		if !ok || len(obj) != 2 {
			return nil, false
		}
		id, _ := obj["artifactId"].(string)
		n, ok := obj["revision"].(json.Number)
		if !ok || id == "" || strings.TrimSpace(id) != id || len(id) > 191 || strings.ContainsAny(id, "\x00\r\n") {
			return nil, false
		}
		rev, err := toolapi.ExactJSONInt(n)
		ref := attachments.FileRef{ID: id, Revision: rev}
		if err != nil || rev < 1 || seen[ref] {
			return nil, false
		}
		seen[ref] = true
		refs = append(refs, ref)
	}
	return refs, true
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
	source, err := s.source(ctx, id, token, in)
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
	turn := conversationops.Turn{ClientMessageID: request, Text: in.Prompt, RequestDigest: digest}
	if len(in.Artifacts) > 0 {
		pinned, err := json.Marshal(in.Artifacts)
		if err != nil {
			return "", err
		}
		turn.Text += "\n\nShared artifact versions (use read_artifact with artifact_id and revision)\n" + string(pinned)
	}
	result, err := s.deliver(ctx, source, in, &turn, token)
	if err != nil {
		return "", err
	}
	result.HandoffID, result.Status = request, Queued
	if !result.Ready {
		result.Status = Preparing
	}
	// Trigger an owner-scoped refresh without attaching any conversation
	// information to the stream that may also have preview subscribers.
	s.Notify(source.ID)
	out, err := json.Marshal(result)
	return string(out), err
}

func (s Executor) deliver(ctx context.Context, source *conversationapi.Session, in handoffInput, turn *conversationops.Turn, token string) (Result, error) {
	if in.TargetSessionID != "" {
		target, err := s.Append(ctx, source, in.TargetSessionID, turn, in.Artifacts)
		if err != nil {
			return Result{}, err
		}
		return accepted(target), nil
	}
	request, digest := turn.ClientMessageID, turn.RequestDigest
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
			return accepted(existing), nil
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
	first := &Task{source: source, turn: *turn, artifacts: in.Artifacts, recheck: func(ctx context.Context) error {
		_, err := s.source(ctx, source.ID, token, in)
		return err
	}}
	target, err := s.Reserve(ctx, source.UserID, opsapi.CreateInput{
		RequestID: creationID, SourceSessionID: source.ID, ProjectID: source.ProjectID,
		SpaceID: result.SpaceID, AgentName: in.AgentName,
	}, digest, first)
	if err != nil {
		return Result{}, err
	}
	return accepted(target), nil
}

func accepted(row *conversationapi.Session) Result {
	return Result{TaskID: row.TaskID, WorkspaceKind: row.WorkspaceKind, SpaceID: row.SpaceID, Ready: true, TargetSessionID: row.ID}
}
