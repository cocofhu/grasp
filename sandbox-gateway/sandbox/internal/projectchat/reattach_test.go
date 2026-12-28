package projectchat

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"testing"
)

func TestReattachReusesWorkerBinding(t *testing.T) {
	workspace := t.TempDir()
	body, err := json.Marshal(launchConfig{CWD: workspace, Env: map[string]string{"AGENT_PROVIDER": "opencode"}})
	if err != nil {
		t.Fatal(err)
	}
	original := &worker{digest: sha256.Sum256(body), generation: "worker-one", done: make(chan struct{})}
	m := &Manager{workspace: workspace, chats: map[string]*worker{"chat": original}, changing: make(map[string]chan struct{})}
	for range 2 {
		ctx, detach := context.WithCancel(t.Context())
		finish, err := m.beginChange(ctx, "chat")
		if err != nil {
			detach()
			t.Fatal(err)
		}
		w, err := m.bind(ctx, "chat", body)
		finish()
		detach()
		if err != nil || w != original || m.lookup("chat") != original || w.generation != "worker-one" || w.exited() {
			t.Fatalf("same binding lost its worker on reconnect: %v", err)
		}
	}
}
