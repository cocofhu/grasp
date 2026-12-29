package session

import (
	"errors"
	"testing"

	apperr "github.com/cocofhu/grasp/kernel/errors"
	projects "github.com/cocofhu/grasp/plugins/projects/workspaces"
	workspaceapi "github.com/cocofhu/grasp/plugins/projects/workspaces/api/workspace"
)

func TestPartialHandoffBindsTaskAndDestination(t *testing.T) {
	s, source := readySource(t)
	setGrants(t, s, "create_session", "send_message")
	receiver := newGateChat(false)
	s.SetChatterForTest(receiver)
	// Persist the workspace normally. The sandbox is unavailable on first use.
	blocked := projects.New(s.db, nil, nil, nil)
	t.Cleanup(blocked.Stop)
	tools := s.legacyHandoff()
	tools.checkout = blocked
	args := legacyTask{RequestID: "job-1", AgentName: source.AgentName, Prompt: "Update files in this checkout", WorkspaceMode: workspaceapi.WorkspaceIsolate}
	first, err := tools.seed(t.Context(), source, args)
	if err != nil {
		t.Fatal(err)
	}
	if first.Ready || first.SpaceID == source.SpaceID || first.TargetSessionID != "" {
		t.Fatalf("expected partial checkout: %+v", first)
	}
	if again, err := tools.seed(t.Context(), source, args); err != nil || again != first {
		t.Fatalf("identical request did not return the same workspace: %v / %v", again, err)
	}
	// A different controller sees the same unfinished request, including
	// its prompt and whether it targeted a new or existing directory.
	peer := New(s.db, s.sbx, s.agents, s.repositories)
	peer.SetProjects(s.projects, s.env)
	peer.SetChatterForTest(receiver)
	peer.RestoreQueuedTurns()
	retry := peer.legacyHandoff()
	assertConflict := func() {
		t.Helper()
		raw, err := retry.seed(t.Context(), source, args)
		var app *apperr.Error
		if !errors.As(err, &app) || app.Code != apperr.RequestConflict {
			t.Fatalf("expected a request conflict, got %+v, %v", raw, err)
		}
	}
	originalPrompt := args.Prompt
	args.Prompt = "Different task"
	assertConflict()
	args.Prompt = originalPrompt
	args.WorkspaceMode = ""
	assertConflict()
	args.WorkspaceMode = workspaceapi.WorkspaceInherit
	assertConflict()
	if n, _ := counts(t, s.db); n != 1 || receiver.count() != 0 {
		t.Fatalf("request was redirected: sessions=%d tasks=%d", n, receiver.count())
	}
}
