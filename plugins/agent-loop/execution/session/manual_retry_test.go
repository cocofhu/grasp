package session

import (
	"context"
	"errors"
	"io"
	"testing"

	apperr "github.com/cocofhu/grasp/kernel/errors"
	conversationopsapi "github.com/cocofhu/grasp/plugins/agent-loop/execution/api"
	projects "github.com/cocofhu/grasp/plugins/projects/workspaces"
	workspaceapi "github.com/cocofhu/grasp/plugins/projects/workspaces/api/workspace"
	"github.com/cocofhu/grasp/plugins/sandbox/gateway"
)

func TestManualCopyRetry(t *testing.T) {
	s, src := readySource(t)
	t.Cleanup(gateway.SetExecHook(func(context.Context, string, int, string, io.Reader) ([]byte, error) {
		return []byte(`{"result":{}}`), nil
	}))
	peer := New(s.db, s.sbx, s.agents, s.repositories)
	peer.SetProjects(s.projects, s.env)
	offline := projects.New(s.db, nil, nil, nil)
	t.Cleanup(offline.Stop)
	s.projects = offline
	in := conversationopsapi.CreateInput{AgentName: src.AgentName, ProjectID: src.ProjectID, SpaceID: src.SpaceID, RequestID: "manual-retry", WorkspaceMode: workspaceapi.WorkspaceIsolate}
	_, firstErr := s.Create(t.Context(), src.UserID, in)
	list, err := offline.List(t.Context(), src.UserID)
	if firstErr == nil || err != nil || len(list) != 1 || len(list[0].Spaces) < 2 {
		t.Fatalf("no partial reservation %v %v %v", firstErr, err, list)
	}
	changed := in
	changed.WorkspaceMode = ""
	_, err = peer.Create(t.Context(), src.UserID, changed)
	var conflict *apperr.Error
	if !errors.As(err, &conflict) || conflict.Code != apperr.RequestConflict {
		t.Fatalf("changed mode must conflict with the reservation: %v", err)
	}
	retry, err := peer.Create(t.Context(), src.UserID, in)
	if err != nil {
		t.Fatalf("retry with the reserved mode: %v", err)
	}
	row, err := peer.Load(retry.ID)
	if err != nil || row.SpaceID == src.SpaceID {
		t.Fatalf("retry did not use the isolated workspace: %v", err)
	}
}
