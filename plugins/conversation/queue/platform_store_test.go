package turnqueue

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql/driver"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"

	"github.com/cocofhu/grasp/internal/databasetest"
	grantsapi "github.com/cocofhu/grasp/plugins/agent/api/grants"
	turnqueueschema "github.com/cocofhu/grasp/plugins/conversation/queue/schema"
	"github.com/cocofhu/grasp/plugins/storage/database"
	"github.com/cocofhu/grasp/plugins/storage/filestore"
	"github.com/cocofhu/grasp/plugins/storage/tenant"
)

// Only SQL results and the external binding lookup are scripted. GORM
// serializes the grant and reads the actual content-addressed checkpoint.
type platformFixture struct {
	db      *gorm.DB
	sql     sqlmock.Sqlmock
	access  *PlatformAccess
	turn    PlatformTurn
	binding PlatformBinding
	now     int64
	lookups int
}

func newPlatformFixture(t *testing.T) *platformFixture {
	t.Helper()
	conn, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := mock.ExpectationsWereMet(); err != nil {
			t.Error(err)
		}
		_ = conn.Close()
	})
	db, err := gorm.Open(postgres.New(postgres.Config{Conn: conn}), &gorm.Config{Logger: logger.Discard})
	if err != nil {
		t.Fatal(err)
	}
	if err := filestore.Attach(db, databasetest.Bucket(t.TempDir())); err != nil {
		t.Fatal(err)
	}
	files, err := filestore.FromDB(db)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(files.Close)
	f := &platformFixture{
		db: db, sql: mock, now: 1000,
		turn: PlatformTurn{SessionID: "session", TurnID: "turn", WorkerGeneration: "worker", Claim: "owner", Epoch: 2},
		binding: PlatformBinding{
			Target: PlatformTarget{TenantID: "installation", PoolID: "pool", InstanceID: "instance", Generation: "launch", WorkerGeneration: "worker",
				SessionID: "session", ChatID: "chat", TurnID: "turn", OperationID: "operation"},
			Subject: PlatformSubject{UserID: "alice", ProjectID: "project", AgentName: "reader", SandboxID: 1, ChatVersion: 2},
			Tools:   []string{grantsapi.ToolAskQuestion, grantsapi.ToolAskForm},
		},
	}
	f.access = NewPlatformAccess(db, func(_ context.Context, id, turn, worker string) (PlatformBinding, error) {
		f.lookups++
		if id != f.turn.SessionID || turn != f.turn.TurnID || worker != f.turn.WorkerGeneration {
			return PlatformBinding{}, ErrPlatformAccess
		}
		return f.binding, nil
	})
	// The mock pool has no installation bootstrap. Keep the real scoped
	// transaction selection and supply its single installation identity.
	connect := f.access.connection
	f.access.connection = func(ctx context.Context) (*gorm.DB, string) {
		tx, _ := connect(ctx)
		return tx, "installation"
	}
	return f
}

func (f *platformFixture) executionRow(t *testing.T, grant PlatformGrant, locked bool) {
	t.Helper()
	var binding driver.Value
	if grant.PlatformBinding != nil {
		data, err := json.Marshal(grant.PlatformBinding)
		if err != nil {
			t.Fatal(err)
		}
		binding = string(data)
	}
	rows := sqlmock.NewRows([]string{"session_id", "turn_id", "claim", "epoch", "expires_at", "platform_digest", "platform_binding", "platform_expires_at"}).
		AddRow("session", "turn", "owner", 2, f.now+leaseDuration.Milliseconds(), grant.PlatformDigest, binding, grant.PlatformExpiresAt)
	query := `SELECT .* FROM "chat_executions" WHERE session_id = `
	if locked {
		f.sql.ExpectQuery(query+`.*turn_id = .* AND claim = .*FOR UPDATE`).WithArgs("session", "turn", "owner", 1).WillReturnRows(rows)
	} else {
		f.sql.ExpectQuery(query).WithArgs("session", 1).WillReturnRows(rows)
	}
}

