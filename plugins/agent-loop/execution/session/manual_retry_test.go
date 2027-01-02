package session

import (
	"bytes"
	"context"
	"errors"
	"io"
	"testing"

	"github.com/rs/zerolog"

	apperr "github.com/cocofhu/grasp/kernel/errors"
	conversationopsapi "github.com/cocofhu/grasp/plugins/agent-loop/execution/api"
	projects "github.com/cocofhu/grasp/plugins/projects/workspaces"
	projectapi "github.com/cocofhu/grasp/plugins/projects/workspaces/api"
	workspaceapi "github.com/cocofhu/grasp/plugins/projects/workspaces/api/workspace"
)

func TestManualCopyRetry(t *testing.T) {
	acp, port := fakeACPServer(t)
	t.Cleanup(acp.Close)
	s, _, _, _ := newConversationFixture(t, port, 3)
	s, src := readySourceOn(t, s)
	t.Cleanup(s.sbx.(*conversationFixtureResident).commands.Set(func(context.Context, string, io.Reader) ([]byte, error) {
		return []byte(`{"result":{}}`), nil
	}))
	peer := New(s.db, s.sbx, s.agents, s.repositories)
	peer.SetProjects(s.projects, s.env)
	offline := projects.New(s.db, nil, nil, nil)
	t.Cleanup(offline.Stop)
	s.projects = offline
	in := conversationopsapi.CreateInput{AgentName: src.AgentName, ProjectID: src.ProjectID, SpaceID: src.SpaceID, RequestID: "manual-retry", WorkspaceMode: workspaceapi.WorkspaceIsolate}
	var logs bytes.Buffer
	ctx := zerolog.New(&logs).With().Str("request_id", "copy-test").Logger().WithContext(t.Context())
	_, firstErr := s.Create(ctx, src.UserID, in)
	var public *apperr.Error
	if !errors.As(firstErr, &public) || public.Status != 409 || public.Code != apperr.RequestConflict {
		t.Fatalf("expected public conflict, got %v", firstErr)
	}
	snapshot := readLog(t, bytes.NewBuffer(logs.Bytes()), "workspace.snapshot", "failed")
	creation := readLog(t, &logs, "conversation.create", "rejected")
	if snapshot["reason"] != "sandbox_open" || creation["reason"] != "snapshot_unavailable" || creation["stage"] != "snapshot" ||
		snapshot["request_id"] != "copy-test" || creation["request_id"] != "copy-test" {
		t.Fatalf("missing reason or correlation in %v, %v", snapshot, creation)
	}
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
	other, err := offline.CreateProject(t.Context(), src.UserID, projectapi.ProjectInput{
		RequestID: "b437ab98-312f-4860-9ea5-0465e3666788", Name: "Other",
	})
	if err != nil {
		t.Fatal(err)
	}
	changed.ProjectID, changed.SpaceID = other.ID, other.Spaces[0].ID
	for _, mode := range []workspaceapi.WorkspaceMode{workspaceapi.WorkspaceInherit, workspaceapi.WorkspaceIsolate} {
		changed.WorkspaceMode = mode
		if _, err := peer.Create(t.Context(), src.UserID, changed); !errors.As(err, &conflict) || conflict.Code != apperr.RequestConflict {
			t.Fatalf("changed project (%s) must conflict with the reservation: %v", mode, err)
		}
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

type beforeManualCopy struct {
	projectapi.Service
	before func()
}

func (p beforeManualCopy) CreateSpace(ctx context.Context, user, id string, in projectapi.SpaceInput) (projectapi.Space, error) {
	p.before()
	return p.Service.CreateSpace(ctx, user, id, in)
}

func TestManualCopyAfterDirectAdmission(t *testing.T) {
	s, src := readySource(t)
	peer := New(s.db, s.sbx, s.agents, s.repositories)
	peer.SetProjects(s.projects, s.env)
	in := conversationopsapi.CreateInput{
		AgentName: src.AgentName, ProjectID: src.ProjectID, SpaceID: src.SpaceID,
		RequestID: "overlap", WorkspaceMode: workspaceapi.WorkspaceIsolate,
	}
	// The other server commits after our first receipt lookup and before
	// the project transaction that reserves the isolated workspace.
	var directID string
	s.projects = beforeManualCopy{s.projects, func() {
		shared := in
		shared.WorkspaceMode = ""
		direct, err := peer.Create(t.Context(), src.UserID, shared)
		if err != nil {
			t.Fatal(err)
		}
		directID = direct.ID
	}}
	t.Cleanup(s.sbx.(*conversationFixtureResident).commands.Set(func(context.Context, string, io.Reader) ([]byte, error) {
		t.Error("conflicting reservation reached the sandbox")
		return nil, errors.New("unexpected checkout")
	}))
	_, err := s.Create(t.Context(), src.UserID, in)
	var conflict *apperr.Error
	if directID == "" || !errors.As(err, &conflict) || conflict.Code != apperr.RequestConflict {
		t.Fatalf("expected direct admission and conflicting isolated request: %v", err)
	}
	list, err := s.projects.List(t.Context(), src.UserID)
	if err != nil || len(list) != 1 || len(list[0].Spaces) != 1 || list[0].Spaces[0].ID != src.SpaceID {
		t.Fatalf("expected only the original workspace: %+v, %v", list, err)
	}
}
