package service

import (
	"testing"

	"backend/internal/provider"
)

// toolsBridge opens a session after the platform announced gen, as the
// server's connect frame does; gen < 0 opens it without an announcement.
func toolsBridge(t *testing.T, agent *lifeAgent, gen int64) (*Bridge, *lifeSess) {
	t.Helper()
	b := NewBridge()
	b.agentProvider = agent
	b.turnIdle, b.turnMax = 0, 0
	if gen >= 0 {
		b.NoteToolsGeneration(gen)
	}
	auto := true
	if _, err := b.connect(openSpec{cwd: t.TempDir(), auto: &auto}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_, sessions := agent.opened()
		for _, s := range sessions {
			s.die()
		}
	})
	_, sessions := agent.opened()
	return b, sessions[0]
}

func TestChangedToolsGenerationRecyclesTheAgentBeforeTheNextTurn(t *testing.T) {
	agent := &lifeAgent{transport: provider.LongLived, loadsTools: true}
	b, first := toolsBridge(t, agent, 0)
	b.NoteToolsGeneration(0)
	takeTurn(t, b, first)
	if opens, _ := agent.opened(); len(opens) != 1 {
		t.Fatal("an unchanged generation recycled the agent")
	}
	b.NoteToolsGeneration(1)
	runOnReplacement(t, b, agent, first)
	b.mu.Lock()
	opened := b.sessToolsGen
	b.mu.Unlock()
	if opened != 1 {
		t.Fatalf("the replacement opened with generation %d, want 1", opened)
	}
}

func TestToolsGenerationKeepsTheAgent(t *testing.T) {
	t.Run("provider follows list_changed", func(t *testing.T) {
		agent := &lifeAgent{transport: provider.LongLived}
		b, first := toolsBridge(t, agent, 0)
		b.NoteToolsGeneration(1)
		keepsAgent(t, b, agent, first)
	})
	t.Run("session opened before any announcement", func(t *testing.T) {
		agent := &lifeAgent{transport: provider.LongLived, loadsTools: true}
		b, first := toolsBridge(t, agent, -1)
		b.NoteToolsGeneration(3)
		keepsAgent(t, b, agent, first)
	})
}

func keepsAgent(t *testing.T, b *Bridge, agent *lifeAgent, first *lifeSess) {
	t.Helper()
	if err := b.ChatWithLimits("turn", "t1", "chat", nil, 0, 0); err != nil {
		t.Fatal(err)
	}
	awaitPrompt(t, first)
	close(first.release)
	if opens, _ := agent.opened(); len(opens) != 1 {
		t.Fatal("the agent was recycled")
	}
}
