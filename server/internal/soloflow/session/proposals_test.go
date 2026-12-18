package session

import (
	"context"
	"encoding/json"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	folderapi "github.com/cocofhu/grasp/internal/folders/api"
	"github.com/cocofhu/grasp/internal/models"
)

func readySource(t *testing.T) (*SoloService, *models.SoloSession) {
	t.Helper()
	acp, port := fakeACPServer(t)
	t.Cleanup(acp.Close)
	s, _, _, _ := newSoloFixture(t, port, 1)
	v, err := s.Create(t.Context(), "alice", SoloCreateInput{RequestID: uuid.NewString(), AgentName: "agentA"})
	if err != nil {
		t.Fatal(err)
	}
	waitFor(t, "initial folder", func() bool { r, err := s.Load(v.ID); return err == nil && r.Status != models.SoloStatusStarting })
	r, err := s.Load(v.ID)
	if err != nil || r.Status != models.SoloStatusRunning {
		t.Fatalf("open: %v %s", err, r.Error)
	}
	return s, r
}

func TestHandoffOpensOnlyReviewedDraft(t *testing.T) {
	s, source := readySource(t)
	ctx := t.Context()
	p, err := s.Propose(ctx, "alice", source.ID, ProposalInput{Kind: models.ProposalHandoff, RequestID: uuid.NewString(), AgentName: "agentA", Prompt: "not final"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.ConfirmProposal(ctx, "bob", source.ID, p.ID, ProposalEdits{}); err == nil {
		t.Fatal("foreign confirmation")
	}
	text := "review only this"
	confirmed, err := s.ConfirmProposal(ctx, "alice", source.ID, p.ID, ProposalEdits{Prompt: &text})
	if err != nil {
		t.Fatal(err)
	}
	if confirmed.State != models.ProposalAccepted || confirmed.Prompt != text || confirmed.TargetSessionID == "" {
		t.Fatal("incomplete acceptance")
	}
	replay, err := s.ConfirmProposal(ctx, "alice", source.ID, p.ID, ProposalEdits{})
	if err != nil || replay.TargetSessionID != confirmed.TargetSessionID || replay.Prompt != text {
		t.Fatalf("replay: %v", err)
	}
	target, err := s.Require(replay.TargetSessionID, "alice")
	if err != nil {
		t.Fatal(err)
	}
	if target.ChatID == source.ChatID || target.ToolToken == source.ToolToken || target.SandboxID != source.SandboxID || target.SpaceID != source.SpaceID || target.SourceSessionID != source.ID {
		t.Fatal("incorrect ownership or isolation")
	}
	if rows, err := s.Messages(target.ID, "alice"); err != nil || len(rows) != 0 || s.ActiveCount() != 0 {
		t.Fatalf("agent started without Send: %v", err)
	}
	if _, err := s.Close(ctx, source.ID, "alice"); err != nil {
		t.Fatal(err)
	}
	active, err := s.Require(target.ID, "alice")
	if err != nil || active.Status != models.SoloStatusRunning {
		t.Fatal("sibling was closed")
	}
	sb, err := s.sbx.Get(target.SandboxID)
	if err != nil || sb.Status != models.SandboxStatusRunning {
		t.Fatal("guest was released")
	}
}

func TestConcurrentConversationsShareOneFolder(t *testing.T) {
	acp, port := fakeACPServer(t)
	defer acp.Close()
	s, _, _, db := newSoloFixture(t, port, 1)
	var wg sync.WaitGroup
	ids := make([]string, 8)
	for i := range ids {
		wg.Go(func() {
			v, err := s.Create(t.Context(), "alice", SoloCreateInput{RequestID: []string{"x", "y"}[i%2], AgentName: "agentA"})
			if err != nil {
				t.Error(err)
				return
			}
			ids[i] = v.ID
		})
	}
	wg.Wait()
	for i, id := range ids {
		if id == "" || id != ids[i%2] {
			t.Fatal("non-idempotent open")
		}
	}
	a, b := counts(t, db)
	if a != 2 || b != 1 {
		t.Fatalf("sessions=%d sandboxes=%d", a, b)
	}
	waitFor(t, "both ready", func() bool {
		a, _ := s.Load(ids[0])
		b, _ := s.Load(ids[1])
		return a != nil && b != nil && a.Status == models.SoloStatusRunning && b.Status == models.SoloStatusRunning
	})
}

func setGrants(t *testing.T, s *SoloService, grants ...string) {
	t.Helper()
	a, _ := s.agents.Get("agentA")
	a.Capabilities = &models.AgentCapabilities{Tools: grants}
	if err := soloFixtureAgentCatalog(s).Save(a); err != nil {
		t.Fatal(err)
	}
}

func TestProposalDenialCancellationAndExpiry(t *testing.T) {
	s, source := readySource(t)
	ctx := t.Context()
	propose := func() (Proposal, error) {
		return s.Propose(ctx, "alice", source.ID, ProposalInput{Kind: models.ProposalHandoff, AgentName: "agentA"})
	}
	p, err := propose()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.CancelProposal(ctx, "alice", source.ID, p.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.ConfirmProposal(ctx, "alice", source.ID, p.ID, ProposalEdits{}); err == nil {
		t.Fatal("cancelled proposal accepted")
	}
	q, err := propose()
	if err != nil {
		t.Fatal(err)
	}
	if err := s.db.Model(&models.SessionProposal{}).Where("id = ?", q.ID).Update("expires_at", time.Now().Add(-time.Minute)).Error; err != nil {
		t.Fatal(err)
	}
	if _, err := s.ConfirmProposal(ctx, "alice", source.ID, q.ID, ProposalEdits{}); err == nil {
		t.Fatal("expired proposal accepted")
	}
	call := func(token, tool string, args map[string]any) (string, error) {
		return s.ProposeTool(ctx, source.ID, token, tool, args)
	}
	setGrants(t, s, "agent_handoff")
	args := map[string]any{"agentName": "agentA", "prompt": "inspect"}
	if _, err := call("fake", "agent_handoff", args); err == nil {
		t.Fatal("accepted wrong token")
	}
	if _, err := call(source.ToolToken, "workspace_create", map[string]any{"name": "bad"}); err == nil {
		t.Fatal("created without grant")
	}
	if _, err := call(source.ToolToken, "agent_handoff", map[string]any{"agentName": "agentA", "workspace": map[string]string{"name": "bad"}}); err == nil {
		t.Fatal("escalated create")
	}
	result, err := call(source.ToolToken, "agent_handoff", args)
	if err != nil {
		t.Fatal(err)
	}
	var out Proposal
	if err := json.Unmarshal([]byte(result), &out); err != nil {
		t.Fatal(err)
	}
	setGrants(t, s)
	if _, err := s.ConfirmProposal(ctx, "alice", source.ID, out.ID, ProposalEdits{}); err == nil {
		t.Fatal("honored revoked grant")
	}
	rows, err := s.List(ctx, "alice", "")
	if err != nil || len(rows) != 1 {
		t.Fatalf("unexpected session: %d %v", len(rows), err)
	}
}

type partialSpace struct {
	folderapi.Service
	ready  bool
	calls  map[string]folderapi.SpaceInput
	source *models.SoloSession
}

func (f *partialSpace) CreateSpace(_ context.Context, _, _ string, in folderapi.SpaceInput) (folderapi.Space, error) {
	f.calls[in.RequestID] = in
	return folderapi.Space{ID: "child", Ready: f.ready}, nil
}
func (f *partialSpace) Resolve(ctx context.Context, user, folder, space string) (folderapi.Location, error) {
	if space == "child" {
		return folderapi.Location{FolderID: folder, SpaceID: space, Ready: f.ready, Dir: ".grasp-spaces/child"}, nil
	}
	return f.Service.Resolve(ctx, user, folder, space)
}
func TestCombinedProposalRetriesOnlyTheClaimedWorkspace(t *testing.T) {
	s, source := readySource(t)
	f := &partialSpace{Service: s.folders, source: source, calls: map[string]folderapi.SpaceInput{}}
	s.folders = f
	setGrants(t, s, "agent_handoff", "workspace_create")
	call := func(tool string, args map[string]any) string {
		out, err := s.ProposeTool(t.Context(), source.ID, source.ToolToken, tool, args)
		if err != nil {
			t.Fatal(err)
		}
		var p Proposal
		if err := json.Unmarshal([]byte(out), &p); err != nil {
			t.Fatal(err)
		}
		return p.ID
	}
	space := call("workspace_create", map[string]any{"name": "new branch", "branch": "fix"})
	handoff := call("agent_handoff", map[string]any{"agentName": "agentA", "workspaceProposalId": space, "prompt": "review"})
	confirm := func() Proposal {
		row, err := s.ConfirmProposal(t.Context(), "alice", source.ID, handoff, ProposalEdits{})
		if err != nil {
			t.Fatal(err)
		}
		return row
	}
	if len(f.calls) != 0 {
		t.Fatal("creation before approval")
	}
	if p := confirm(); p.State != models.ProposalPending || p.SpaceID != "child" || p.TargetSessionID != "" {
		t.Fatal("started after partial failure")
	}
	f.ready = true
	p := confirm()
	if p.TargetSessionID == "" || p.TargetSessionID != confirm().TargetSessionID || p.SpaceID != "child" || p.State != models.ProposalAccepted || len(f.calls) != 1 || f.calls[space].ParentID != source.SpaceID {
		t.Fatal("retry changed workspace identity")
	}
}

func TestLinkedHandoffsRequireTheSameWorkspaceDecision(t *testing.T) {
	s, source := readySource(t)
	f := &partialSpace{Service: s.folders, source: source, calls: map[string]folderapi.SpaceInput{}}
	s.folders = f
	setGrants(t, s, "agent_handoff", "workspace_create")
	ctx := t.Context()
	propose := func(in ProposalInput) Proposal {
		t.Helper()
		p, err := s.newProposal(ctx, source, in, true)
		if err != nil {
			t.Fatal(err)
		}
		return p
	}
	workspace := propose(ProposalInput{Kind: models.ProposalWorkspace, Workspace: &folderapi.SpaceInput{Name: "feature", Branch: "original"}})
	input := ProposalInput{Kind: models.ProposalHandoff, AgentName: source.AgentName, WorkspaceProposalID: workspace.ID}
	first, second := propose(input), propose(input)
	approve := func(p Proposal, name string) (Proposal, error) {
		return s.ConfirmProposal(ctx, source.UserID, source.ID, p.ID, ProposalEdits{Workspace: &folderapi.SpaceInput{Name: "feature", Branch: name}})
	}
	// Both reviews began while the workspace was open to editing.
	stale := second
	if err := (ProposalEdits{Workspace: &folderapi.SpaceInput{Name: "feature", Branch: "branch-b"}}).apply(&stale, source); err != nil {
		t.Fatal(err)
	}
	if err := s.checkLinkedWorkspace(ctx, source, stale); err != nil {
		t.Fatal(err)
	}
	if got, err := approve(first, "branch-a"); err != nil || got.State != models.ProposalPending || got.SpaceID != "child" {
		t.Fatalf("failed to checkpoint the workspace: %+v %v", got, err)
	}
	if _, err := approve(second, "branch-b"); err == nil {
		t.Fatal("shared a partial checkout with a different branch")
	}
	f.ready = true
	a, err := approve(first, "branch-a")
	if err != nil || a.State != models.ProposalAccepted || a.TargetSessionID == "" {
		t.Fatalf("failed to complete first handoff: %+v %v", a, err)
	}
	// Model a second tab entering preparation just after the winner committed.
	if id, ready, err := s.prepareWorkspace(ctx, source, stale); err == nil || ready || id != "" {
		t.Fatal("a concurrent decision replaced the reviewed workspace")
	}
	if _, err := approve(second, "branch-b"); err == nil {
		t.Fatal("used branch A for a handoff approved for branch B")
	}
	if rows, err := s.List(ctx, source.UserID, ""); err != nil || len(rows) != 2 {
		t.Fatalf("stale review created a target: %d sessions, %v", len(rows), err)
	}
	b, err := approve(second, "branch-a")
	if err != nil || b.State != models.ProposalAccepted || b.TargetSessionID == "" || b.TargetSessionID == a.TargetSessionID || b.SpaceID != a.SpaceID {
		t.Fatalf("matching review failed: %+v %v", b, err)
	}
	if len(f.calls) != 1 || f.calls[workspace.ID].Branch != "branch-a" {
		t.Fatalf("changed checkout decision: %+v", f.calls)
	}
}
