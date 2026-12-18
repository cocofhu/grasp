package sandboxgw

import (
	"archive/tar"
	"bytes"
	"context"
	_ "embed"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/rs/zerolog/log"

	"github.com/cocofhu/grasp/internal/sandboxgw/confighome"
)

//go:embed withdraw_agents_import.py
var withdrawAgentsImport string

// Probe during mkdir so homes without a previous managed import need no
// additional SSH session or Python process.
const prepareConfigHome = `set -e
mkdir -p -- "$1"
if [ -f "$1/$2" ] && [ ! -L "$1/$2" ]; then printf '%s' "$2"; fi
`

// EnsureConfigHome copies a host-side ConfigHome tree (mcp.json, rules/, …) into
// the sandbox at configRoot over SSH. Remote K8s gateways ignore config.hostPath
// (docker same-host bind-mount only), so SSH sync is what actually lands
// mcp.json on the pod. Safe on Attach/reconnect; no-op when InstallHelpers is
// off or hostDir is empty. Best-effort; never fatal.
func (m *Manager) EnsureConfigHome(ctx context.Context, sb *Sandbox, hostDir, configRoot string) {
	if m == nil || !m.installHelpers || sb == nil {
		return
	}
	hostDir = strings.TrimSpace(hostDir)
	if hostDir == "" {
		return
	}
	if configRoot == "" {
		configRoot = sb.ConfigRoot
	}
	if configRoot == "" {
		configRoot = "/root/.cursor"
	}
	m.seedConfigHome(ctx, sb, hostDir, configRoot)
}

func (m *Manager) seedConfigHome(ctx context.Context, sb *Sandbox, hostDir, configRoot string) {
	creds := sb.creds()
	// Gateway marks running before sshd is up; 25s was losing the boot race
	// on cold images and left agent MCP mcp.json missing.
	rctx, cancel := context.WithTimeout(ctx, 90*time.Second)
	defer cancel()
	cli, err := creds.dialReady(rctx, 90*time.Second)
	if err != nil {
		log.Warn().Str("id", sb.ID).Err(err).Msg("seed config home: ssh not ready; mcp.json unavailable")
		return
	}
	if cli != nil {
		defer func() { _ = cli.Close() }()
	}
	payload, err := packConfigHomeTar(hostDir)
	if err != nil {
		log.Warn().Str("id", sb.ID).Err(err).Str("dir", hostDir).
			Msg("seed config home: pack tar failed")
		return
	}
	mkdirCmd, err := newSafeCmd("sh", "-s", "--", configRoot, confighome.AgentsImportState)
	if err != nil {
		log.Warn().Str("id", sb.ID).Err(err).Str("root", configRoot).
			Msg("seed config home: invalid config root")
		return
	}
	previous, err := creds.runInputOnClient(ctx, 30*time.Second, cli, mkdirCmd, strings.NewReader(prepareConfigHome))
	if err != nil {
		log.Warn().Str("id", sb.ID).Err(err).Str("out", strings.TrimSpace(string(previous))).
			Str("root", configRoot).Msg("seed config home: mkdir failed")
		return
	}
	tarCmd, err := newSafeCmd("tar", "-C", configRoot, "-xf", "-")
	if err != nil {
		log.Warn().Str("id", sb.ID).Err(err).Str("root", configRoot).
			Msg("seed config home: invalid config root")
		return
	}
	if out, err := creds.runInputOnClient(ctx, 60*time.Second, cli, tarCmd, bytes.NewReader(payload)); err != nil {
		log.Warn().Str("id", sb.ID).Err(err).Str("out", strings.TrimSpace(string(out))).
			Str("root", configRoot).Msg("seed config home: extract failed")
		return
	}
	// Tar overlays never remove omitted files. Only retire a previous import
	// after successful extraction, and never undo a newly supplied memory file.
	if _, err := os.Lstat(filepath.Join(hostDir, "AGENTS.md")); os.IsNotExist(err) && string(previous) == confighome.AgentsImportState {
		cmd, err := withdrawImportCmd(hostDir, configRoot)
		if err == nil {
			_, err = creds.runInputOnClient(ctx, 15*time.Second, cli, cmd, strings.NewReader(withdrawAgentsImport))
		}
		if err != nil {
			log.Warn().Str("id", sb.ID).Err(err).Msg("seed config home: withdraw AGENTS.md import failed")
		}
	}
	log.Info().Str("id", sb.ID).Str("root", configRoot).Int("bytes", len(payload)).
		Msg("seeded config home over SSH (mcp.json/rules)")
}

func withdrawImportCmd(hostDir, configRoot string) (safeCmd, error) {
	args := []string{"python3", "-I", "-", configRoot, confighome.AgentsImportState}
	for _, name := range []string{"CLAUDE.md", "CODEBUDDY.md"} {
		if _, err := os.Lstat(filepath.Join(hostDir, name)); os.IsNotExist(err) {
			args = append(args, name)
		}
	}
	return newSafeCmd(args...)
}

// packConfigHomeTar builds a ustar archive of hostDir (relative paths).
func packConfigHomeTar(hostDir string) ([]byte, error) {
	var buf bytes.Buffer
	if err := writeConfigHomeTar(&buf, hostDir); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// writeConfigHomeTar writes a ustar archive of hostDir (relative paths) to w
// and closes the archive; w itself stays open.
func writeConfigHomeTar(w io.Writer, hostDir string) error {
	info, err := os.Stat(hostDir)
	if err != nil {
		return err
	}
	if !info.IsDir() {
		return fmt.Errorf("config home %q is not a directory", hostDir)
	}
	tw := tar.NewWriter(w)
	err = filepath.WalkDir(hostDir, func(p string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		rel, err := filepath.Rel(hostDir, p)
		if err != nil {
			return err
		}
		if rel == "." {
			return nil
		}
		fi, err := d.Info()
		if err != nil {
			return err
		}
		// Skip symlinks — config homes are plain files/dirs only.
		if fi.Mode()&os.ModeSymlink != 0 {
			return nil
		}
		hdr, err := tar.FileInfoHeader(fi, "")
		if err != nil {
			return err
		}
		hdr.Name = filepath.ToSlash(rel)
		if d.IsDir() {
			if !strings.HasSuffix(hdr.Name, "/") {
				hdr.Name += "/"
			}
			return tw.WriteHeader(hdr)
		}
		if err := tw.WriteHeader(hdr); err != nil {
			return err
		}
		f, err := os.Open(p)
		if err != nil {
			return err
		}
		_, copyErr := io.Copy(tw, f)
		_ = f.Close()
		return copyErr
	})
	if err != nil {
		_ = tw.Close()
		return err
	}
	return tw.Close()
}
