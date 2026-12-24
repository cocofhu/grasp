// Package handoff runs authenticated workspace and agent handoff tools.
// No tool is given access to the source transcript or to a sandbox client.
package handoff

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"net/http"
	"strings"
	"unicode/utf8"

	"github.com/google/uuid"

	apperr "github.com/cocofhu/grasp/kernel/errors"
	"github.com/cocofhu/grasp/plugins/agent-loop/chatcmd"
	conversationops "github.com/cocofhu/grasp/plugins/agent-loop/execution"
	opsapi "github.com/cocofhu/grasp/plugins/agent-loop/execution/api"
	"github.com/cocofhu/grasp/plugins/agent/api/agenterr"
	"github.com/cocofhu/grasp/plugins/agent/api/grants"
	agentapi "github.com/cocofhu/grasp/plugins/agent/catalog/api"
	conversationapi "github.com/cocofhu/grasp/plugins/conversation/records/api"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/sessionstate"
	projectapi "github.com/cocofhu/grasp/plugins/projects/workspaces/api"
	workspaceapi "github.com/cocofhu/grasp/plugins/projects/workspaces/api/workspace"
)

type records interface {
	LoadContext(context.Context, string) (*conversationapi.Session, error)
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

// Executor has access only to the operations needed to authorize and create
// a project workspace or deliver a single explicit handoff.
type Executor struct {
	Records records
	Agents  interface {
		Get(string) (agentapi.Agent, bool)
	}
	Projects interface {
		CreateSpace(context.Context, string, string, projectapi.SpaceInput) (projectapi.Space, error)
	}
	Existing func(ctx context.Context, key, user, source, digest string) (*conversationapi.Session, error)
	Reserve  func(context.Context, string, opsapi.CreateInput, string, *Task) (*conversationapi.Session, error)
	Notify   func(string)
}

// Only the source session can supply the owner, project and repository selection.
type workspaceFields struct {
	Name   string            `json:"name"`
	Branch string            `json:"branch,omitempty"`
	Repos  []projectapi.Pick `json:"repos"`
}

type toolInput struct {
	handoffInput
	Create *workspaceFields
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

func invalidWorkspaceTool() error {
	return apperr.New(http.StatusBadRequest, apperr.InvalidRequestBody, "invalid workspace tool input", nil)
}

func (s Executor) toolSource(ctx context.Context, id, token string, kind grants.WorkspaceToolKind, create bool) (*conversationapi.Session, error) {
	denied := apperr.New(http.StatusForbidden, apperr.AccessDenied, "workspace tool permission denied", nil)
	source, err := s.Records.LoadContext(ctx, id)
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	if err != nil || token == "" || subtle.ConstantTimeCompare([]byte(source.ToolToken), []byte(token)) != 1 {
		return nil, denied
	}
	if source.WorkspaceDeleted || source.Status != sessionstate.Running {
		return nil, conversationops.SessionClosed()
	}
	a, ok := s.Agents.Get(source.AgentName)
	if !ok || !a.Capabilities.HasTool(string(kind)) || (create && !a.Capabilities.HasTool(string(grants.WorkspaceToolCreate))) {
		return nil, denied
	}
	return source, nil
}

// MCP input property names are case-sensitive, including nested selections.
const (
	requestIDProperty     = "requestId"
	agentNameProperty     = "agentName"
	promptProperty        = "prompt"
	workspaceModeProperty = "workspaceMode"
	nameProperty          = "name"
	branchProperty        = "branch"
	reposProperty         = "repos"
	repositoryIDProperty  = "repositoryId"
	baseRefProperty       = "baseRef"
	requiredProperty      = "required"
)

// Read exact JSON properties. Struct decoding folds case and treats null
// like an omitted field, which can change the target checkout on a retry.
func decodeWorkspaceTool(kind grants.WorkspaceToolKind, args map[string]any) (toolInput, error) {
	var in toolInput
	switch kind {
	case grants.WorkspaceToolCreate:
		in.Create = &workspaceFields{}
		if !decodeCreate(&in, args) {
			return in, invalidWorkspaceTool()
		}
	case grants.WorkspaceToolHandoff:
		if !decodeHandoff(&in.handoffInput, args) {
			return in, invalidWorkspaceTool()
		}
	default:
		return in, invalidWorkspaceTool()
	}
	if len(in.RequestID) > 128 || (in.RequestID != "" && strings.TrimSpace(in.RequestID) == "") {
		return in, invalidWorkspaceTool()
	}
	return in, nil
}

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
	return (in.WorkspaceMode == workspaceapi.WorkspaceInherit || in.WorkspaceMode == workspaceapi.WorkspaceIsolate) &&
		strings.TrimSpace(in.AgentName) != "" && strings.TrimSpace(in.Prompt) != "" &&
		utf8.RuneCountInString(in.Prompt) <= grants.HandoffPromptLimit && chatcmd.Parse(in.Prompt).Name == ""
}

func decodeCreate(in *toolInput, args map[string]any) bool {
	for key, value := range args {
		var ok bool
		switch key {
		case requestIDProperty:
			in.RequestID, ok = value.(string)
		case nameProperty:
			in.Create.Name, ok = value.(string)
		case branchProperty:
			in.Create.Branch, ok = value.(string)
		case reposProperty:
			in.Create.Repos, ok = decodeRepositories(value)
		}
		if !ok {
			return false
		}
	}
	return strings.TrimSpace(in.Create.Name) != ""
}

func decodeRepositories(raw any) ([]projectapi.Pick, bool) {
	items, ok := raw.([]any)
	if !ok || items == nil {
		return nil, false
	}
	// A present empty list means no repositories. Only omission inherits.
	repos := make([]projectapi.Pick, len(items))
	for index, item := range items {
		fields, ok := item.(map[string]any)
		if !ok || !decodeRepository(&repos[index], fields) {
			return nil, false
		}
	}
	return repos, true
}

func decodeRepository(repo *projectapi.Pick, fields map[string]any) bool {
	for key, value := range fields {
		var ok bool
		switch key {
		case repositoryIDProperty:
			repo.RepositoryID, ok = value.(string)
		case baseRefProperty:
			repo.BaseRef, ok = value.(string)
		case branchProperty:
			repo.Branch, ok = value.(string)
		case requiredProperty:
			var required bool
			required, ok = value.(bool)
			repo.Required = &required
		}
		if !ok {
			return false
		}
	}
	return strings.TrimSpace(repo.RepositoryID) != ""
}

// Execute returns after checkout or durable turn admission. No delivery
// path reads the source transcript, waits for a reply, or forwards a result.
func (s Executor) Execute(ctx context.Context, id, token, name string, args map[string]any) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}
	kind := grants.WorkspaceToolKind(name)
	in, err := decodeWorkspaceTool(kind, args)
	if err != nil {
		return "", err
	}
	source, err := s.toolSource(ctx, id, token, kind, in.Create != nil || in.WorkspaceMode == workspaceapi.WorkspaceIsolate)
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
	result, err := s.deliver(ctx, source, kind, in, request, digest)
	if err != nil {
		return "", err
	}
	// Trigger an owner-scoped refresh without attaching any conversation
	// information to the stream that may also have preview subscribers.
	s.Notify(source.ID)
	out, err := json.Marshal(result)
	return string(out), err
}