func (f *platformFixture) head() {
	f.sql.ExpectQuery(`SELECT activation_claim, activation_digest, payload AS payload_ref FROM "chat_pending_turns".*FOR UPDATE`).
		WithArgs("session", "turn", 0, true, 1).
		WillReturnRows(sqlmock.NewRows([]string{"activation_claim", "activation_digest", "payload_ref"}).
			AddRow("owner", "digest", filestore.Prefix+filestore.Bytes+"/digest"))
}

func (f *platformFixture) clock() {
	f.sql.ExpectQuery("SELECT .*clock_timestamp").WillReturnRows(sqlmock.NewRows([]string{"now"}).AddRow(f.now))
}

func (f *platformFixture) checkpoint(t *testing.T, body string) {
	t.Helper()
	files, err := filestore.FromDB(f.db)
	if err != nil {
		t.Fatal(err)
	}
	ref, _, err := files.Put(t.Context(), strings.NewReader(body), filestore.Bytes)
	if err != nil {
		t.Fatal(err)
	}
	f.sql.ExpectQuery(`SELECT "payload" FROM "chat_pending_turns"`).WithArgs("session", "turn", 1).
		WillReturnRows(sqlmock.NewRows([]string{"payload"}).AddRow(ref))
}

// Record exactly what was sent to the driver, independently of the grant
// returned by the issuer. A raw token must never appear in these arguments.
type persistedDigest struct{ value []byte }

func (d *persistedDigest) Match(v driver.Value) bool {
	raw, ok := v.([]byte)
	if !ok || len(raw) != sha256.Size {
		return false
	}
	d.value = bytes.Clone(raw)
	return true
}

func (f *platformFixture) save(t *testing.T, digest *persistedDigest) *sqlmock.ExpectedExec {
	t.Helper()
	f.sql.ExpectBegin()
	f.head()
	f.executionRow(t, PlatformGrant{}, true)
	f.checkpoint(t, `{"WorkerGeneration":"worker"}`)
	f.clock()
	b := f.binding
	b.Tools = []string{grantsapi.ToolAskQuestion}
	data, err := json.Marshal(b)
	if err != nil {
		t.Fatal(err)
	}
	return f.sql.ExpectExec(`UPDATE "chat_executions" SET "platform_digest"=.*"platform_expires_at"=.*"platform_binding"=.*WHERE session_id = .*turn_id = .* AND claim = .* AND epoch = `).
		WithArgs(digest, f.now+platformLifetime.Milliseconds(), string(data), "session", "turn", "owner", 2)
}

func (f *platformFixture) check(t *testing.T, g PlatformGrant, allowed bool) {
	t.Helper()
	f.sql.ExpectBegin()
	f.head()
	f.executionRow(t, g, true)
	f.clock()
	if allowed {
		f.sql.ExpectCommit()
	} else {
		f.sql.ExpectRollback()
	}
}

