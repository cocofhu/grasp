package session

import (
	"encoding/json"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/cocofhu/grasp/internal/databasetest"
	"github.com/cocofhu/grasp/internal/plugintest"
	turnqueue "github.com/cocofhu/grasp/plugins/conversation/queue"
	messageapi "github.com/cocofhu/grasp/plugins/conversation/records/api/message"
	conversationturn "github.com/cocofhu/grasp/plugins/conversation/records/api/turn"
	"github.com/cocofhu/grasp/plugins/sandbox/gateway"
	"github.com/cocofhu/grasp/plugins/storage/database"
	config "github.com/cocofhu/grasp/plugins/storage/settings"
)

type actionRun struct {
	fixture               *actionFixture
	owner, peer           *Service
	cfg                   config.DatabaseConfig
	project, key, a, b, c string
}

func runAction(t *testing.T, outcome messageapi.ToolCallStatus, readOnly bool) *actionRun {
	t.Helper()
	return runActionFixture(t, newActionFixture(t, outcome, readOnly))
}

func runActionFixture(t *testing.T, f *actionFixture) *actionRun {
	t.Helper()
	cfg := config.DatabaseConfig{Driver: config.DatabaseDriverPostgres, DSN: databasetest.PostgresDSN(t)}
	t.Setenv("GRASP_TEST_S3", databasetest.S3Server(t).Endpoint)
	s, _, _, db, _ := openConversationFixture(t, openActionDB(t, cfg), f.port, 1, nil)
	cache := plugintest.OpenQueueRedis(t, databasetest.RedisURL(), database.TenantID(db))
	store := s.runtime.PendingStore().WithWakeups(cache).WithDeltas(cache)
	s.runtime = s.newConversationRuntime(store, turnqueue.NewExecutionRecords(db).Interrupted)
	t.Cleanup(s.StopQueueEdits)
	r := &actionRun{fixture: f, owner: s, cfg: cfg, project: testProject(t, s, nil)}
	r.key = actionChat(t, s, r.project)
	r.peer = actionPeer(t, s, cfg)
	r.awaitDelivery(t)
	r.b = actionEnqueue(t, s, r.key, "B")
	r.c = actionEnqueue(t, s, r.key, "C")
	leaveAbandonedHead(t, s, r.key)
	r.peer.RestoreQueuedTurns()
	close(f.disconnect)
	waitFor(t, "adopt original worker", func() bool { return f.observes.Load() >= 3 || len(f.operations()) > 1 })
	r.assertPending(t, true)
	close(f.finish)
	waitFor(t, "original controller retired", s.findQueue(r.key).Idle)
	waitFor(t, "peer retired", r.peer.findQueue(r.key).Idle)
	return r
}

func (r *actionRun) assertPending(t *testing.T, active bool) {
	t.Helper()
	rows, err := r.peer.runtime.PendingStore().ReadQueue(t.Context(), r.key, false)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{r.b, r.c}
	if active {
		want = append([]string{r.a}, want...)
	}
	if len(rows) != len(want) || len(r.fixture.operations()) != 1 {
		t.Fatalf("premature dispatch: pending=%d starts=%v", len(rows), r.fixture.operations())
	}
	for i, id := range want {
		if rows[i].ID != id || rows[i].Started != (active && i == 0) {
			t.Fatalf("queue[%d]=%+v want %s", i, rows[i], id)
		}
	}
}

func (r *actionRun) refresh(t *testing.T, s *Service) {
	t.Helper()
	s.RestoreQueuedTurns()
	events, cancel, err := s.Subscribe(r.key, "alice", -1, "")
	if err != nil {
		t.Fatal(err)
	}
	defer cancel()
	select {
	case snapshot := <-events:
		review, ok := snapshot.Payload["actionReview"].(*conversationturn.ActionReview)
		raw, _ := json.Marshal(snapshot.Frame())
		if !ok || review.TurnID != r.a || review.Waiting != 2 || len(review.Actions) != 1 || review.Actions[0].CallID != fixtureCall || review.Actions[0].Kind != conversationturn.ActionSend || strings.Contains(string(raw), "private-argument") || strings.Contains(string(raw), "sensitive-title") {
			t.Fatalf("unsafe or missing review: %s", raw)
		}
	case <-time.After(time.Second):
		t.Fatal("no refresh snapshot")
	}
	r.assertPending(t, false)
}

func (r *actionRun) assertOperations(t *testing.T, ids ...string) {
	t.Helper()
	var want []string
	for _, id := range ids {
		want = append(want, gateway.TurnOperation(id))
	}
	f := r.fixture
	if !slices.Equal(f.operations(), want) || f.posts.Load() != 1 || f.gets.Load() != 1 {
		t.Fatalf("starts=%v want=%v posts=%d gets=%d", f.operations(), want, f.posts.Load(), f.gets.Load())
	}
}

