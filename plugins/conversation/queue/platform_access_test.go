package turnqueue

import (
	"crypto/sha256"
	"slices"
	"testing"

	grantsapi "github.com/cocofhu/grasp/plugins/agent/api/grants"
)

func TestPlatformGrant(t *testing.T) {
	const now = int64(1000)
	binding := PlatformBinding{
		Target: PlatformTarget{TenantID: "installation", PoolID: "pool", InstanceID: "instance", Generation: "launch",
			SessionID: "session", ChatID: "chat", TurnID: "turn", OperationID: "operation"},
		Subject: PlatformSubject{UserID: "alice", ProjectID: "project", AgentName: "reader", SandboxID: 1, ChatVersion: 2},
		Tools:   []string{grantsapi.ToolAskForm, grantsapi.ToolAskQuestion},
	}
	var grant PlatformGrant
	for _, tools := range [][]string{nil, {grantsapi.ToolAskQuestion, grantsapi.ToolSetPreview}, {"unknown"}} {
		if token, err := grant.issue(binding, tools, now); err == nil || token.ForRunner() != "" || grant.PlatformBinding != nil {
			t.Fatal("invalid scope granted")
		}
	}
	tools := []string{grantsapi.ToolAskQuestion, grantsapi.ToolAskQuestion}
	token, err := grant.issue(binding, tools, now)
	if err != nil {
		t.Fatal(err)
	}
	tools[0] = grantsapi.ToolAskForm
	digest := sha256.Sum256([]byte(token.ForRunner()))
	until := now + platformLifetime.Milliseconds()
	caps, err := grant.capabilities(binding, digest, until-1)
	if err != nil || !slices.Equal(caps.Tools, []string{grantsapi.ToolAskQuestion}) {
		t.Fatal("wrong tool ceiling or premature expiry")
	}
	if caps, err := grant.capabilities(binding, digest, until); err == nil || caps != nil {
		t.Fatal("expiry must be exclusive")
	}
	for name, change := range map[string]func(*PlatformBinding){
		"pool":       func(b *PlatformBinding) { b.Target.PoolID = "other" },
		"instance":   func(b *PlatformBinding) { b.Target.InstanceID = "other" },
		"generation": func(b *PlatformBinding) { b.Target.Generation = "other" },
		"worker":     func(b *PlatformBinding) { b.Target.WorkerGeneration = "other" },
		"session":    func(b *PlatformBinding) { b.Target.SessionID = "other" },
		"chat":       func(b *PlatformBinding) { b.Target.ChatID = "other" },
		"turn":       func(b *PlatformBinding) { b.Target.TurnID = "other" },
		"tenant":     func(b *PlatformBinding) { b.Target.TenantID = "other" },
		"operation":  func(b *PlatformBinding) { b.Target.OperationID = "other" },
		"owner":      func(b *PlatformBinding) { b.Subject.UserID = "other" },
		"project":    func(b *PlatformBinding) { b.Subject.ProjectID = "other" },
		"agent":      func(b *PlatformBinding) { b.Subject.AgentName = "other" },
		"sandbox":    func(b *PlatformBinding) { b.Subject.SandboxID++ },
		"version":    func(b *PlatformBinding) { b.Subject.ChatVersion++ },
	} {
		changed := binding
		change(&changed)
		if _, err := grant.capabilities(changed, digest, now); err == nil {
			t.Errorf("grant followed changed %s", name)
		}
	}
	binding.Tools = []string{grantsapi.ToolAskForm}
	if caps, err := grant.capabilities(binding, digest, now); err != nil || len(caps.Tools) != 0 {
		t.Fatal("live grant expanded issuance scope")
	}
	grant.PlatformDigest = nil
	grant.PlatformExpiresAt = 0
	if _, err := grant.capabilities(binding, digest, now); err == nil {
		t.Fatal("revoked grant still usable")
	}
	if _, err := grant.issue(binding, binding.Tools, now); err == nil {
		t.Fatal("revoked grant reissued")
	}
}

func TestPlatformAccessRequiresAnOperationOwner(t *testing.T) {
	ctx := t.Context()
	var access *PlatformAccess
	if got, err := access.Issue(ctx, PlatformTurn{}, []string{grantsapi.ToolAskForm}); err == nil || got.ForRunner() != "" {
		t.Fatal("issued without owner")
	}
	if err := access.Authorize(ctx, "", "fixture", grantsapi.ToolAskForm); err == nil {
		t.Fatal("authorized without owner")
	}
}
