package gateway

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"time"
)

// The writer controls private SSH access, never the launch or host key.
type workspaceWriter struct {
	token  string
	life   context.Context
	revoke context.CancelFunc
}

func (m *Manager) waitResume(ctx context.Context, id string, check func(context.Context) error) (*Sandbox, error) {
	row, err := m.gw.waitRunning(ctx, id, m.createTimeout, true)
	if err != nil {
		return nil, err
	}
	if row.WorkspaceRevision == "" {
		return m.Attach(ctx, id)
	}
	client, _, err := m.gw.resolveID(id)
	if err != nil || client.bridge == nil || row.validateWorkspace() != nil {
		return nil, errors.New("cannot bind workspace restore")
	}
	if err := check(ctx); err != nil {
		return nil, err
	}
	req := map[string]string{"runtimeBinding": row.RuntimeBinding, "workspaceDir": row.WorkspaceDir, "revision": row.WorkspaceRevision}
	var grant struct{ Writer string }
	if err := m.gw.sandboxControl(ctx, http.MethodPost, id, "/workspace", req, &grant); err != nil {
		return nil, err
	}
	if err := check(ctx); err != nil {
		return nil, err
	}
	if grant.Writer == "" || grant.Writer == row.RuntimeBinding {
		return nil, errors.New("invalid workspace writer")
	}
	sb, err := m.sandboxFromGW(row)
	if err != nil {
		return nil, err
	}
	life, revoke := context.WithCancel(ctx)
	sb.restoreWriter = &workspaceWriter{token: grant.Writer, life: life, revoke: revoke}
	return sb, nil
}

// RestoringWorkspace distinguishes a fresh writer from a retained process.
func (s *Sandbox) RestoringWorkspace() bool { return s.restoreWriter != nil }

// ConfirmWorkspace consumes the temporary writer after project validation.
// Never follow a concurrent replacement to a different set of endpoints.
func (s *Sandbox) ConfirmWorkspace(ctx context.Context, check func(context.Context) error) error {
	if s.restoreWriter == nil {
		return nil
	}
	if err := s.restoreWriter.life.Err(); err != nil {
		return err
	}
	if err := check(ctx); err != nil {
		return err
	}
	// An empty project can have no checkout to validate. Check the actual
	// two guest roots, including on VM restores that need no archive.
	cmd, err := newSafeCmd("python3", "-I", "-", s.WorkspaceDir)
	if err != nil {
		return err
	}
	const probe = `import os, sys
from pathlib import Path
root = Path(sys.argv[1])
if root == Path("/") or root.name == "source":
    raise SystemExit("invalid workspace root")
for p in (root, root.with_name("source")):
    if p.resolve() != p or not p.is_dir() or not os.access(p, os.W_OK | os.X_OK) or os.statvfs(p).f_flag & os.ST_RDONLY:
        raise SystemExit("invalid workspace or source root")
`
	if _, err := s.creds().runInput(ctx, 20*time.Second, cmd, strings.NewReader(probe)); err != nil {
		return err
	}
	if err := check(ctx); err != nil {
		return err
	}
	req := map[string]string{"runtimeBinding": s.runtimeBinding, "workspaceDir": s.WorkspaceDir, "writer": s.restoreWriter.token}
	if err := s.mgr.gw.sandboxControl(ctx, http.MethodPost, s.ID, "/workspace", req, nil); err != nil {
		return err
	}
	s.restoreWriter.revoke()
	ready, err := s.mgr.Attach(ctx, s.ID)
	if err != nil {
		return err
	}
	if ready.runtimeBinding != s.runtimeBinding || ready.WorkspaceDir != s.WorkspaceDir {
		return errObservationChanged
	}
	if err := check(ctx); err != nil {
		return err
	}
	ready.ConfigRoot, ready.Password = s.ConfigRoot, s.Password
	*s = *ready
	return nil
}
