package turnqueue

import (
	"context"
	"errors"
	"path/filepath"
	"testing"

	"gorm.io/gorm"

	"github.com/cocofhu/grasp/internal/databasetest"
	apperr "github.com/cocofhu/grasp/kernel/errors"
	conversationcodes "github.com/cocofhu/grasp/plugins/conversation/api/errcodes"
	turnqueueschema "github.com/cocofhu/grasp/plugins/conversation/queue/schema"
)

func TestReceiptLookupSurvivesQueueDrainAndIsScoped(t *testing.T) {
	ctx := t.Context()
	db, err := databasetest.OpenSQLiteTest(filepath.Join(t.TempDir(), "receipts.db"))
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"one", "two"} {
		if err := db.Create(&turnqueueschema.ChatReceipt{SessionID: id, RequestID: "same", TurnID: "turn-" + id, Digest: "original"}).Error; err != nil {
			t.Fatal(err)
		}
	}
	for _, id := range []string{"one", "two"} {
		store := NewPendingStore(db)
		for _, sig := range []string{"original", ""} {
			if got, err := store.Receipt(ctx, id, "same", sig); err != nil || got != "turn-"+id {
				t.Fatalf("lookup %q, %v", got, err)
			}
		}
		if _, err := store.Receipt(ctx, id, "same", "different"); err == nil {
			t.Fatal("conflicting request accepted")
		}
		if err := DeleteReceipts(db, id); err != nil {
			t.Fatal(err)
		}
		if got, err := store.Receipt(ctx, id, "same", ""); err != nil || got != "" {
			t.Fatalf("deleted receipt %q, %v", got, err)
		}
	}
	if _, err := NewPendingStore(nil).Receipt(ctx, "session", "same", ""); err == nil {
		t.Fatal("missing database must never confirm absence")
	}
	if _, err := NewPendingStore(db).Receipt(cancelledReceiptContext(ctx), "session", "same", ""); err == nil {
		t.Fatal("unavailable lookup must not authorize a retry")
	}
}
func cancelledReceiptContext(parent context.Context) context.Context {
	ctx, cancel := context.WithCancel(parent)
	cancel()
	return ctx
}

func TestSteerTimeoutDistinguishesRetiredIntentFromPendingDelivery(t *testing.T) {
	db, err := databasetest.OpenSQLiteTest(filepath.Join(t.TempDir(), "steer.db"))
	if err != nil {
		t.Fatal(err)
	}
	store := NewPendingStore(db).Fenced()
	item := PendingTurn{ID: "turn", RequestID: "request", Digest: "digest", Payload: []byte("{}")}
	if err := store.Save("session", []PendingTurn{item}); err != nil {
		t.Fatal(err)
	}
	check := func(code apperr.Code) {
		t.Helper()
		got, err := store.checkSteerTimeout(t.Context(), "session", item.RequestID, item.ID)
		var typed *apperr.Error
		if got != SteerOutcomeUnset || !errors.As(err, &typed) || typed.Code != code {
			t.Fatalf("outcome=%q error=%v want %s", got, err, code)
		}
	}
	check(conversationcodes.SessionRecovering)
	canceled := cancelledReceiptContext(t.Context())
	if got, err := store.checkSteerTimeout(canceled, "session", item.RequestID, item.ID); got != SteerOutcomeUnset || !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled lookup treated as absent: %q %v", got, err)
	}
	if err := store.Save("session", nil); err != nil {
		t.Fatal(err)
	}
	check(conversationcodes.SteerDeliveryUnknown)
	if err := store.SaveSteerReceipt(t.Context(), "session", item.RequestID, item.ID, SteerOutcomeJoined); err != nil {
		t.Fatal(err)
	}
	if got, err := store.checkSteerTimeout(t.Context(), "session", item.RequestID, item.ID); err != nil || got != SteerOutcomeJoined {
		t.Fatalf("concurrent confirmation: %q %v", got, err)
	}
}

