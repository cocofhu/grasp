package session

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/cocofhu/grasp/internal/databasetest"
	conversationopsapi "github.com/cocofhu/grasp/plugins/agent-loop/execution/api"
	conversationapi "github.com/cocofhu/grasp/plugins/conversation/records/api"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/chatref"
	messageapi "github.com/cocofhu/grasp/plugins/conversation/records/api/message"
	projects "github.com/cocofhu/grasp/plugins/projects/workspaces"
	projectapi "github.com/cocofhu/grasp/plugins/projects/workspaces/api"
	"github.com/cocofhu/grasp/plugins/projects/workspaces/api/membership"
	"github.com/cocofhu/grasp/plugins/storage/blob"
	"github.com/cocofhu/grasp/plugins/storage/database"
	config "github.com/cocofhu/grasp/plugins/storage/settings"
	"github.com/cocofhu/grasp/plugins/usage/api/tokens"
	"github.com/cocofhu/grasp/plugins/usage/api/usageinput"
)

func grantProjectChat(t *testing.T, s *Service, p string, enabled bool) {
	t.Helper()
	project := s.projects.(*projects.Service)
	ctx := t.Context()
	roster, err := project.Members(ctx, "alice", p)
	if err != nil {
		t.Fatal(err)
	}
	_, err = project.ChangeMember(ctx, "alice", p, "", membership.Change{Username: "bob", Role: membership.Developer, Execution: enabled, Revision: roster.Revision})
	if err != nil {
		t.Fatal(err)
	}
}

func sharedChatFixture(t *testing.T) (*Service, *conversationapi.Session, *ConversationView) {
	t.Helper()
	s, old := readySource(t)
	return s, old, grantSharedChat(t, s, old)
}

func grantSharedChat(t *testing.T, s *Service, old *conversationapi.Session) *ConversationView {
	t.Helper()
	project := s.projects.(*projects.Service)
	project.SetMemberHooks(func(_ context.Context, user string) error {
		if user == "alice" || user == "bob" {
			return nil
		}
		return errors.New("inactive")
	}, func(context.Context, string, string, string, string) error { return nil })
	grantProjectChat(t, s, old.ProjectID, true)
	in := conversationopsapi.CreateInput{ProjectID: old.ProjectID, RequestID: uuid.NewString(), AgentName: "agentA", Title: "Design"}
	row, err := s.Create(t.Context(), "bob", in)
	if err != nil {
		t.Fatal(err)
	}
	if row.UserID != "alice" || row.SandboxID != old.SandboxID || !messageapi.IsProjectChat(row.ID) {
		t.Fatalf("incorrect execution scope: %s/%d/%s", row.UserID, row.SandboxID, row.ID)
	}
	retry, err := s.Create(t.Context(), "bob", in)
	if err != nil || retry.ID != row.ID {
		t.Fatalf("creation retry: %v", err)
	}
	return row
}

type projectReplyChat struct{ *gateChat }

func (g projectReplyChat) ChatWithTimeout(ctx context.Context, sandbox uint, text string, images []blob.PromptImage, timeout time.Duration, exec *messageapi.ChatExecution, onEvent func(json.RawMessage)) (*tokens.TokenUsage, tokens.TokenUsageByModel, error) {
	usage, models, err := g.gateChat.ChatWithTimeout(ctx, sandbox, text, images, timeout, exec, onEvent)
	if err == nil {
		onEvent(conversationChunk(uuid.NewString(), "agent_message_chunk", "complete"))
	}
	return usage, models, err
}