func TestPlatformOperationLifecycle(t *testing.T) {
	f := newPlatformFixture(t)
	ctx := t.Context()
	var stored persistedDigest
	f.save(t, &stored).WillReturnResult(sqlmock.NewResult(0, 1))
	f.sql.ExpectCommit()
	token, err := f.access.Issue(ctx, f.turn, []string{grantsapi.ToolAskQuestion, grantsapi.ToolAskQuestion})
	if err != nil || token.ForRunner() == "" {
		t.Fatalf("issuance failed: %v", err)
	}
	hash := sha256.Sum256([]byte(token.ForRunner()))
	if !bytes.Equal(hash[:], stored.value) || strings.Contains(fmt.Sprintf("%v %#v", token, token), token.ForRunner()) {
		t.Fatal("wrong persisted digest or plaintext in diagnostics")
	}
	saved := f.binding
	saved.Tools = []string{grantsapi.ToolAskQuestion}
	grant := PlatformGrant{PlatformBinding: &saved, PlatformDigest: stored.value, PlatformExpiresAt: f.now + platformLifetime.Milliseconds()}
	f.executionRow(t, grant, false)
	f.check(t, grant, true)
	pinned, caps, err := f.access.BindCall(ctx, "session", token.ForRunner())
	if err != nil || caps == nil || !slices.Equal(caps.Tools, saved.Tools) {
		t.Fatal("incorrect tool ceiling")
	}
	for _, target := range [][2]string{{"other", "turn"}, {"session", "next"}} {
		if !errors.Is(CheckPlatformCall(pinned, target[0], target[1]), ErrPlatformAccess) {
			t.Fatal("stale call crossed the original operation")
		}
	}
	f.check(t, grant, true)
	if err := CheckPlatformCall(pinned, "session", "turn"); err != nil {
		t.Fatal(err)
	}
	f.executionRow(t, grant, false)
	f.check(t, grant, true)
	if err := f.access.Authorize(ctx, "session", token.ForRunner(), grantsapi.ToolAskQuestion); err != nil {
		t.Fatal(err)
	}
	f.binding.Tools = []string{grantsapi.ToolAskForm}
	f.executionRow(t, grant, false)
	f.check(t, grant, true)
	if !errors.Is(f.access.Authorize(ctx, "session", token.ForRunner(), grantsapi.ToolAskQuestion), ErrPlatformAccess) {
		t.Fatal("removed grant survived live lookup")
	}
	grant.PlatformDigest = nil
	grant.PlatformExpiresAt = 0
	f.check(t, grant, false)
	if !errors.Is(CheckPlatformCall(pinned, "session", ""), ErrPlatformAccess) {
		t.Fatal("late write survived revocation")
	}
}

func TestPlatformIssuanceRequiresCommit(t *testing.T) {
	fault := errors.New("storage unavailable")
	for _, stage := range []string{"write", "missing row", "commit"} {
		t.Run(stage, func(t *testing.T) {
			f := newPlatformFixture(t)
			update := f.save(t, &persistedDigest{})
			want := fault
			switch stage {
			case "write":
				update.WillReturnError(fault)
				f.sql.ExpectRollback()
			case "missing row":
				update.WillReturnResult(sqlmock.NewResult(0, 0))
				f.sql.ExpectRollback()
				want = ErrPendingSave
			case "commit":
				update.WillReturnResult(sqlmock.NewResult(0, 1))
				f.sql.ExpectCommit().WillReturnError(fault)
			}
			got, err := f.access.Issue(t.Context(), f.turn, []string{grantsapi.ToolAskQuestion})
			if !errors.Is(err, want) || got.ForRunner() != "" {
				t.Fatalf("uncommitted issue returned access or wrong error: %v", err)
			}
		})
	}
}

func TestPlatformOperationFences(t *testing.T) {
	f := newPlatformFixture(t)
	ctx := t.Context()
	deny := func(ctx context.Context, turn PlatformTurn) {
		t.Helper()
		token, err := f.access.Issue(ctx, turn, f.binding.Tools)
		if !errors.Is(err, ErrPlatformAccess) || token.ForRunner() != "" {
			t.Fatalf("unexpected issuance: %v", err)
		}
	}
	deny(database.WithTx(ctx, f.db), f.turn)
	deny(tenant.Bind(ctx, tenant.Principal{TenantID: "other", Subject: "alice"}), f.turn)
	if f.lookups != 0 {
		t.Fatal("invalid caller reached binding lookup")
	}
	f.binding.Target.TenantID = "other"
	deny(ctx, f.turn)
	f.binding.Target.TenantID = "installation"
	f.binding.Target.Generation = "bad\nlaunch"
	deny(ctx, f.turn)
	f.binding.Target.Generation = "launch"
	for _, phase := range []string{"claim", "epoch", "checkpoint", "expired lease", "already issued"} {
		turn := f.turn
		f.sql.ExpectBegin()
		f.head()
		if phase == "claim" {
			turn.Claim = "retired"
		} else {
			g := PlatformGrant{}
			if phase == "already issued" {
				g.PlatformBinding = &f.binding
			}
			f.executionRow(t, g, true)
			switch phase {
			case "epoch":
				turn.Epoch++
			case "checkpoint":
				f.checkpoint(t, `{"WorkerGeneration":"worker","CancelOnResume":true}`)
			default:
				f.checkpoint(t, `{"WorkerGeneration":"worker"}`)
				if phase == "expired lease" {
					f.now += leaseDuration.Milliseconds()
				}
				f.clock()
			}
		}
		f.sql.ExpectRollback()
		deny(ctx, turn)
	}
}