func TestJoinedReceiptCommitsOnlyWithTheQueueEdit(t *testing.T) {
	db, err := databasetest.OpenSQLiteTest(filepath.Join(t.TempDir(), "atomic.db"))
	if err != nil {
		t.Fatal(err)
	}
	store := NewPendingStore(db).Fenced()
	item := PendingTurn{ID: "turn", RequestID: "request", Digest: "digest", Payload: []byte("{}")}
	if err := store.Save("session", []PendingTurn{item}); err != nil {
		t.Fatal(err)
	}
	fail := true
	if err := db.Callback().Delete().Before("gorm:delete").Register("test:fail-removal", func(tx *gorm.DB) {
		if fail && tx.Statement.Schema != nil && tx.Statement.Schema.Name == "ChatPendingTurn" {
			_ = tx.AddError(ErrPendingSave)
		}
	}); err != nil {
		t.Fatal(err)
	}
	store.RecordJoined(item.RequestID, item.ID)
	if err := store.Save("session", nil); !errors.Is(err, ErrPendingSave) {
		t.Fatalf("expected queue write failure, got %v", err)
	}
	if got, err := store.steerReceipt(t.Context(), "session", item.RequestID, item.ID); err != nil || got != SteerOutcomeUnset {
		t.Fatalf("uncommitted result became visible: %q %v", got, err)
	}
	fail = false
	if err := store.Save("session", nil); err != nil {
		t.Fatal(err)
	}
	if got, err := store.steerReceipt(t.Context(), "session", item.RequestID, item.ID); err != nil || got != SteerOutcomeJoined {
		t.Fatalf("lost confirmation on retry: %q %v", got, err)
	}
}

func TestStandaloneSteerReceiptCommitsWithActivation(t *testing.T) {
	db := databasetest.TemporarySQLite(t)
	store := NewPendingStore(db).Fenced()
	ctx := t.Context()
	item := PendingTurn{ID: "turn", RequestID: "request", Digest: "digest", Payload: []byte("{}")}
	if err := store.Save("session", []PendingTurn{item}); err != nil {
		t.Fatal(err)
	}
	fail := true
	if err := db.Callback().Update().Before("gorm:update").Register("test:fail-next-receipt", func(tx *gorm.DB) {
		if fail && tx.Statement.Schema != nil && tx.Statement.Schema.Name == "ChatReceipt" {
			_ = tx.AddError(ErrPendingSave)
		}
	}); err != nil {
		t.Fatal(err)
	}
	item.Started, item.standaloneSteer = true, true
	if err := store.Save("session", []PendingTurn{item}); !errors.Is(err, ErrPendingSave) {
		t.Fatalf("activation survived a failed receipt update: %v", err)
	}
	if q, err := store.ReadQueue(ctx, "session", false); err != nil || len(q) != 1 || q[0].Started {
		t.Fatalf("activation did not roll back: %+v %v", q, err)
	}
	if got, err := store.steerReceipt(ctx, "session", item.RequestID, item.ID); err != nil || got != SteerOutcomeUnset {
		t.Fatalf("uncommitted result: %q %v", got, err)
	}
	fail = false
	if err := store.Save("session", []PendingTurn{item}); err != nil {
		t.Fatal(err)
	}
	if err := store.Save("session", nil); err != nil {
		t.Fatal(err)
	}
	for _, cause := range []error{ErrNotFound, ErrQueueReplaced, ErrSteerUnconfirmed} {
		got, err := store.SettleSteer(ctx, "session", item.RequestID, item.ID, SteerOutcomeUnset, cause)
		if err != nil || got != SteerOutcomeNext {
			t.Fatalf("late result with %v: %q %v", cause, got, err)
		}
	}
	if got, err := store.SettleSteer(ctx, "session", item.RequestID, "other", SteerOutcomeUnset, ErrNotFound); got != SteerOutcomeUnset || !errors.Is(err, ErrNotFound) {
		t.Fatal("the outcome was reused for a different input")
	}
}

