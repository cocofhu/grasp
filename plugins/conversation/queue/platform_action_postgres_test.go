package turnqueue

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"slices"
	"testing"

	"gorm.io/gorm"

	"github.com/cocofhu/grasp/internal/databasetest"
	grantsapi "github.com/cocofhu/grasp/plugins/agent/api/grants"
	turnqueueschema "github.com/cocofhu/grasp/plugins/conversation/queue/schema"
	conversationturn "github.com/cocofhu/grasp/plugins/conversation/records/api/turn"
	"github.com/cocofhu/grasp/plugins/storage/database"
	config "github.com/cocofhu/grasp/plugins/storage/settings"
)

func TestPlatformActionRetirementPostgres(t *testing.T) {
	t.Setenv("GRASP_TEST_S3", databasetest.S3Server(t).Endpoint)
	for _, tc := range []struct {
		name   string
		choice conversationturn.ReviewChoice
	}{
		{"known", ""},
		{"missing continue", conversationturn.ReviewContinue},
		{"missing cancel", conversationturn.ReviewCancel},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cfg := config.DatabaseConfig{Driver: config.DatabaseDriverPostgres, DSN: databasetest.PostgresDSN(t)}
			db, err := databasetest.OpenWithFiles(cfg, t.TempDir())
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = database.Close(db) })
			checkPlatformActionRetirement(t, db, tc.choice)
		})
	}
}

func grantForAction(t *testing.T, db *gorm.DB, key string) func(bool) {
	t.Helper()
	tools := []string{grantsapi.ToolAskQuestion}
	access := NewPlatformAccess(db, func(_ context.Context, session, turn, worker string) (PlatformBinding, error) {
		if session != key || turn != "turn" || worker != "worker" {
			return PlatformBinding{}, ErrPlatformAccess
		}
		return PlatformBinding{
			Target:  PlatformTarget{TenantID: database.TenantID(db), PoolID: "pool", InstanceID: "instance", Generation: "launch", WorkerGeneration: worker, SessionID: session, TurnID: turn, ChatID: "chat", OperationID: "op"},
			Subject: PlatformSubject{UserID: "alice", ProjectID: "project", AgentName: "reader", SandboxID: 1}, Tools: tools,
		}, nil
	})
	turn := PlatformTurn{SessionID: key, TurnID: "turn", WorkerGeneration: "worker", Claim: "owner", Epoch: 1}
	token, err := access.Issue(t.Context(), turn, tools)
	if err != nil {
		t.Fatal("issue", err)
	}
	return func(live bool) {
		t.Helper()
		err := access.Authorize(t.Context(), key, token.ForRunner(), tools[0])
		if live && err != nil || !live && !errors.Is(err, ErrPlatformAccess) {
			t.Fatal("grant lifetime", live, err)
		}
		if _, err := access.Issue(t.Context(), turn, tools); err == nil {
			t.Fatal("reissued original grant")
		}
	}
}

func grantCleared(row turnqueueschema.ChatExecution) bool {
	return row.PlatformBinding == nil && row.PlatformDigest == nil && row.PlatformExpiresAt == 0
}

// Observe the intermediate row on the transaction's own connection. Fail the
// first attempt after clearing the grant, and the second after retiring the
// claim. Neither write may outlive the transaction on either failure.
func failRetirementUpdates(t *testing.T, db *gorm.DB, before turnqueueschema.ChatExecution) []error {
	t.Helper()
	clearErr := errors.New("abort after grant cleanup")
	retireErr := errors.New("abort after action checkpoint")
	stage := 0
	err := db.Callback().Update().After("gorm:update").Register("test:abort_retirement", func(tx *gorm.DB) {
		m, ok := tx.Statement.Dest.(map[string]any)
		if !ok || tx.Error != nil || tx.Statement.Table != "chat_executions" {
			return
		}
		_, grant := m["platform_binding"]
		_, retire := m["action_state"]
		if !grant && !retire {
			return
		}
		var current turnqueueschema.ChatExecution
		query := tx.Session(&gorm.Session{NewDB: true})
		if err := execution(query, before.SessionID).Take(&current).Error; err != nil {
			_ = tx.AddError(err)
			return
		}
		if !grantCleared(current) {
			_ = tx.AddError(errors.New("grant survived retirement update"))
			return
		}
		if grant {
			if current.Claim == nil || *current.Claim != *before.Claim || current.TurnID != before.TurnID || current.ActionState != before.ActionState || current.ReviewID != "" {
				_ = tx.AddError(errors.New("claim or checkpoint changed before clearing grant"))
				return
			}
			if stage == 0 {
				stage++
				_ = tx.AddError(clearErr)
			}
			return
		}
		if current.Claim != nil || current.TurnID != "" || current.ActionState != m["action_state"] {
			_ = tx.AddError(errors.New("incomplete retirement"))
			return
		}
		if stage == 1 {
			stage++
			_ = tx.AddError(retireErr)
		}
	})
	if err != nil {
		t.Fatal(err)
	}
	return []error{clearErr, retireErr}
}