func (s Executor) deliver(ctx context.Context, source *conversationapi.Session, kind grants.WorkspaceToolKind, in toolInput, request, digest string) (Result, error) {
	creationID := "handoff/" + request
	result := Result{TaskID: source.TaskID, WorkspaceKind: source.WorkspaceKind, SpaceID: source.SpaceID, Ready: true}
	isolated := in.WorkspaceMode == workspaceapi.WorkspaceIsolate
	if in.Create != nil || isolated {
		input := projectapi.SpaceInput{RequestID: request, SourceSpaceID: source.SpaceID}
		if create := in.Create; create != nil {
			input.Name, input.Branch, input.Repos = create.Name, create.Branch, create.Repos
		} else {
			input.Isolated = true
			input.Name = in.AgentName
			// Check an earlier admission before a changed request can create
			// another checkout or an old replay can recreate a removed one.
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
			if _, ok := s.Agents.Get(in.AgentName); !ok {
				return Result{}, agenterr.NewAgentNotFound(in.AgentName)
			}
			input.HandoffDigest = digest
			input.ReserveSession = func(tx context.Context) error { return s.Records.ReserveCreation(tx, key, digest) }
		}
		space, err := s.Projects.CreateSpace(ctx, source.UserID, source.ProjectID, input)
		if err != nil {
			return Result{}, err
		}
		result.TaskID, result.WorkspaceKind = space.TaskID, space.Kind
		result.SpaceID, result.Ready = space.ID, space.Ready
		if kind == grants.WorkspaceToolCreate || !space.Ready {
			result.NestedRepository = space.NestedRepositoryPath()
			return result, nil
		}
	}
	first := &Task{source: source, create: isolated}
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
