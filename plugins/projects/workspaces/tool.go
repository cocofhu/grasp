package projects

import (
	"context"
	"encoding/json"
	"strings"

	"github.com/google/uuid"

	"github.com/cocofhu/grasp/plugins/agent/api/grants"
	toolapi "github.com/cocofhu/grasp/plugins/agent/api/tool"
	"github.com/cocofhu/grasp/plugins/projects/workspaces/api"
	workspaceapi "github.com/cocofhu/grasp/plugins/projects/workspaces/api/workspace"
)

// WorkspaceCreator binds the caller's current project and source workspace.
// No project or source identifier is accepted from the tool arguments.
type WorkspaceCreator interface {
	CreateWorkspace(context.Context, string, string, api.SpaceInput) (api.Space, error)
}

type workspaceResult struct {
	TaskID           string                     `json:"taskId"`
	WorkspaceKind    workspaceapi.WorkspaceKind `json:"workspaceKind"`
	SpaceID          string                     `json:"spaceId"`
	Ready            bool                       `json:"ready"`
	NestedRepository string                     `json:"nestedRepository,omitempty"`
}

// WorkspaceCreate prepares a checkout without opening a conversation.
func WorkspaceCreate(ctx context.Context, call toolapi.Invocation, creator WorkspaceCreator) (string, bool) {
	if err := ctx.Err(); err != nil {
		return err.Error(), true
	}
	in, ok := decodeCreate(call.Arguments)
	if !ok {
		return "invalid workspace tool input", true
	}
	if creator == nil {
		return "workspace tool permission denied", true
	}
	key := "request/" + in.RequestID
	if in.RequestID == "" {
		key = "content/" + digest(in)
	}
	in.RequestID = uuid.NewSHA1(uuid.NameSpaceURL, []byte(grants.ToolWorkspaceCreate+"/"+call.SessionID+"/"+key)).String()
	space, err := creator.CreateWorkspace(ctx, call.SessionID, call.Token, in)
	if err != nil {
		return err.Error(), true
	}
	out, err := json.Marshal(workspaceResult{
		TaskID: space.TaskID, WorkspaceKind: space.Kind, SpaceID: space.ID,
		Ready: space.Ready, NestedRepository: space.NestedRepositoryPath(),
	})
	if err != nil {
		return err.Error(), true
	}
	return string(out), false
}

// MCP property names are case-sensitive, including nested selections.
const (
	requestIDProperty    = "requestId"
	nameProperty         = "name"
	branchProperty       = "branch"
	reposProperty        = "repos"
	repositoryIDProperty = "repositoryId"
	baseRefProperty      = "baseRef"
	requiredProperty     = "required"
)

func decodeCreate(args map[string]any) (api.SpaceInput, bool) {
	var in api.SpaceInput
	for key, value := range args {
		var ok bool
		switch key {
		case requestIDProperty:
			in.RequestID, ok = value.(string)
		case nameProperty:
			in.Name, ok = value.(string)
		case branchProperty:
			in.Branch, ok = value.(string)
		case reposProperty:
			in.Repos, ok = decodeRepositories(value)
		}
		if !ok {
			return in, false
		}
	}
	return in, strings.TrimSpace(in.Name) != "" && len(in.RequestID) <= 128 && (in.RequestID == "" || strings.TrimSpace(in.RequestID) != "")
}

func decodeRepositories(raw any) ([]api.Pick, bool) {
	items, ok := raw.([]any)
	if !ok || items == nil {
		return nil, false
	}
	// A present empty list means no repositories. Only omission inherits.
	repos := make([]api.Pick, len(items))
	for index, item := range items {
		fields, ok := item.(map[string]any)
		if !ok || !decodeRepository(&repos[index], fields) {
			return nil, false
		}
	}
	return repos, true
}

func decodeRepository(repo *api.Pick, fields map[string]any) bool {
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
