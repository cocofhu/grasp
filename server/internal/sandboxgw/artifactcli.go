package sandboxgw

import (
	"archive/tar"
	"bytes"
	"context"
	_ "embed"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/rs/zerolog/log"
)

// artifactUploadPath is where the helper CLI is seeded inside each sandbox.
const artifactUploadPath = "/usr/local/bin/artifact-upload"

// mcpSpaProxyPath is an optional local reverse-proxy helper retained for
// deployments that map a front-door host to the API ingress. The public map is
// empty (no-op).
const mcpSpaProxyPath = "/usr/local/bin/grasp-mcp-spa-proxy"

const uploadGrant = ".grasp-upload.json"

// ConfigureImageUpload stores a helper credential only in a granted chat's
// temporary config overlay. The project environment and shell never receive it.
func ConfigureImageUpload(home string, platform []MCPServerSpec, tools []string) error {
	if home == "" {
		return nil
	}
	name := filepath.Join(home, uploadGrant)
	if err := os.Remove(name); err != nil && !os.IsNotExist(err) {
		return err
	}
	if !slices.Contains(tools, "upload_image_artifact") {
		return nil
	}
	for _, server := range platform {
		auth := server.Headers["Authorization"]
		if server.Name != GraspToolMCP || server.URL == "" || auth == "" {
			continue
		}
		out, err := os.OpenFile(name, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
		if err != nil {
			return err
		}
		if err = json.NewEncoder(out).Encode(map[string]string{"url": server.URL, "authorization": auth}); err != nil {
			_ = out.Close()
			return err
		}
		return out.Close()
	}
	return nil
}

//go:embed seedhelpers/artifact-upload
var artifactUploadScript string

//go:embed seedhelpers/grasp-mcp-spa-proxy.py
var mcpSpaProxyScript string

// EnsureHelpers installs the upload CLI and optional MCP host proxy.
// It is safe to call when reattaching to a sandbox so
// sandboxes created by an older control plane (or whose seed failed) heal after
// upgrade without requiring container recreate. No-op when InstallHelpers is off
// (unit tests). Best-effort; never fatal.
func (m *Manager) EnsureHelpers(ctx context.Context, sb *Sandbox) {
	if m == nil || !m.installHelpers {
		return
	}
	m.seedHelpers(ctx, sb)
}

// The binaries are shared, but credentials belong to an authorized chat.
// An unavailable helper must not block the rest of the workspace.
func (m *Manager) seedHelpers(ctx context.Context, sb *Sandbox) {
	if sb == nil {
		return
	}
	creds := sb.creds()
	// Bound the wait: sshd usually accepts shortly after the gateway reports
	// running. If it is not ready in time we skip (degraded, not fatal).
	rctx, cancel := context.WithTimeout(ctx, 25*time.Second)
	defer cancel()
	cli, err := creds.dialReady(rctx, 25*time.Second)
	if err != nil {
		log.Warn().Str("id", sb.ID).Err(err).Msg("seed helpers: ssh not ready; artifact-upload unavailable")
		return
	}
	if cli != nil {
		defer func() { _ = cli.Close() }()
	}
	// File data and permissions travel together. Reuse the authenticated
	// readiness connection for extraction and the optional proxy, rather than
	// authenticating again for every write and chmod.
	payload, err := packSeedHelpers()
	if err != nil {
		log.Warn().Str("id", sb.ID).Err(err).Msg("seed helpers: pack failed")
		return
	}
	tarCmd, err := newSafeCmd("tar", "-C", "/", "-xf", "-")
	if err != nil {
		log.Warn().Str("id", sb.ID).Err(err).Msg("seed helpers: invalid extract command")
		return
	}
	if out, err := creds.runInputOnClient(ctx, 20*time.Second, cli, tarCmd, bytes.NewReader(payload)); err != nil {
		log.Warn().Str("id", sb.ID).Err(err).Str("out", strings.TrimSpace(string(out))).
			Msg("seed helpers: install failed; will retry on reconnect")
		return
	}
	ensureCmd, err := newSafeCmd(mcpSpaProxyPath, "--ensure")
	if err != nil {
		log.Warn().Str("id", sb.ID).Err(err).Msg("seed helpers: invalid mcp host proxy path")
		return
	}
	if out, err := creds.runInputOnClient(ctx, 15*time.Second, cli, ensureCmd, nil); err != nil {
		log.Warn().Str("id", sb.ID).Err(err).Str("out", strings.TrimSpace(string(out))).
			Msg("seed helpers: start mcp host proxy failed")
	}
	log.Debug().Str("id", sb.ID).Msg("seeded artifact-upload CLI")
}

func packSeedHelpers() ([]byte, error) {
	var buf bytes.Buffer
	tw := tar.NewWriter(&buf)
	for _, file := range []struct {
		path, content string
		mode          int64
	}{
		{artifactUploadPath, artifactUploadScript, 0o755},
		{mcpSpaProxyPath, mcpSpaProxyScript, 0o755},
	} {
		if err := tw.WriteHeader(&tar.Header{
			Name: strings.TrimPrefix(file.path, "/"), Mode: file.mode,
			Size: int64(len(file.content)), Typeflag: tar.TypeReg,
		}); err != nil {
			return nil, fmt.Errorf("helper header %s: %w", file.path, err)
		}
		if _, err := tw.Write([]byte(file.content)); err != nil {
			return nil, fmt.Errorf("helper content %s: %w", file.path, err)
		}
	}
	if err := tw.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}
