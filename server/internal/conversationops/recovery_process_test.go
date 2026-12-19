package conversationops

import (
	"context"
	"testing"
	"time"
)

type recoveryProbe struct {
	steps   chan string
	release chan struct{}
}

func (p recoveryProbe) RecoverProjectSandboxes(ctx context.Context) {
	p.steps <- "recover"
	select {
	case <-ctx.Done():
	case <-p.release:
	}
}

func (p recoveryProbe) RunProjectRecovery(ctx context.Context, _ func()) {
	if ctx.Err() != nil {
		p.steps <- "poll canceled"
		return
	}
	p.steps <- "poll"
}

func TestRecoveryProcessRestoresQueueAfterFirstProbe(t *testing.T) {
	for _, scenario := range []struct {
		name   string
		cancel bool
		want   []string
	}{
		{name: "restores before polling", want: []string{"restore", "poll"}},
		{name: "drain skips restoration", cancel: true, want: []string{"poll canceled"}},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			probe := recoveryProbe{steps: make(chan string, 3), release: make(chan struct{})}
			process := NewRecoveryProcess(probe, func() { probe.steps <- "restore" })
			t.Cleanup(process.Stop)
			process.Start(t.Context())
			expect := func(want string) {
				t.Helper()
				select {
				case got := <-probe.steps:
					if got != want {
						t.Fatalf("step = %q, want %q", got, want)
					}
				case <-time.After(5 * time.Second):
					t.Fatalf("timed out waiting for %q", want)
				}
			}
			expect("recover")
			if scenario.cancel {
				process.Stop()
			} else {
				close(probe.release)
			}
			for _, step := range scenario.want {
				expect(step)
			}
		})
	}
}