func TestProjectChatDelegationAndHistory(t *testing.T) {
	s, old, row := sharedChatFixture(t)
	ctx := t.Context()
	peer, _ := newSiblingController(t, s)
	peer.RestoreQueuedTurns()
	gate := newGateChat(true)
	defer gate.release()
	s.SetChatterForTest(projectReplyChat{gate})
	for _, user := range []string{"bob", "alice"} {
		r, err := peer.SessionRecord(row.ID, user)
		if err != nil || !r.Shared {
			t.Fatalf("%s: %v, shared=%v", user, err, r.Shared)
		}
		list, err := peer.List(ctx, user, "")
		if err != nil || !slices.ContainsFunc(list, func(c ConversationView) bool { return c.ID == row.ID }) {
			t.Fatalf("list %s: %v, %d", user, err, len(list))
		}
		if user == "bob" && len(list) != 1 {
			t.Fatalf("private history listed for member: %d", len(list))
		}
	}
	if _, err := peer.SessionRecord(old.ID, "bob"); err == nil {
		t.Fatal("old chat was implicitly shared")
	}
	if _, err := peer.SessionRecord(row.ID, "other"); err == nil {
		t.Fatal("non-member accessed team chat")
	}
	if _, err := s.DeleteChats(ctx, row.ID, "bob"); err == nil {
		t.Fatal("member deletion")
	}
	if _, err := s.QueueTurn(row.ID, "bob", conversationopsapi.TurnInput{ClientMessageID: uuid.NewString(), Text: "pin", References: []chatref.ReferenceInput{{Kind: "conversation", Target: "missing"}}}); err == nil {
		t.Fatal("member referenced a missing chat")
	}
	input := conversationopsapi.TurnInput{ClientMessageID: uuid.NewString(), Text: "start"}
	a, err := s.QueueTurn(row.ID, "bob", input)
	if err != nil {
		t.Fatal(err)
	}
	waitFor(t, "member dispatch", gate.started)
	if _, err := s.QueueTurn(row.ID, "alice", input); err == nil {
		t.Fatal("different user adopted receipt")
	}
	retry, err := s.QueueTurn(row.ID, "bob", input)
	if err != nil || a.UserMsgID != retry.UserMsgID {
		t.Fatalf("duplicate submission %v", err)
	}
	b, err := s.QueueTurn(row.ID, "alice", conversationopsapi.TurnInput{ClientMessageID: uuid.NewString(), Text: "continue"})
	if err != nil {
		t.Fatal(err)
	}
	if gate.count() != 1 {
		t.Fatal("two users dispatched at once")
	}
	gate.release()
	waitFor(t, "both turns", func() bool {
		states, e := peer.TurnStates(ctx, row.ID, "bob", []string{a.UserMsgID, b.UserMsgID})
		return e == nil && states[a.UserMsgID] == conversationapi.TurnSucceeded && states[b.UserMsgID] == conversationapi.TurnSucceeded
	})
	if gate.count() != 2 {
		t.Fatal("incorrect dispatch count")
	}
	page, err := peer.MessagePage(row.ID, "bob", "", 30)
	if err != nil || len(page.Messages) != 4 || page.Messages[0].Sender != "bob" || page.Messages[2].Sender != "alice" {
		t.Fatalf("senders: %v, %+v", err, page)
	}
	grantProjectChat(t, s, row.ProjectID, false)
	if _, err := peer.MessagePage(row.ID, "bob", "", 30); err == nil {
		t.Fatal("read after revocation")
	}
	if _, err := s.QueueTurn(row.ID, "bob", input); err == nil {
		t.Fatal("retry after revocation")
	}
	if _, err := peer.Get(ctx, row.ID, "alice"); err != nil {
		t.Fatal(err)
	}
}

func TestProjectChatSearchRespectsMembership(t *testing.T) {
	s, private, shared := sharedChatFixture(t)
	ctx := t.Context()
	s.SetChatterForTest(projectReplyChat{newGateChat(false)})
	const query = "launch checklist"
	for _, id := range []string{private.ID, shared.ID} {
		turn, err := s.QueueTurn(id, "alice", conversationopsapi.TurnInput{ClientMessageID: uuid.NewString(), Text: query})
		if err != nil {
			t.Fatal(err)
		}
		waitFor(t, "published turn", func() bool {
			states, err := s.TurnStates(ctx, id, "alice", []string{turn.UserMsgID})
			return err == nil && states[turn.UserMsgID] == conversationapi.TurnSucceeded
		})
	}
	peer, _ := newSiblingController(t, s)
	hits, err := peer.SearchMessages(ctx, "bob", shared.ProjectID, query, "")
	if err != nil || len(hits.Matches) == 0 {
		t.Fatalf("shared search = %+v, %v", hits, err)
	}
	for _, hit := range hits.Matches {
		if hit.SessionID != shared.ID {
			t.Fatalf("private result for member: %s", hit.SessionID)
		}
	}
	grantProjectChat(t, s, shared.ProjectID, false)
	hits, err = peer.SearchMessages(ctx, "bob", shared.ProjectID, query, "")
	if err != nil || len(hits.Matches) != 0 {
		t.Fatalf("search after revocation = %+v, %v", hits, err)
	}
}

