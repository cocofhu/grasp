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
	endpoint := sandboxtest.StartEchoSSHD(t, &ssh.ServerConfig{
		PasswordCallback: func(_ ssh.ConnMetadata, password []byte) (*ssh.Permissions, error) {
			if string(password) != token {
				return nil, errors.New("unexpected terminal credential")
			}
			return &ssh.Permissions{}, nil
		},
	})
	ds.fg.SetEndpoints(row.Name, map[string]string{"session": "127.0.0.1:34567", "ssh": endpoint})
	term, err := s.OpenTerminal(ctx, row.ID)
	if err != nil {
		t.Fatal(err)
	}
	_ = term.Close()
	// A failed password check must not disclose the stored token.
	if err := db.Model(row).Update("token", "invalid-"+token).Error; err != nil {
		t.Fatal(err)
	}
	if term, err := s.OpenTerminal(ctx, row.ID); err == nil {
		_ = term.Close()
		t.Fatal("unexpected terminal access with the wrong sandbox token")
	} else if strings.Contains(err.Error(), token) || strings.Contains(err.Error(), "PRIVATE KEY") || strings.Contains(err.Error(), "ROOT_PASSWORD") {
		t.Fatal("terminal error contains a secret")
	}
}