func (r *actionRun) decide(t *testing.T, s *Service, other conversationturn.ReviewChoice) conversationturn.ReviewChoice {
	t.Helper()
	start := make(chan struct{})
	winners := make(chan conversationturn.ReviewChoice, 4)
	var wg sync.WaitGroup
	for i, node := range []*Service{r.peer, s, s, r.peer} {
		choice := conversationturn.ReviewContinue
		if i%2 != 0 {
			choice = other
		}
		wg.Go(func() {
			<-start
			ok, err := node.DecideActionReview(t.Context(), r.key, "alice", r.a, choice)
			if err != nil {
				t.Error(err)
			}
			if ok {
				winners <- choice
			}
		})
	}
	close(start)
	wg.Wait()
	close(winners)
	if len(winners) != 1 {
		t.Fatalf("winners=%d", len(winners))
	}
	return <-winners
}

func TestExternalActionReviewPostgres(t *testing.T) {
	for _, name := range []string{"continue", "cancel", "duplicate", "race"} {
		t.Run(name, func(t *testing.T) {
			checkReviewDecision(t, name)
		})
	}
}

func checkReviewDecision(t *testing.T, name string) {
	t.Helper()
	r := runAction(t, messageapi.ToolCallStatusUnset, false)
	peer := actionPeer(t, r.owner, r.cfg)
	r.refresh(t, r.peer)
	r.refresh(t, peer)
	if ok, err := peer.DecideActionReview(t.Context(), r.key, "bob", r.a, conversationturn.ReviewContinue); ok || err == nil {
		t.Fatal("foreign owner decided")
	}
	if err := peer.RemoveQueued(r.key, "alice", r.b); err == nil {
		t.Fatal("withdrew frozen head")
	}
	if err := r.peer.ReorderQueued(r.key, "alice", []string{r.c, r.b}); err == nil {
		t.Fatal("reordered frozen head")
	}
	r.assertPending(t, false)
	other := actionChat(t, r.owner, r.project)
	y := actionEnqueue(t, r.owner, other, "Y")
	waitFor(t, "other chat", r.owner.findQueue(other).Idle)
	r.assertOperations(t, r.a, y)
	choice := conversationturn.ReviewChoice(name)
	if name == "duplicate" {
		choice = r.decide(t, peer, conversationturn.ReviewContinue)
	} else if name == "race" {
		choice = r.decide(t, peer, conversationturn.ReviewCancel)
	} else {
		ok, err := peer.DecideActionReview(t.Context(), r.key, "alice", r.a, choice)
		if err != nil || !ok {
			t.Fatal("first decision", ok, err)
		}
	}
	want := []string{r.a, y}
	if choice == conversationturn.ReviewContinue {
		want = append(want, r.b, r.c)
	}
	waitFor(t, "drain retained queue", func() bool {
		rows, err := peer.runtime.PendingStore().ReadQueue(t.Context(), r.key, false)
		return err == nil && len(rows) == 0 && len(r.fixture.operations()) >= len(want)
	})
	r.assertOperations(t, want...)
	for _, late := range []conversationturn.ReviewChoice{choice, conversationturn.ReviewCancel, conversationturn.ReviewContinue} {
		if ok, err := r.peer.DecideActionReview(t.Context(), r.key, "alice", r.a, late); err != nil || ok {
			t.Fatal("repeated decision", ok, err)
		}
	}
	if b := actionEnqueue(t, peer, r.key, "B"); b != r.b {
		t.Fatal("lost original receipt")
	}
	d := actionEnqueue(t, peer, r.key, "D")
	waitFor(t, "new work", peer.findQueue(r.key).Idle)
	r.assertOperations(t, append(want, d)...)
	t.Logf("winner=%s POST=%d lookup=%d starts=%d", choice, r.fixture.posts.Load(), r.fixture.gets.Load(), len(want)+1)
}

func TestExternalActionResultsPostgres(t *testing.T) {
	for _, status := range []messageapi.ToolCallStatus{messageapi.ToolCallStatusCompleted, messageapi.ToolCallStatusFailed, messageapi.ToolCallStatusUnset} {
		read := status == messageapi.ToolCallStatusUnset
		name := string(status)
		if read {
			name = "read-only"
		}
		t.Run(name, func(t *testing.T) {
			r := runAction(t, status, read)
			rows, err := r.peer.Messages(r.key, "alice")
			if err != nil || len(rows) != 6 || rows[1].Status != messageapi.ConversationMessageStatusFailed || rows[2].ID != r.b || rows[4].ID != r.c {
				t.Fatalf("wrong transcript: %d rows err=%v", len(rows), err)
			}
			if read {
				if r.fixture.posts.Load() != 0 || r.fixture.gets.Load() != 0 {
					t.Fatal("read-only tool classified by title")
				}
				return
			}
			r.assertOperations(t, r.a, r.b, r.c)
			events, _ := json.Marshal(rows[1].Events)
			body := string(events)
			if strings.Count(body, "business-73") != 1 || !strings.Contains(body, `"status":"`+name+`"`) || strings.Contains(body, "private-argument") || strings.Contains(body, "unrelated") {
				t.Fatalf("wrong result %s", body)
			}
		})
	}
}