func TestProjectChatRevokedWaiterAndUsage(t *testing.T) {
	s, old, row := sharedChatFixture(t)
	ctx := t.Context()
	gate := newGateChat(true)
	defer gate.release()
	s.SetChatterForTest(gate)
	if _, err := s.QueueTurn(row.ID, "alice", conversationopsapi.TurnInput{ClientMessageID: uuid.NewString(), Text: "running"}); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "owner dispatch", gate.started)
	b, err := s.QueueTurn(row.ID, "bob", conversationopsapi.TurnInput{ClientMessageID: uuid.NewString(), Text: "waiting"})
	if err != nil {
		t.Fatal(err)
	}
	report := usageinput.Report{ID: uuid.NewString(), Source: tokens.TokenLedgerSourceConversation, Status: tokens.TokenLedgerStatusOK, Phase: tokens.TokenLedgerPhaseChat, SessionID: row.ID, SandboxID: row.SandboxID, At: time.Now(), Usage: &tokens.TokenUsage{InputTokens: 13, OutputTokens: 5}}
	s.usage.Report(ctx, report)
	s.usage.Report(ctx, report)
	other, err := s.Create(ctx, "alice", conversationopsapi.CreateInput{ProjectID: row.ProjectID, RequestID: uuid.NewString(), AgentName: "agentA", Title: "Review"})
	if err != nil {
		t.Fatal(err)
	}
	for _, session := range []string{old.ID, other.ID} {
		report.ID, report.SessionID = uuid.NewString(), session
		s.usage.Report(ctx, report)
	}
	private, err := s.TaskInfo(ctx, old.ID, "alice")
	if err != nil || private.ProjectUsage != nil || private.Usage.Total != 18 {
		t.Fatalf("private usage: %+v %v", private, err)
	}
	for _, actor := range []string{"alice", "bob"} {
		info, err := s.TaskInfo(ctx, row.ID, actor)
		if err != nil || info.Usage.Total != 18 || info.ProjectUsage == nil || info.ProjectUsage.Total != 36 {
			t.Fatalf("shared usage for %s: %+v %v", actor, info, err)
		}
	}
	grantProjectChat(t, s, old.ProjectID, false)
	gate.release()
	waitFor(t, "revoked input settled", func() bool {
		view, e := s.Get(ctx, row.ID, "alice")
		return e == nil && !view.Busy && view.Waiting == 0
	})
	state, err := s.TurnStates(ctx, row.ID, "alice", []string{b.UserMsgID})
	if err != nil || gate.count() != 1 || state[b.UserMsgID] != conversationapi.TurnStopped {
		t.Fatalf("revoked turn: %v %+v calls=%d", err, state, gate.count())
	}
	if _, err := s.TaskInfo(ctx, row.ID, "bob"); err == nil {
		t.Fatal("usage report still accessible")
	}
}

// Both controllers read the database directly. No removal notification is sent.
func TestProjectChatRevokeDuringExecution(t *testing.T) {
	s, _, row := sharedChatFixture(t)
	peer, _ := newSiblingController(t, s)
	gate := newGateChat(true)
	defer gate.release()
	s.SetChatterForTest(projectReplyChat{gate})
	ack, err := s.QueueTurn(row.ID, "bob", conversationopsapi.TurnInput{ClientMessageID: uuid.NewString(), Text: "work"})
	if err != nil {
		t.Fatal(err)
	}
	waitFor(t, "active member turn", gate.started)
	grantProjectChat(t, peer, row.ProjectID, false)
	waitFor(t, "member cancellation without a wakeup", func() bool {
		states, err := s.TurnStates(t.Context(), row.ID, "alice", []string{ack.UserMsgID})
		return err == nil && states[ack.UserMsgID] == conversationapi.TurnStopped
	})
	if _, err := s.SessionRecord(row.ID, "bob"); err == nil {
		t.Fatal("a revoked user retained access to the stopped turn")
	}
}

