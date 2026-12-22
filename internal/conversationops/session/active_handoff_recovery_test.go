//go:build linux || darwin || freebsd

package session

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"gorm.io/driver/sqlite"
	"gorm.io/gorm"

	conversationschema "github.com/cocofhu/grasp/plugins/conversation/records/schema"
	conversationopsapi "github.com/cocofhu/grasp/internal/conversationops/api"
	"github.com/cocofhu/grasp/internal/gateway"
	"github.com/cocofhu/grasp/internal/projects"
	"github.com/cocofhu/grasp/internal/repositories"
	"github.com/cocofhu/grasp/plugins/identity/usage/ledgertest"
	"github.com/cocofhu/grasp/plugins/storage/filestore"
)

type exitPublisherAtWake struct{ ConversationResidents }

func (g exitPublisherAtWake) Wake(context.Context, uint) error {
	// Only the test subprocess reaches this point. The worker has activated
	// the head, but it has not sent anything to the guest.
	os.Exit(43)
	return nil
}

func TestPeriodicRecoveryAfterHandoffWorkerExit(t *testing.T) {
	args := map[string]any{"agentName": "agentA", "prompt": "review", "requestId": "handoff-crash"}
	if file := os.Getenv("GRASP_TEST_EXIT_HANDOFF_DB"); file != "" {
		stub, _ := readySource(t)
		setGrants(t, stub, "agent_handoff")
		db, err := gorm.Open(sqlite.Open(file+"?_busy_timeout=5000&_journal_mode=WAL"), &gorm.Config{})
		if err != nil {
			t.Fatal(err)
		}
		if err := filestore.Attach(db, filepath.Join(filepath.Dir(file), "payloads")); err != nil {
			t.Fatal(err)
		}
		sb := NewSandboxService(db, stub.sbx.(*conversationFixtureResident).Manager(), conversationFixtureAgentCatalog(stub), nil, SandboxOptions{
			MCPEndpoint: "http://mcp.local", IdleTTL: time.Minute, Max: 1,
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
		runWorkspaceTool(t, old, src, "agent_handoff", args)
		time.Sleep(4 * time.Second)
		t.Fatal("worker did not start")
	}
	seed, src := readySource(t)
	setGrants(t, seed, "agent_handoff")
	b, _ := newSiblingController(t, seed)
	agent := newRestoreChat(false)
	b.SetChatterForTest(agent)
	b.RecoverSessions(t.Context())
	var path string
	if err := seed.db.Raw("SELECT file FROM pragma_database_list WHERE name = 'main'").Scan(&path).Error; err != nil || path == "" {
		t.Fatal(err, path)
	}
	cmd := exec.CommandContext(t.Context(), os.Args[0], "-test.run=^TestPeriodicRecoveryAfterHandoffWorkerExit$", "-test.v")
	cmd.Env = append(os.Environ(), "GRASP_TEST_EXIT_HANDOFF_DB="+path, "GRASP_TEST_EXIT_HANDOFF_SOURCE="+src.ID, "TMPDIR="+t.TempDir())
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
	if err := json.Unmarshal(head[0].Payload, &q); err != nil || q.HandoffContextID == nil {
		t.Fatal("handoff lost its pre-dispatch marker", err)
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
	retry := runWorkspaceTool(t, b, src, "agent_handoff", args)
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
	setGrants(t, seed, "agent_handoff")
	peer, _ := newSiblingController(t, seed)
	observer := newRestoreChat(false)
	peer.SetChatterForTest(observer)
	peer.RecoverSessions(t.Context())
	gate := &pausedHandoff{seed.sbx, make(chan struct{}), make(chan struct{})}
	owner := New(seed.db, gate, seed.agents, seed.repositories)
	owner.SetProjects(seed.projects, seed.env)
	agent := newRestoreChat(false)
	owner.SetChatterForTest(agent)
	target := runWorkspaceTool(t, owner, src, "agent_handoff", map[string]any{"agentName": "agentA", "prompt": "review", "requestId": "live"})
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