func checkPlatformActionRetirement(t *testing.T, db *gorm.DB, choice conversationturn.ReviewChoice) {
	t.Helper()
	const key = "granted"
	ctx := t.Context()
	writer := NewPendingStore(db).Fenced()
	defer writer.StopEdits()
	head := PendingTurn{ID: "turn", Started: true, Payload: []byte(`{"ID":"turn","Claim":"owner","WorkerGeneration":"worker"}`)}
	after := []PendingTurn{{ID: key + "-B", Payload: []byte("B")}, {ID: key + "-C", Payload: []byte("C")}}
	initial := append([]PendingTurn{head}, after...)
	if err := writer.Save(key, initial); err != nil {
		t.Fatal(err)
	}
	authorize := grantForAction(t, db, key)
	authorize(true)
	calls := []ActionEvidence{
		{Action: conversationturn.Action{CallID: "done", Kind: conversationturn.ActionSend}, Receipt: json.RawMessage(`{"id":9007199254740993}`)},
		{Action: conversationturn.Action{CallID: "original", Kind: conversationturn.ActionWrite}},
	}
	if choice == "" {
		calls[1].Receipt = json.RawMessage(`{"status":"failed","result":"rejected"}`)
	}
	if err := writer.CheckpointActions(ctx, key, "turn", "owner", calls); err != nil {
		t.Fatal(err)
	}
	load := func() turnqueueschema.ChatExecution {
		t.Helper()
		var row turnqueueschema.ChatExecution
		if err := execution(db, key).Take(&row).Error; err != nil {
			t.Fatal(err)
		}
		return row
	}
	before := load()
	if before.PlatformBinding == nil || len(before.PlatformDigest) != 32 || before.PlatformExpiresAt == 0 || before.ActionState == "" || before.Claim == nil {
		t.Fatal("incomplete setup")
	}
	for _, failure := range failRetirementUpdates(t, db, before) {
		if err := writer.Save(key, after); !errors.Is(err, failure) {
			t.Fatal("retirement failure", err)
		}
		if !reflect.DeepEqual(load(), before) || !writer.matches(key, initial) {
			t.Fatal("grant, evidence or FIFO escaped rollback")
		}
		authorize(true)
		t.Logf("%v: original grant, checkpoint and FIFO restored", failure)
	}
	if err := writer.Save(key, after); err != nil {
		t.Fatal(err)
	}
	row := load()
	if !grantCleared(row) || row.Claim != nil || row.ExpiresAt != 0 || row.TurnID != "" {
		t.Fatal("retired activation survived")
	}
	authorize(false)
	if choice == "" {
		waiting, err := writer.WaitingSessions()
		if err != nil || !slices.Contains(waiting, key) || row.ActionState != "" || row.ReviewID != "" || !writer.matches(key, after) {
			t.Fatal("known results held the queue", err)
		}
		t.Log("resolved: state cleared, both waiters runnable in FIFO order")
		return
	}
	checkReceiptRetirement(t, db, key, after, choice)
	authorize(false)
	if !grantCleared(load()) {
		t.Fatal("review resurrected grant")
	}
	t.Logf("only original unresolved, B and C held until %s, no grant after decision", choice)
}
