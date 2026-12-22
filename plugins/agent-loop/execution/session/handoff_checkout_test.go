package session

import (
	"encoding/json"
	"errors"
	"testing"

	"github.com/cocofhu/grasp/internal/apperr"
	"github.com/cocofhu/grasp/plugins/agent-loop/execution/handoff"
	projects "github.com/cocofhu/grasp/plugins/projects/workspaces"
)

func TestPartialHandoffBindsTaskAndDestination(t *testing.T) {
	s, source := readySource(t)
	setGrants(t, s, "workspace_create", "agent_handoff")
	receiver := newGateChat(false)
	s.SetChatterForTest(receiver)
	// Persist the workspace normally. The sandbox is unavailable on first use.
	blocked := projects.New(s.db, nil, nil, nil)
	t.Cleanup(blocked.Stop)
	tools := s.WorkspaceTools()
	tools.Projects = blocked
	args := map[string]any{"requestId": "job-1", "agentName": source.AgentName, "prompt": "Update files in this checkout", "workspace": map[string]any{"name": "Topic", "repos": []any{}}}
	first, err := tools.Execute(t.Context(), source.ID, source.ToolToken, "agent_handoff", args)
	if err != nil {
		t.Fatal(err)
	}
	var partial handoff.Result
	if err := json.Unmarshal([]byte(first), &partial); err != nil {
		t.Fatal(err)
	}
	if partial.Ready || partial.SpaceID == source.SpaceID || partial.TargetSessionID != "" {
		t.Fatalf("expected partial checkout: %+v", partial)
	}
	if again, err := tools.Execute(t.Context(), source.ID, source.ToolToken, "agent_handoff", args); err != nil || again != first {
		t.Fatalf("identical request did not return the same workspace: %v / %v", again, err)
	}
	// A different controller sees the same unfinished request, including
	// its prompt and whether it targeted a new or existing directory.
	peer := New(s.db, s.sbx, s.agents, s.repositories)
	peer.SetProjects(s.projects, s.env)
	peer.SetChatterForTest(receiver)
	peer.RestoreQueuedTurns()
	retry := peer.WorkspaceTools()
	assertConflict := func() {
		t.Helper()
		raw, err := retry.Execute(t.Context(), source.ID, source.ToolToken, "agent_handoff", args)
		var app *apperr.Error
		if !errors.As(err, &app) || app.Code != apperr.RequestConflict {
			t.Fatalf("expected a request conflict, got %q, %v", raw, err)
		}
	}
	originalPrompt := args["prompt"]
	args["prompt"] = "Different task"
	assertConflict()
	args["prompt"] = originalPrompt
	delete(args, "workspace")
	assertConflict()
	args["spaceId"] = source.SpaceID
	assertConflict()
	if n, _ := counts(t, s.db); n != 1 || receiver.count() != 0 {
		t.Fatalf("request was redirected: sessions=%d tasks=%d", n, receiver.count())
	}
}
