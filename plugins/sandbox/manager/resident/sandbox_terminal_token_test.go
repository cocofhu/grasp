package resident

import (
	"context"
	"errors"
	"strings"
	"testing"

	"golang.org/x/crypto/ssh"

	"github.com/cocofhu/grasp/plugins/sandbox/gateway/sandboxtest"
	sandboxschema "github.com/cocofhu/grasp/plugins/sandbox/records/schema"
)

func TestOpenTerminalPassesSandboxToken(t *testing.T) {
	db := newTestDB(t)
	ds := &dockerState{}
	s := newSandboxService(t, db, ds)
	ctx := context.Background()
	const token = "terminal-sandbox-token"
	row := &sandboxschema.Sandbox{ProjectOwner: "alice", ProjectID: "terminal", Name: sandboxtest.LocalID("grasp-sb-term-tok"), Status: "running", Token: token}
	if err := db.Create(row).Error; err != nil {
		t.Fatal(err)
	}
	ds.setStatus(row.Name, "running")
	ds.fg.ServeSSH(t, row.Name, &ssh.ServerConfig{
		PasswordCallback: func(_ ssh.ConnMetadata, password []byte) (*ssh.Permissions, error) {
			if string(password) != token {
				return nil, errors.New("unexpected terminal credential")
			}
			return &ssh.Permissions{}, nil
		},
	})
	if term, err := s.OpenTerminal(ctx, row.ID, "bob", ""); err == nil {
		_ = term.Close()
		t.Fatal("another owner opened a terminal")
	}
	term, err := s.OpenTerminal(ctx, row.ID, row.ProjectOwner, "")
	if err != nil {
		t.Fatal(err)
	}
	_ = term.Close()
	// A failed password check must not disclose the stored token.
	if err := db.Model(row).Update("token", "invalid-"+token).Error; err != nil {
		t.Fatal(err)
	}
	if term, err := s.OpenTerminal(ctx, row.ID, row.ProjectOwner, ""); err == nil {
		_ = term.Close()
		t.Fatal("unexpected terminal access with the wrong sandbox token")
	} else if strings.Contains(err.Error(), token) || strings.Contains(err.Error(), "PRIVATE KEY") || strings.Contains(err.Error(), "ROOT_PASSWORD") {
		t.Fatal("terminal error contains a secret")
	}
}

func TestProjectTerminalDoesNotWakeOrFollowReplacement(t *testing.T) {
	f := newStopFixture(t)
	row := f.recovery(t)
	if term, release, err := f.sbx.AcquireTerminal(t.Context(), row.ID, row.ProjectOwner, "", row.Name+"-old"); err == nil || term != nil {
		release()
		t.Fatal("member followed the replacement allocation")
	}
	f.fg.SetStatus(row.Name, "paused")
	if term, release, err := f.sbx.AcquireTerminal(t.Context(), row.ID, row.ProjectOwner, "", row.Name); err == nil || term != nil {
		release()
		t.Fatal("member woke a paused guest")
	}
}
