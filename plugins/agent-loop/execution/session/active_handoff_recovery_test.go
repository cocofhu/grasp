//go:build linux || darwin || freebsd

package session

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"testing"
	"time"

	"github.com/cocofhu/grasp/internal/databasetest"
	conversationopsapi "github.com/cocofhu/grasp/plugins/agent-loop/execution/api"
	conversationapi "github.com/cocofhu/grasp/plugins/conversation/records/api"
	conversationschema "github.com/cocofhu/grasp/plugins/conversation/records/schema"
	"github.com/cocofhu/grasp/plugins/projects/repositories"
	projects "github.com/cocofhu/grasp/plugins/projects/workspaces"
	"github.com/cocofhu/grasp/plugins/sandbox/gateway"
	"github.com/cocofhu/grasp/plugins/sandbox/gateway/sandboxtest"
	"github.com/cocofhu/grasp/plugins/storage/database"
	config "github.com/cocofhu/grasp/plugins/storage/settings"
	"github.com/cocofhu/grasp/plugins/usage/ledgertest"
)

type exitPublisherAtWake struct{ ConversationResidents }

func (g exitPublisherAtWake) Wake(context.Context, uint) error {
	// Only the test subprocess reaches this point. The worker has activated
	// the head, but it has not sent anything to the guest.
	os.Exit(43)
	return nil
}

func handoffSource(t *testing.T, dsn, files string) (*Service, *conversationapi.Session) {
	t.Helper()
	db, err := databasetest.OpenWithFiles(config.DatabaseConfig{Driver: config.DatabaseDriverPostgres, DSN: dsn}, files)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = database.Close(db) })
	acp, port := fakeACPServer(t)
	t.Cleanup(acp.Close)
	owner, _, _, _, _ := openConversationFixture(t, db, port, 1, nil)
	return readySourceOn(t, owner)
}

