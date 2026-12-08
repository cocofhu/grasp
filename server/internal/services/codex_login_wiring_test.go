package services

import (
	"context"
	"testing"
	"time"

	"github.com/cocofhu/grasp/internal/credential/api"
	"github.com/cocofhu/grasp/internal/modelconfig"
	"github.com/cocofhu/grasp/internal/runtime"
)

func TestCodexLoginConstructorWiresCredentialAndSandboxBeforeStart(t *testing.T) {
	setCredentialKey(t)
	db := newTestDB(t)
	creds := NewCredentialService(db, modelconfig.DeleteConnectionsForCredential)
	hub := runtime.NewCodexLoginHub(nil)
	endpoint := newFakeOpenAI(t)
	manager := NewCodexLoginManager(creds, hub, CodexLoginManagerConfig{AuthBaseURL: endpoint.srv.URL})
	t.Cleanup(manager.Stop)

	access := testAccess(0, time.Now().Add(240*time.Hour))
	view, err := creds.Create(CredentialInput{
		Purpose: "tool_auth", ToolID: "codex", Type: "ai", Provider: "codex", Name: "Codex",
		Value: testCodexLogin(t, access, "rt-0"),
	})
	if err != nil {
		t.Fatal(err)
	}
	manager.bg.Wait()
	rows, err := creds.List()
	if err != nil || len(rows) != 1 || rows[0].ID != view.ID || rows[0].CodexLogin == nil || rows[0].CodexLogin.Status != api.CodexLoginOK {
		t.Fatalf("credential hook did not report the login: %+v, %v", rows, err)
	}

	ctx := context.Background()
	initial, version, err := hub.Prepare(ctx, view.ID, "unused fallback")
	if err != nil || version != runtime.CodexCopyVersion(initial) {
		t.Fatalf("sandbox hub did not use the credential source: %q, %v", version, err)
	}
	assertSandboxCopy(t, initial, access)
	writes := make(chan uint64, 1)
	file := &persistedCodexFile{
		memCodexFile: memCodexFile{body: initial},
		beforeWrite: func() error {
			stored, err := creds.ReadCodexLogin(view.ID)
			if err == nil {
				writes <- stored.Revision
			}
			return err
		},
	}
	unregister := hub.Register(view.ID, "sandbox:fixture", file, "/root/.codex/auth.json", version)
	defer unregister()

	newCopy, newVersion, err := manager.ForceRefresh(ctx, view.ID, "")
	if err != nil || newVersion == version || endpoint.calls.Load() != 1 {
		t.Fatalf("renewal did not rotate the login once: %q, %v, calls=%d", newVersion, err, endpoint.calls.Load())
	}
	select {
	case revision := <-writes:
		if revision != view.SecretRevision+1 {
			t.Fatalf("sandbox saw credential revision %d before the successful save", revision)
		}
	default:
		t.Fatal("renewal did not update the registered sandbox")
	}
	body, count := file.get()
	if body != newCopy || count != 1 {
		t.Fatalf("sandbox update did not match the renewed copy: writes=%d", count)
	}
	assertSandboxCopy(t, body, "")
}

type persistedCodexFile struct {
	memCodexFile
	beforeWrite func() error
}

func (f *persistedCodexFile) WriteFileAtomic(ctx context.Context, path string, body []byte) error {
	if err := f.beforeWrite(); err != nil {
		return err
	}
	return f.memCodexFile.WriteFileAtomic(ctx, path, body)
}
