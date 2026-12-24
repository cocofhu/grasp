package gateway

import (
	"context"
	"crypto/sha256"
	_ "embed"
	"errors"
	"fmt"
	"net/http"
	"path"
	"strings"
	"time"
)

// ErrFileStopUnsupported means the bound Runner has not advertised the
// prepare/confirm protocol. No stop request was sent.
var ErrFileStopUnsupported = errors.New("runner does not support guarded file stops")

// FileStop binds a confirmation to the retained workload. Only a provider
// already finishing or done with a previous Stop may skip the guest check.
type FileStop struct {
	Ticket string `json:"ticket"`
	Seal   bool   `json:"seal"`
}

func (m *Manager) PrepareFileStop(ctx context.Context, id string) (FileStop, error) {
	var response struct {
		Ticket string `json:"ticket"`
		Seal   *bool  `json:"seal"`
	}
	if m.gw == nil {
		return FileStop{}, errors.New("no gateway client")
	}
	// Check the bound Runner at release time. The default Runner or its
	// capabilities may have changed while the workspace was being archived.
	client, route, err := m.gw.routePath("/api/v1/sandboxes/" + id + "/prepare-stop")
	if err != nil {
		return FileStop{}, err
	}
	info, err := client.capabilities(ctx)
	if err != nil {
		return FileStop{}, err
	}
	if !info.Capabilities.GuardedFileStop {
		return FileStop{}, ErrFileStopUnsupported
	}
	if err := client.requestControl(ctx, http.MethodPost, route, nil, &response); err != nil {
		return FileStop{}, err
	}
	if response.Ticket == "" || response.Seal == nil {
		return FileStop{}, errors.New("incomplete file stop confirmation")
	}
	return FileStop{Ticket: response.Ticket, Seal: *response.Seal}, nil
}

func (m *Manager) ConfirmFileStop(ctx context.Context, id string, keep int, plan FileStop) error {
	g := m.gw
	if g == nil || plan.Ticket == "" {
		return errors.New("missing file stop confirmation")
	}
	if err := g.do(ctx, http.MethodPost, "/api/v1/sandboxes/"+id+"/confirm-stop", map[string]any{"backupKeep": keep, "ticket": plan.Ticket}, nil); err != nil {
		return err
	}
	if client, native, err := g.resolveID(id); err == nil && client.bridge != nil {
		client.bridge.remove(native)
	}
	return nil
}

//go:embed workspace_mount.py
var workspaceMountScript string

// SetWorkspaceReadOnly changes only the dedicated guest workspace mount.
// Release and retries use the same recovery key across server restarts.
func (s *Sandbox) SetWorkspaceReadOnly(ctx context.Context, point string, readOnly bool) error {
	root := path.Clean(s.WorkspaceDir)
	if point == "" || !path.IsAbs(root) || root == "/" {
		return errors.New("unsafe workspace mount")
	}
	action := "thaw"
	if readOnly {
		action = "seal"
	}
	key := fmt.Sprintf("%x", sha256.Sum256([]byte(point)))
	cmd, err := newSafeCmd("python3", "-I", "-", action, root, key)
	if err != nil {
		return err
	}
	_, err = s.creds().runInput(ctx, time.Minute, cmd, strings.NewReader(workspaceMountScript))
	return err
}