func TestPeriodicRecoveryAfterHandoffWorkerExit(t *testing.T) {
	args := legacyTask{AgentName: "agentA", Prompt: "review", RequestID: "handoff-crash"}
	if dsn := os.Getenv("GRASP_TEST_EXIT_HANDOFF_DB"); dsn != "" {
		stub, _ := handoffSource(t, os.Getenv("GRASP_TEST_EXIT_HANDOFF_STUB"), t.TempDir())
		setGrants(t, stub, "send_message")
		db, err := databasetest.OpenWithFiles(config.DatabaseConfig{Driver: config.DatabaseDriverPostgres, DSN: dsn}, os.Getenv("GRASP_TEST_EXIT_HANDOFF_FILES"))
		if err != nil {
			t.Fatal(err)
		}
		sb := NewSandboxService(sandboxtest.ResidentStores(db), stub.sbx.(*conversationFixtureResident).Manager(), nil, SandboxOptions{
			MCPEndpoint: func() string { return "http://mcp.local" }, IdleTTL: time.Minute, Max: 1,
			BridgeReady:  func(context.Context, *gateway.Sandbox) error { return nil },
			ModelBinding: sandboxTestModelResolver,
		}, ledgertest.Writer(db))
		old := New(db, exitPublisherAtWake{sb}, stub.agents, stub.repositories)
		old.SetProjects(projects.New(db, repositories.New(db, nil, nil), nil, nil), sb)
		old.SetChatterForTest(newRestoreChat(false))
		src, err := old.Load(os.Getenv("GRASP_TEST_EXIT_HANDOFF_SOURCE"))
		if err != nil {
			t.Fatal(err)
		}
		seedLegacyTurn(t, old, src, args)
		time.Sleep(4 * time.Second)
		t.Fatal("worker did not start")
	}
	// The parent owns both schemas because the publisher exits without cleanup.
	dsn, files := databasetest.PostgresDSN(t), t.TempDir()
	seed, src := handoffSource(t, dsn, files)
	setGrants(t, seed, "send_message")
	b, _ := newSiblingController(t, seed)
	agent := newRestoreChat(false)
	b.SetChatterForTest(agent)
	b.RecoverSessions(t.Context())
	cmd := exec.CommandContext(t.Context(), os.Args[0], "-test.run=^TestPeriodicRecoveryAfterHandoffWorkerExit$", "-test.v")
	cmd.Env = append(os.Environ(),
		"GRASP_TEST_EXIT_HANDOFF_DB="+dsn,
		"GRASP_TEST_EXIT_HANDOFF_STUB="+databasetest.PostgresDSN(t),
		"GRASP_TEST_EXIT_HANDOFF_FILES="+files,
		"GRASP_TEST_EXIT_HANDOFF_SOURCE="+src.ID,
		"TMPDIR="+t.TempDir(),
	)
	out, err := cmd.CombinedOutput()
	var exit *exec.ExitError
	if !errors.As(err, &exit) || exit.ExitCode() != 43 {
		t.Fatalf("unexpected publisher result %v: %s", err, out)
	}
	var msg conversationschema.ConversationMessage
	if err := seed.db.Where("role = ?", "user").Take(&msg).Error; err != nil {
		t.Fatal(err)
	}
	id := msg.SessionID
	head, err := b.runtime.PendingStore().ReadQueue(t.Context(), id, true)
	if err != nil || len(head) != 1 {
		t.Fatal("missing activated turn", err)
	}
	var q conversationTurn
	if err := json.Unmarshal(head[0].Payload, &q); err != nil {
		t.Fatal(err)
	}
	if saved, ok := q.RecordedInput(); !ok || saved.ID != msg.ID || saved.ContextID != msg.ContextID {
		t.Fatalf("lost recorded input: %+v", saved)
	}
	if n, a := pendingTurnCount(t, b, id); n != 1 || a != 1 {
		t.Fatalf("not activated %d/%d", n, a)
	}
	b.RecoverSessions(t.Context())
	if queue := b.findQueue(id); queue != nil {
		t.Fatal("early takeover before lease expiry")
	}
	leaveAbandonedHead(t, b, id)
	for range 3 {
		b.RecoverSessions(t.Context())
	}
	queue := b.findQueue(id)
	if queue == nil {
		t.Fatal("no takeover after publisher exit")
	}
	waitFor(t, "successor drained the queue", queue.Idle)
	retry := seedLegacyTurn(t, b, src, args)
	if retry.TargetSessionID != id || !retry.Ready {
		t.Fatalf("retry lost committed session: %+v", retry)
	}
	assertCompletedHandoff(t, b, id, src.UserID, "review", agent.seen())
	if _, err := b.QueueTurn(id, src.UserID, conversationopsapi.TurnInput{Text: "followup", ClientMessageID: "followup"}); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "follow-up completed", queue.Idle)
	if seen := agent.seen(); len(seen) != 2 || seen[1] != "followup" {
		t.Fatalf("unexpected executions %v", seen)
	}
}

func TestPeriodicRecoveryLeavesLiveHandoffAtWake(t *testing.T) {
	seed, src := readySource(t)
	setGrants(t, seed, "send_message")
	peer, _ := newSiblingController(t, seed)
	observer := newRestoreChat(false)
	peer.SetChatterForTest(observer)
	peer.RecoverSessions(t.Context())
	gate := &pausedHandoff{seed.sbx, make(chan struct{}), make(chan struct{})}
	owner := New(seed.db, gate, seed.agents, seed.repositories)
	owner.SetProjects(seed.projects, seed.env)
	agent := newRestoreChat(false)
	owner.SetChatterForTest(agent)
	target := seedLegacyTurn(t, owner, src, legacyTask{AgentName: "agentA", Prompt: "review", RequestID: "live"})
	select {
	case <-gate.entered:
	case <-time.After(5 * time.Second):
		close(gate.release)
		t.Fatal("owner failed to activate")
	}
	for range 3 {
		peer.RecoverSessions(t.Context())
	}
	close(gate.release)
	waitFor(t, "owner completed", owner.findQueue(target.TargetSessionID).Idle)
	if peer.findQueue(target.TargetSessionID) != nil || len(observer.seen()) != 0 {
		t.Fatal("periodic scan claimed a live worker")
	}
	assertCompletedHandoff(t, owner, target.TargetSessionID, src.UserID, "review", agent.seen())
}