func TestStandaloneSteerRequiresDurableDecision(t *testing.T) {
	db := databasetest.TemporarySQLite(t)
	store := NewPendingStore(db).Fenced()
	item := PendingTurn{ID: "turn", RequestID: "request", Payload: []byte("{}")}
	if err := store.Save("session", []PendingTurn{item}); err != nil {
		t.Fatal(err)
	}
	const skip = "CREATE TRIGGER skip BEFORE UPDATE OF steer_outcome ON chat_receipts BEGIN SELECT RAISE(IGNORE); END"
	if err := db.Exec(skip).Error; err != nil {
		t.Fatal(err)
	}
	item.Started, item.standaloneSteer = true, true
	if err := store.Save("session", []PendingTurn{item}); !errors.Is(err, ErrPendingSave) {
		t.Fatalf("skipped decision authorized dispatch: %v", err)
	}
	q, err := store.ReadQueue(t.Context(), "session", false)
	if err != nil || len(q) != 1 || q[0].Started {
		t.Fatalf("unconfirmed activation persisted: %+v %v", q, err)
	}
	if err := db.Exec("DROP TRIGGER skip").Error; err != nil {
		t.Fatal(err)
	}
	if err := store.Save("session", []PendingTurn{item}); err != nil {
		t.Fatal(err)
	}
	if saved, err := store.steerReceipt(t.Context(), "session", item.RequestID, item.ID); err != nil || saved != SteerOutcomeNext {
		t.Fatalf("decision after retry: %q %v", saved, err)
	}
}

func TestStandaloneSteerKeepsSettledOutcome(t *testing.T) {
	for _, outcome := range []SteerOutcome{SteerOutcomeNext, SteerOutcomeQueued, SteerOutcomeJoined} {
		store := NewPendingStore(databasetest.TemporarySQLite(t)).Fenced()
		item := PendingTurn{ID: "turn", RequestID: "request", Payload: []byte("{}")}
		if err := store.Save("session", []PendingTurn{item}); err != nil {
			t.Fatal(err)
		}
		if err := store.SaveSteerReceipt(t.Context(), "session", item.RequestID, item.ID, outcome); err != nil {
			t.Fatal(err)
		}
		item.Started, item.standaloneSteer = true, true
		if err := store.Save("session", []PendingTurn{item}); err != nil {
			t.Fatal(err)
		}
		if got, err := store.steerReceipt(t.Context(), "session", item.RequestID, item.ID); err != nil || got != outcome {
			t.Fatalf("existing %q overwritten: %q %v", outcome, got, err)
		}
	}
}

func TestSettleSteerAfterReplacement(t *testing.T) {
	testQueueStores(t, checkReplacedSteer)
}

func checkReplacedSteer(t *testing.T, db *gorm.DB) {
	t.Helper()
	for _, tc := range []struct {
		name               string
		started, withdrawn bool
		payload            string
		saved, want        SteerOutcome
		wantErr            error
	}{
		{name: "waiting", want: SteerOutcomeQueued},
		{name: "started", started: true, want: SteerOutcomeNext},
		{name: "withdrawn", withdrawn: true, wantErr: ErrQueueReplaced},
		{name: "joined", withdrawn: true, saved: SteerOutcomeJoined, want: SteerOutcomeJoined},
		{name: "already queued", started: true, saved: SteerOutcomeQueued, want: SteerOutcomeQueued},
		{name: "delivery in progress", payload: `{"SteerTargetID":"other"}`, wantErr: ErrQueueReplaced},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx := t.Context()
			store := NewPendingStore(db).Fenced()
			key := tc.name
			item := PendingTurn{ID: key, RequestID: "request", Started: tc.started, Payload: []byte("{}")}
			if tc.payload != "" {
				item.Payload = []byte(tc.payload)
			}
			if err := store.Save(key, []PendingTurn{item}); err != nil {
				t.Fatal(err)
			}
			if tc.withdrawn {
				if err := store.Save(key, nil); err != nil {
					t.Fatal(err)
				}
			}
			if tc.saved != SteerOutcomeUnset {
				if err := store.SaveSteerReceipt(ctx, key, item.RequestID, item.ID, tc.saved); err != nil {
					t.Fatal(err)
				}
			}
			got, err := store.SettleSteer(ctx, key, item.RequestID, item.ID, SteerOutcomeUnset, ErrQueueReplaced)
			saved, readErr := store.steerReceipt(ctx, key, item.RequestID, item.ID)
			if !errors.Is(err, tc.wantErr) || got != tc.want || readErr != nil || saved != tc.want {
				t.Fatalf("settled=%q err=%v saved=%q read=%v", got, err, saved, readErr)
			}
		})
	}
}

