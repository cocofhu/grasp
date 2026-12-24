package gateway

import (
	"archive/tar"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/rs/zerolog/log"

	"github.com/cocofhu/grasp/plugins/agent/api/grants"
)

// artifactUploadPath is where the helper CLI is seeded inside each sandbox.
const artifactUploadPath = "/usr/local/bin/artifact-upload"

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
		if server.Name != grants.GraspToolMCP || server.URL == "" || auth == "" {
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

// SetArtifactUpload binds the selected artifact plugin before reconciliation.
func (m *Manager) SetArtifactUpload(script string) { m.uploadScript = script }

// EnsureHelpers skips SSH when the artifact plugin has no upload helper.
func (m *Manager) EnsureHelpers(ctx context.Context, sb *Sandbox) {
	if m == nil || sb == nil || m.uploadScript == "" {
		return
	}
	payload, err := packArtifactUpload(m.uploadScript)
	if err != nil {
		log.Warn().Str("id", sb.ID).Err(err).Msg("seed helpers: pack failed")
		return
	}
	creds := sb.creds()
	// Bound the wait: sshd usually accepts shortly after the gateway reports
	// running. If it is not ready in time we skip (degraded, not fatal).
	rctx, cancel := context.WithTimeout(ctx, 25*time.Second)
	defer cancel()
	cli, err := creds.dialReady(rctx, 25*time.Second)
	if err != nil {
		log.Warn().Str("id", sb.ID).Err(err).Msg("seed helpers: ssh not ready")
		return
	}
	if cli != nil {
		defer func() { _ = cli.Close() }()
	}
	// Reuse the authenticated connection to install the file and its permissions together.
	tarCmd, err := newSafeCmd("tar", "-C", "/", "-xf", "-")
	if err != nil {
		log.Warn().Str("id", sb.ID).Err(err).Msg("seed helpers: invalid extract command")
		return
	}
	if out, err := creds.runInputOnClient(ctx, 20*time.Second, cli, tarCmd, bytes.NewReader(payload)); err != nil {
		log.Warn().Str("id", sb.ID).Err(err).Str("out", strings.TrimSpace(string(out))).
			Msg("seed helpers: install failed; will retry on reconnect")
	}
}

func packArtifactUpload(script string) ([]byte, error) {
	var buf bytes.Buffer
	tw := tar.NewWriter(&buf)
	if err := tw.WriteHeader(&tar.Header{
		Name: strings.TrimPrefix(artifactUploadPath, "/"), Mode: 0o755,
		Size: int64(len(script)), Typeflag: tar.TypeReg,
	}); err != nil {
		return nil, fmt.Errorf("helper header: %w", err)
	}
	if _, err := tw.Write([]byte(script)); err != nil {
		return nil, fmt.Errorf("helper content: %w", err)
	}
	if err := tw.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}