func TestPlatformBindChecksBothSnapshots(t *testing.T) {
	f := newPlatformFixture(t)
	ctx := t.Context()
	var grant PlatformGrant
	token, err := grant.issue(f.binding, f.binding.Tools, f.now)
	if err != nil {
		t.Fatal(err)
	}
	deny := func(raw string) {
		t.Helper()
		original, caps, err := f.access.BindCall(ctx, "session", raw)
		if original != ctx || caps != nil || !errors.Is(err, ErrPlatformAccess) {
			t.Fatalf("unexpected authorization: %v", err)
		}
	}
	f.executionRow(t, grant, false)
	deny("unrelated")
	if f.lookups != 0 {
		t.Fatal("unmatched token triggered external lookup")
	}
	f.executionRow(t, grant, false)
	f.binding.Target.Generation = "replacement"
	deny(token.ForRunner())
	f.binding.Target.Generation = "launch"
	f.executionRow(t, grant, false)
	f.now = grant.PlatformExpiresAt
	f.check(t, grant, false)
	deny(token.ForRunner())
}

// A heartbeat must lock the current owner first, extend only a live grant
// and leave its identity untouched. The PostgreSQL test checks row values.
func TestPlatformLeaseHeartbeat(t *testing.T) {
	fault := errors.New("heartbeat write failed")
	for _, tc := range []struct {
		name           string
		rows           int64
		writeErr, want error
	}{
		{"live", 1, nil, nil},
		{"expired", 0, nil, ErrQueueReplaced},
		{"write failure", 0, fault, fault},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newPlatformFixture(t)
			f.sql.ExpectBegin()
			f.sql.ExpectExec(`INSERT INTO "chat_capacities".*ON CONFLICT DO NOTHING`).WillReturnResult(sqlmock.NewResult(0, 1))
			f.sql.ExpectCommit()
			store, err := OpenPendingStore(f.db, func() int { return 0 })
			if err != nil {
				t.Fatal(err)
			}
			f.sql.ExpectBegin()
			f.sql.ExpectQuery(`SELECT "epoch" FROM "chat_executions" WHERE session_id = .*claim = .* AND epoch = .*FOR UPDATE`).
				WithArgs("session", "owner", 2, 1).WillReturnRows(sqlmock.NewRows([]string{"epoch"}).AddRow(2))
			f.sql.ExpectQuery(`SELECT "tenant_id" FROM "chat_capacities".*FOR UPDATE`).
				WillReturnRows(sqlmock.NewRows([]string{"tenant_id"}).AddRow("tenant"))
			update := f.sql.ExpectExec(`UPDATE "chat_executions" SET "expires_at"=.*clock_timestamp.*"platform_expires_at"=CASE WHEN platform_digest IS NOT NULL AND platform_expires_at > .*clock_timestamp.* ELSE platform_expires_at END WHERE .*claim = .* AND epoch = .* AND expires_at > .*clock_timestamp`).
				WithArgs(leaseDuration.Milliseconds(), platformLifetime.Milliseconds(), "session", "owner", 2)
			if tc.writeErr != nil {
				update.WillReturnError(tc.writeErr)
			} else {
				update.WillReturnResult(sqlmock.NewResult(0, tc.rows))
			}
			if tc.want == nil {
				f.sql.ExpectCommit()
			} else {
				f.sql.ExpectRollback()
			}
			if err := store.renew(t.Context(), "session", "owner", 2); !errors.Is(err, tc.want) {
				t.Fatalf("renew: %v, want %v", err, tc.want)
			}
		})
	}
}