func TestReplacedSteerRequiresMatchingReceiptAndDurableDecision(t *testing.T) {
	db := databasetest.TemporarySQLite(t)
	store := NewPendingStore(db)
	first := PendingTurn{ID: "first", RequestID: "one", Payload: []byte("{}")}
	second := PendingTurn{ID: "second", RequestID: "two", Payload: []byte("{}")}
	if err := store.Save("session", []PendingTurn{first, second}); err != nil {
		t.Fatal(err)
	}
	check := func(requestID string, cause, want error) {
		t.Helper()
		got, err := store.SettleSteer(t.Context(), "session", requestID, second.ID, SteerOutcomeUnset, cause)
		if got != SteerOutcomeUnset || !errors.Is(err, want) {
			t.Fatalf("settled=%q err=%v want=%v", got, err, want)
		}
	}
	check(first.RequestID, ErrQueueReplaced, ErrQueueReplaced)
	check(second.RequestID, ErrEditExpired, ErrEditExpired)
	if err := db.Exec("CREATE TRIGGER skip BEFORE UPDATE OF steer_outcome ON chat_receipts BEGIN SELECT RAISE(IGNORE); END").Error; err != nil {
		t.Fatal(err)
	}
	check(second.RequestID, ErrQueueReplaced, ErrPendingSave)
	for _, item := range []PendingTurn{first, second} {
		if got, err := store.steerReceipt(t.Context(), "session", item.RequestID, item.ID); err != nil || got != SteerOutcomeUnset {
			t.Fatalf("unexpected outcome %q: %q %v", item.ID, got, err)
		}
	}
}

func TestReplacedSteerCannotInferDeliveryFromUnreadableInput(t *testing.T) {
	db := databasetest.TemporarySQLite(t)
	store := NewPendingStore(db)
	item := PendingTurn{ID: "turn", RequestID: "request", Payload: []byte("{")}
	if err := store.Save("session", []PendingTurn{item}); err != nil {
		t.Fatal(err)
	}
	settle := func() (SteerOutcome, error) {
		return store.SettleSteer(t.Context(), "session", item.RequestID, item.ID, SteerOutcomeUnset, ErrQueueReplaced)
	}
	out, err := settle()
	if app, ok := errors.AsType[*apperr.Error](err); !ok || app.Code != apperr.APIServiceUnavailable || out != SteerOutcomeUnset {
		t.Fatalf("malformed input settled as %q: %v", out, err)
	}
	if err := db.Callback().Query().Before("gorm:query").Register("test:unreadable_waiter", func(tx *gorm.DB) {
		if tx.Statement.Schema != nil && tx.Statement.Schema.Name == "ChatPendingTurn" {
			_ = tx.AddError(ErrPendingSave)
		}
	}); err != nil {
		t.Fatal(err)
	}
	if got, err := settle(); got != SteerOutcomeUnset || !errors.Is(err, ErrPendingSave) {
		t.Fatalf("unreadable waiter settled as %q: %v", got, err)
	}
	if err := store.ConfirmSteer("session", item.ID); err != nil {
		t.Fatal(err)
	}
	if got, err := settle(); got != SteerOutcomeJoined || err != nil {
		t.Fatalf("lost confirmed receipt: %q %v", got, err)
	}
}
