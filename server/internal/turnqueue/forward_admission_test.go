package turnqueue

import (
	"errors"
	"testing"

	"github.com/cocofhu/grasp/internal/databasetest"
	turnqueueschema "github.com/cocofhu/grasp/internal/turnqueue/schema"
)

type admissionKey string

func (k admissionKey) ReceiptKey() (string, string) { return string(k), "digest" }

func TestForwardAdmissionRequiresUnsettledKeyForReroute(t *testing.T) {
	db := databasetest.TemporarySQLite(t)
	p := NewPendingStore(db)
	ctx := t.Context()
	const key = admissionKey("request")
	head := PendingTurn{ID: "head", Started: true, Payload: []byte(`{"Claim":"new"}`)}
	if err := p.Save("session", []PendingTurn{head}); err != nil {
		t.Fatal(err)
	}
	if p.canReroute(ctx, "session", "head", "old", admissionKey("")) ||
		p.canReroute(ctx, "session", "head", "new", key) ||
		!p.canReroute(ctx, "session", "head", "old", key) {
		t.Fatal("mismatched claim or request guard")
	}
	for _, id := range []string{"session", "peer"} {
		if err := db.Create(&turnqueueschema.ChatReceipt{SessionID: id, RequestID: "request", TurnID: "input", Digest: "digest"}).Error; err != nil {
			t.Fatal(err)
		}
	}
	if p.canReroute(ctx, "session", "head", "old", key) {
		t.Fatal("admitted input offered twice")
	}
	if err := p.ConfirmSteer("session", "input"); err != nil {
		t.Fatal(err)
	}
	if err := p.ConfirmSteer("session", "input"); err != nil {
		t.Fatal(err)
	}
	if got, err := p.steerReceipt(ctx, "session", "request", "input"); err != nil || got != SteerOutcomeJoined {
		t.Fatalf("confirmation %q %v", got, err)
	}
	if got, err := p.steerReceipt(ctx, "peer", "request", "input"); err != nil || got != SteerOutcomeUnset {
		t.Fatalf("other session %q %v", got, err)
	}
	if err := p.SaveSteerReceipt(ctx, "peer", "request", "input", SteerOutcomeNext); err != nil {
		t.Fatal(err)
	}
	if err := p.ConfirmSteer("peer", "input"); err != nil {
		t.Fatal(err)
	}
	if got, err := p.steerReceipt(ctx, "peer", "request", "input"); err != nil || got != SteerOutcomeNext {
		t.Fatalf("late event replaced %q %v", got, err)
	}
}

func TestForwardAdmissionBeforePublishingPayload(t *testing.T) {
	db := databasetest.TemporarySQLite(t)
	p := NewPendingStore(db)
	ctx := t.Context()
	failed := errors.New("encoding failed")
	encode := func() ([]byte, error) { return nil, failed }
	key := admissionKey("request")
	if _, remote, err := p.ForwardAdmission(ctx, "empty", key, encode); remote || err != nil {
		t.Fatalf("idle queue %v %v", remote, err)
	}
	head := PendingTurn{ID: "head", Started: true, Payload: []byte(`{}`)}
	if err := p.Save("session", []PendingTurn{head}); err != nil {
		t.Fatal(err)
	}
	if _, _, err := p.ForwardAdmission(ctx, "session", key, encode); !errors.Is(err, ErrQueueReplaced) {
		t.Fatalf("missing claim %v", err)
	}
	head.Payload = []byte(`{"Claim":"current"}`)
	if err := p.Save("session", []PendingTurn{head}); err != nil {
		t.Fatal(err)
	}
	if _, _, err := p.ForwardAdmission(ctx, "session", key, encode); !errors.Is(err, failed) {
		t.Fatalf("encoding error %v", err)
	}
	if !p.matches("session", []PendingTurn{head}) {
		t.Fatal("failed forwarding modified queue")
	}
}
