package sandboxgw

import (
	"archive/tar"
	"bytes"
	"context"
	"crypto/sha256"
	_ "embed"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/rs/zerolog/log"

	"github.com/cocofhu/grasp/internal/sandboxgw/confighome"
)

//go:embed sync_agents_import.py
var syncAgentsImport string

// Match the per-file workspace budget. Fetch one extra byte to distinguish
// an exact fit from a truncated Markdown document.
const memoryProbeLimit = 1 << 20

// Only read guest memory for an import-only overlay. The updater checks
// its digest again before writing. Never log the contents of this probe.
const prepareConfigHome = `set -e
mkdir -p -- "$1"
if [ -n "${3:-}" ]; then
    if [ ! -L "$1/$3" ] && [ -f "$1/$3" ]; then head -c "$4" -- "$1/$3"; fi
elif [ -f "$1/$2" ] && [ ! -L "$1/$2" ]; then
    printf '%s' "$2"
fi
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
	// Never let tar overwrite sandbox notes with a generated import or
	// claim ownership by overwriting the previous marker before the merge.
	memory, agents, err := confighome.GeneratedMemoryFile(hostDir)
	if err != nil {
		log.Warn().Str("id", sb.ID).Err(err).Msg("seed config home: read import state failed")
		return
	}
	args := []string{"sh", "-s", "--", configRoot, confighome.AgentsImportState}
	var omit []string
	if memory != "" {
		args = append(args, memory, strconv.Itoa(memoryProbeLimit+1))
		omit = []string{memory, confighome.AgentsImportState}
	}
	payload, err := packConfigHomeTar(hostDir, omit...)
	if err != nil {
		log.Warn().Str("id", sb.ID).Err(err).Str("dir", hostDir).
			Msg("seed config home: pack tar failed")
		return
	}
	mkdirCmd, err := newSafeCmd(args...)
	if err != nil {
		log.Warn().Str("id", sb.ID).Err(err).Str("root", configRoot).
			Msg("seed config home: invalid config root")
		return
	}
	previous, err := creds.runInputOnClient(ctx, 30*time.Second, cli, mkdirCmd, strings.NewReader(prepareConfigHome))
	if err != nil {
		log.Warn().Str("id", sb.ID).Err(err).Str("root", configRoot).Msg("seed config home: prepare failed")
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
	cmd, err := syncImportCmd(hostDir, configRoot, memory, agents, previous)
	if err == nil && cmd != nil {
		_, err = creds.runInputOnClient(ctx, 15*time.Second, cli, *cmd, strings.NewReader(syncAgentsImport))
	}
	if err != nil {
		log.Warn().Str("id", sb.ID).Err(err).Msg("seed config home: sync AGENTS.md import failed")
	}
	log.Info().Str("id", sb.ID).Str("root", configRoot).Int("bytes", len(payload)).
		Msg("seeded config home over SSH (mcp.json/rules)")
}

func syncImportCmd(hostDir, configRoot, memory, agents string, previous []byte) (*safeCmd, error) {
	args := []string{"python3", "-I", "-", configRoot, confighome.AgentsImportState}
	if memory != "" {
		if len(previous) > memoryProbeLimit {
			return nil, fmt.Errorf("sandbox memory file exceeds import probe limit")
		}
		action := "append"
		if generated, prepend := confighome.MergeAgentsImport(previous); generated == nil {
			action = "keep"
		} else if prepend {
			action = "prepend"
		}
		args = append(args, action, memory, agents, fmt.Sprintf("%x", sha256.Sum256(previous)))
	} else {
		// Tar overlays never remove omitted files. Only retire a previous
		// import if no new AGENTS.md or replacement memory was supplied.
		if _, err := os.Lstat(filepath.Join(hostDir, "AGENTS.md")); !os.IsNotExist(err) || string(previous) != confighome.AgentsImportState {
			return nil, nil
		}
		args = append(args, "withdraw")
		for _, name := range []string{"CLAUDE.md", "CODEBUDDY.md"} {
			if _, err := os.Lstat(filepath.Join(hostDir, name)); os.IsNotExist(err) {
				args = append(args, name)
			}
		}
	}
	cmd, err := newSafeCmd(args...)
	return &cmd, err
}

// packConfigHomeTar builds a ustar archive of hostDir (relative paths).
func packConfigHomeTar(hostDir string, omit ...string) ([]byte, error) {
	var buf bytes.Buffer
	if err := writeConfigHomeTar(&buf, hostDir, omit...); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// writeConfigHomeTar writes a ustar archive of hostDir (relative paths) to w
// and closes the archive; w itself stays open.
func writeConfigHomeTar(w io.Writer, hostDir string, omit ...string) error {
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
		if rel == "." || slices.Contains(omit, rel) {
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
