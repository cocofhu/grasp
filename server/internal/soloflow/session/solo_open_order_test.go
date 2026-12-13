package session

import (
	"context"
	"errors"
	"testing"
	"time"

	"gorm.io/gorm"

	"github.com/cocofhu/grasp/internal/models"
	sandboxrecord "github.com/cocofhu/grasp/internal/sandbox/record"
	"github.com/cocofhu/grasp/internal/soloflow"
)

// Hold the return from the real opener until its startup callback has finished.
// This reproduces a fast gateway without relying on goroutine scheduling.
type fastOpeningResidents struct {
	SoloResidents
	last soloflow.SoloSandboxOptions
}

func (r *fastOpeningResidents) OpenSoloSandbox(ctx context.Context, opts soloflow.SoloSandboxOptions) (*sandboxrecord.Resident, error) {
	r.last = opts
	done := make(chan struct{})
	ready, fail := opts.OnReady, opts.OnFail
	opts.OnReady = func(id uint) {
		ready(id)
		close(done)
	}
	opts.OnFail = func(id uint, err error) {
		fail(id, err)
		close(done)
	}
	sb, err := r.SoloResidents.OpenSoloSandbox(ctx, opts)
	if err != nil {
		return nil, err
	}
	select {
	case <-done:
		return sb, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

func TestSoloReadyBeforeOpenReturns(t *testing.T) {
	acp, port := fakeACPServer(t)
	defer acp.Close()
	solo, _, _, _ := newSoloFixture(t, port, 1)
	solo.sbx = &fastOpeningResidents{SoloResidents: solo.sbx}
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	view, err := solo.Create(ctx, "alice", SoloCreateInput{AgentName: "agentA", Text: "hello"})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _, _ = solo.Close(ctx, view.ID, "alice") }()
	if view.Status != models.SoloStatusRunning || view.SandboxID == 0 {
		t.Fatalf("ready callback lost: status=%s sandbox=%d", view.Status, view.SandboxID)
	}
	waitFor(t, "first turn answered", func() bool {
		messages, _ := solo.Messages(view.ID, "alice")
		return len(messages) == 2 && messages[1].Content == "hi" && messages[1].Status == "ok"
	})
}

func TestSoloFailureBeforeOpenReturns(t *testing.T) {
	acp, port := fakeACPServer(t)
	defer acp.Close()
	solo, _, gateway, _ := newSoloFixture(t, port, 1)
	fast := &fastOpeningResidents{SoloResidents: solo.sbx}
	solo.sbx = fast
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	gateway.FailCreate = true
	view, err := solo.Create(ctx, "alice", SoloCreateInput{AgentName: "agentA"})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _, _ = solo.Close(ctx, view.ID, "alice") }()
	if view.Status != models.SoloStatusError || view.SandboxID == 0 || view.Error == "" {
		t.Fatalf("failure callback lost: status=%s sandbox=%d error=%q", view.Status, view.SandboxID, view.Error)
	}
	first := fast.last
	gateway.FailCreate = false
	next, err := solo.Restart(ctx, view.ID, "alice")
	if err != nil {
		t.Fatal(err)
	}
	if next.Status != models.SoloStatusRunning || next.SandboxID == 0 || next.SandboxID == view.SandboxID {
		t.Fatalf("restart: status=%s sandbox=%d", next.Status, next.SandboxID)
	}
	first.OnFail(view.SandboxID, errors.New("late startup error"))
	current, err := solo.Load(view.ID)
	if err != nil || current.Status != models.SoloStatusRunning || current.SandboxID != next.SandboxID || current.Error != "" {
		t.Fatalf("stale callback changed the restarted session: %+v, %v", current, err)
	}
}

func TestSoloBindingFailureReleasesReservation(t *testing.T) {
	solo, sbx, gateway, db := newSoloFixture(t, 0, 1)
	const callback = "reject-solo-binding"
	rejected := errors.New("session binding unavailable")
	if err := db.Callback().Update().Before("gorm:update").Register(callback, func(tx *gorm.DB) {
		if tx.Statement.Table == "solo_sessions" {
			_ = tx.AddError(rejected)
		}
	}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Callback().Update().Remove(callback) })
	if _, err := solo.Create(t.Context(), "alice", SoloCreateInput{AgentName: "agentA"}); !errors.Is(err, rejected) {
		t.Fatalf("binding error = %v, want %v", err, rejected)
	}
	if capacity, err := sbx.Capacity(); err != nil || capacity.Used != 0 {
		t.Fatalf("reservation was not released: %+v, %v", capacity, err)
	}
	if gateway.LastCreateEnv() != nil {
		t.Fatal("an unbound session launched a sandbox")
	}
}
