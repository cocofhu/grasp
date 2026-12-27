package api

import (
	"errors"
	"testing"

	"sandbox-gateway/internal/driver"

	"github.com/cocofhu/grasp/link"
)

// B replaces the workload while A still holds the previous registration.
func (p *runnerPool) coldStart(t *testing.T) {
	t.Helper()
	id, svc := p.agent.Instance, p.b.svc
	if err := svc.Stop(t.Context(), id, 1); err != nil {
		t.Fatal(err)
	}
	if err := svc.StartPrepared(t.Context(), id, driver.StartOptions{RuntimeBinding: p.agent.Binding()}); err != nil {
		t.Fatal(err)
	}
	waitRunning(t, svc, id)
	row, err := svc.Get(id)
	if err != nil {
		t.Fatal(err)
	}
	env, err := row.Env()
	if err != nil {
		t.Fatal(err)
	}
	next := link.Agent{
		Pool: env[link.PoolEnv], Instance: env[link.InstanceEnv],
		Generation: env[link.GenerationEnv], Key: env[link.RunnerKeyEnv],
	}
	if next.Instance != id || next.Pool != p.agent.Pool || next.Generation == p.agent.Generation ||
		next.Key == p.agent.Key || next.Binding() == p.agent.Binding() {
		t.Fatal("cold start did not rotate the launch for the same sandbox")
	}
	p.agent = next
}

func (p *runnerPool) checkLaunch(t *testing.T, old link.Agent, holder *replica) {
	t.Helper()
	p.online(t, holder != nil)
	stale := runnerPool{agent: old}
	staleKey, staleGeneration := p.agent, p.agent
	staleKey.Key, staleGeneration.Generation = old.Key, old.Generation
	for _, entry := range []*replica{p.a, p.b} {
		for _, invalid := range []link.Agent{old, staleKey, staleGeneration} {
			checkDeclined(t, entry.svc, runnerRequest(invalid, link.RegistrationPath))
		}
		if err := stale.call(t.Context(), entry); !errors.Is(err, link.ErrOffline) {
			t.Fatal("obsolete launch", err)
		}
		p.check(t, entry, entry, false)
		err := p.call(t.Context(), entry)
		if holder == nil {
			if !errors.Is(err, link.ErrOffline) {
				t.Fatal("unregistered replacement", err)
			}
			p.check(t, entry, entry, false)
			continue
		}
		if err != nil {
			t.Fatal(err)
		}
		p.check(t, entry, holder, true)
	}
}

func TestRunnerColdStartAcrossReplicas(t *testing.T) {
	p := newRunnerPool(t)
	p.connect(t, p.a)
	p.online(t, true)
	if err := p.call(t.Context(), p.a); err != nil {
		t.Fatal(err)
	}
	p.check(t, p.a, p.a, true)

	old := p.agent
	p.coldStart(t)
	p.checkLaunch(t, old, nil)
	// A remote lease for the old WSS can still exist before B registers.
	for _, entry := range []*replica{p.a, p.b} {
		if entry.svc.RunnerOnline(t.Context(), old.Instance, old.Binding()) {
			t.Error("old launch reported online after replacement")
		}
	}
	disconnect := p.connect(t, p.b)
	p.checkLaunch(t, old, p.b)

	// The current launch can reconnect on another replica without rotating its binding.
	disconnect()
	p.online(t, false)
	p.connect(t, p.a)
	p.checkLaunch(t, old, p.a)
}