// Test persistence and accounting on the same database engines as production.
func TestProjectChatDatabaseGrants(t *testing.T) {
	for _, tc := range []struct {
		driver config.DatabaseDriver
		dsn    func(*testing.T) string
	}{{config.DatabaseDriverPostgres, databasetest.PostgresDSN}, {config.DatabaseDriverMySQL, databasetest.MySQLDSN}} {
		t.Run(string(tc.driver), func(t *testing.T) {
			db, err := databasetest.OpenWithFiles(config.DatabaseConfig{Driver: tc.driver, DSN: tc.dsn(t)}, t.TempDir())
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = database.Close(db) })
			server, port := fakeACPServer(t)
			t.Cleanup(server.Close)
			s, _, _, _, _ := openConversationFixture(t, db, port, 1, nil)
			s, old := readySourceOn(t, s)
			row := grantSharedChat(t, s, old)
			gate := newGateChat(false)
			s.SetChatterForTest(projectReplyChat{gate})
			if _, err := s.QueueTurn(row.ID, "bob", conversationopsapi.TurnInput{ClientMessageID: uuid.NewString(), Text: "measure"}); err != nil {
				t.Fatal(err)
			}
			waitFor(t, "shared reply", func() bool {
				page, err := s.MessagePage(row.ID, "alice", "", 10)
				return err == nil && len(page.Messages) == 2 && page.Messages[0].Sender == "bob"
			})
			for _, id := range []string{old.ID, row.ID} {
				s.usage.Report(t.Context(), usageinput.Report{ID: uuid.NewString(), Source: tokens.TokenLedgerSourceConversation, Status: tokens.TokenLedgerStatusOK, Phase: tokens.TokenLedgerPhaseChat, SessionID: id, SandboxID: row.SandboxID, At: time.Now(), Usage: &tokens.TokenUsage{InputTokens: 8}})
			}
			info, err := s.TaskInfo(t.Context(), row.ID, "bob")
			if err != nil || info.ProjectUsage == nil || info.ProjectUsage.Total != 8 {
				t.Fatalf("project aggregate: %+v %v", info, err)
			}
			grantProjectChat(t, s, row.ProjectID, false)
			if _, err := s.SessionRecord(row.ID, "bob"); err == nil {
				t.Fatal("read after revocation")
			}
		})
	}
}

func TestProjectChatAudiencePrecondition(t *testing.T) {
	s, old, team := sharedChatFixture(t)
	ctx := t.Context()
	before, err := s.List(ctx, "alice", "")
	if err != nil {
		t.Fatal(err)
	}
	in := conversationopsapi.CreateInput{ProjectID: old.ProjectID, RequestID: uuid.NewString(), AgentName: "agentA", ExpectedShared: new(false)}
	if _, err := s.Create(ctx, "alice", in); !errors.Is(err, projectapi.ErrSharingChanged) {
		t.Fatalf("stale private draft: %v", err)
	}
	if after, err := s.List(ctx, "alice", ""); err != nil || len(before) != len(after) {
		t.Fatalf("unexpected chat after conflict: %d %v", len(after), err)
	}
	in.ExpectedShared = new(true)
	created, err := s.Create(ctx, "alice", in)
	if err != nil || !messageapi.IsProjectChat(created.ID) {
		t.Fatalf("confirmed sharing: %v", err)
	}
	grantProjectChat(t, s, old.ProjectID, false)
	retry, err := s.Create(ctx, "alice", in)
	if err != nil || retry.ID != created.ID {
		t.Fatalf("retry must return the original receipt: %v", err)
	}
	in.RequestID = uuid.NewString()
	if _, err := s.Create(ctx, "alice", in); !errors.Is(err, projectapi.ErrSharingChanged) {
		t.Fatalf("stale shared draft: %v", err)
	}
	in.ParentSessionID = team.ID
	side, err := s.Create(ctx, "alice", in)
	if err != nil || !messageapi.IsProjectChat(side.ID) {
		t.Fatalf("side chat must follow its parent: %v", err)
	}
}

func TestProjectChatDraftWorkspacePrecondition(t *testing.T) {
	s, old, _ := sharedChatFixture(t)
	ctx := t.Context()
	in := projectapi.SpaceInput{RequestID: uuid.NewString(), Name: "Draft first line", ExpectedShared: new(false)}
	if _, err := s.projects.CreateSpace(ctx, "alice", old.ProjectID, in); !errors.Is(err, projectapi.ErrSharingChanged) {
		t.Fatalf("stale workspace audience: %v", err)
	}
	list, err := s.projects.List(ctx, "alice")
	if err != nil || len(list) != 1 || len(list[0].Spaces) != 1 {
		t.Fatalf("stale workspace name was published: %v", err)
	}
	in.ExpectedShared = new(true)
	space, err := s.projects.CreateSpace(ctx, "alice", old.ProjectID, in)
	if err != nil {
		t.Fatal(err)
	}
	grantProjectChat(t, s, old.ProjectID, false)
	in.ExpectedShared = new(false)
	retry, err := s.projects.CreateSpace(ctx, "alice", old.ProjectID, in)
	if err != nil || retry.ID != space.ID {
		t.Fatalf("a re-confirmed retry should reuse its workspace: %v", err)
	}
}