// In-place cancellation keeps the binding as an issuance fence. Removing
// the head must clear the entire grant before relinquishing the claim.
func (f *platformFixture) expectRetirement(t *testing.T, keepHead bool, fault error, actions retirementActions) {
	t.Helper()
	f.sql.ExpectBegin()
	data, err := json.Marshal(f.binding)
	if err != nil {
		t.Fatal(err)
	}
	f.sql.ExpectQuery(`SELECT .* FROM "chat_executions" WHERE session_id = .*FOR UPDATE`).WithArgs("session", 1).
		WillReturnRows(sqlmock.NewRows([]string{"session_id", "turn_id", "claim", "epoch", "expires_at", "platform_binding", "platform_digest", "platform_expires_at", "action_state"}).
			AddRow("session", "turn", "owner", 2, f.now+1000, string(data), bytes.Repeat([]byte{1}, 32), f.now+2000, actions.before))
	f.clock()
	var update *sqlmock.ExpectedExec
	if keepHead {
		update = f.sql.ExpectExec(`UPDATE "chat_executions" SET "platform_digest"=.*"platform_expires_at"=.*WHERE session_id = .*turn_id = .* AND platform_digest IS NOT NULL`).
			WithArgs(nil, 0, "session", "turn")
	} else {
		update = f.sql.ExpectExec(`UPDATE "chat_executions" SET "platform_binding"=.*"platform_digest"=.*"platform_expires_at"=.*WHERE session_id = `).
			WithArgs(nil, nil, 0, "session")
	}
	if fault != nil {
		update.WillReturnError(fault)
		f.sql.ExpectRollback()
		return
	}
	update.WillReturnResult(sqlmock.NewResult(0, 1))
	if !keepHead {
		f.expectRetiredActions(actions)
		if actions.writeErr != nil {
			f.sql.ExpectRollback()
			return
		}
	}
	f.sql.ExpectCommit()
}

func TestPlatformRetirementFollowsQueue(t *testing.T) {
	fault := errors.New("retirement write failed")
	for _, tc := range []struct {
		name, checkpoint string
		writeErr         error
	}{
		{"cancel", `{"Claim":"owner","WorkerGeneration":"worker","CancelOnResume":true}`, nil},
		{"result", `{"Claim":"owner","WorkerGeneration":"worker","PendingResult":{}}`, nil},
		{"worker replaced", `{"Claim":"owner","WorkerGeneration":"replacement"}`, nil},
		{"cannot revoke", `{"Claim":"owner","WorkerGeneration":"worker","Preparing":true}`, fault},
		{"completed", "", nil},
		{"cannot clear", "", fault},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newPlatformFixture(t)
			store := NewPendingStore(f.db)
			store.owner.Store(&executionToken{key: "session", claim: "owner", epoch: 2})
			before := []turnqueueschema.ChatPendingTurn{{Started: true, Payload: []byte(`{"Claim":"owner"}`)}}
			var after []PendingTurn
			var wantEpoch int64
			if tc.checkpoint != "" {
				after = []PendingTurn{{ID: "turn", Started: true, Payload: []byte(tc.checkpoint)}}
				wantEpoch = 2
			}
			f.expectRetirement(t, after != nil, tc.writeErr, retirementActions{})
			err := f.db.Transaction(func(tx *gorm.DB) error {
				epoch, err := store.transitionExecution(tx, "session", before, after, false)
				if err == nil && epoch != wantEpoch {
					t.Error("wrong epoch after retirement")
				}
				return err
			})
			if !errors.Is(err, tc.writeErr) {
				t.Fatalf("retire: %v, want %v", err, tc.writeErr)
			}
		})
	}
}
