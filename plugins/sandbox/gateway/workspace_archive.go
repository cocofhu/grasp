package gateway

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	_ "embed"
	"encoding/hex"
	"errors"
	"io"
	"path"
	"strings"
	"time"
)

// WorkspaceArchiveExcludes are regenerable dependency and cache directories
// left out of a workspace recovery archive.
var WorkspaceArchiveExcludes = []string{"node_modules", ".venv", "__pycache__", ".cache", ".pnpm-store"}

const workspaceRestoreTimeout = 30 * time.Minute

//go:embed archive_workspace.sh
var archiveWorkspaceScript string

// ArchiveWorkspace streams the guest workspace as a gzip tar. The reader
// returns the command's error at the end of a failed stream, so a store only
// commits a complete archive.
func (s *Sandbox) ArchiveWorkspace(ctx context.Context) (io.ReadCloser, error) {
	workspace := s.WorkspaceDir
	if strings.TrimSpace(workspace) == "" {
		return nil, errors.New("sandbox workspace is unavailable")
	}
	args := append([]string{"bash", "-s", "--", workspace}, WorkspaceArchiveExcludes...)
	cmd, err := newSafeCmd(args...)
	if err != nil {
		return nil, err
	}
	return s.creds().streamOutput(ctx, cmd, strings.NewReader(archiveWorkspaceScript))
}

// WorkspaceStamp fingerprints the archived paths and their file metadata in
// the guest. It uses the archive's exact dependency and Git inclusion rules.
func (s *Sandbox) WorkspaceStamp(ctx context.Context) (string, error) {
	if strings.TrimSpace(s.WorkspaceDir) == "" {
		return "", errors.New("sandbox workspace is unavailable")
	}
	args := append([]string{"bash", "-s", "--", s.WorkspaceDir, "--stamp"}, WorkspaceArchiveExcludes...)
	cmd, err := newSafeCmd(args...)
	if err != nil {
		return "", err
	}
	out, err := s.creds().runInput(ctx, workspaceRestoreTimeout, cmd, strings.NewReader(archiveWorkspaceScript))
	if err != nil {
		return "", err
	}
	stamp := strings.TrimSpace(string(out))
	if digest, err := hex.DecodeString(stamp); err != nil || len(digest) != sha256.Size {
		return "", errors.New("invalid workspace stamp")
	}
	return stamp, nil
}

func (c sshCreds) streamOutput(ctx context.Context, cmd safeCmd, input io.Reader) (io.ReadCloser, error) {
	command, err := cmd.render()
	if err != nil {
		return nil, err
	}
	if c.executor != nil {
		out, err := c.executor(ctx, command, input)
		if err != nil {
			return nil, err
		}
		return io.NopCloser(bytes.NewReader(out)), nil
	}
	client, err := c.dial(ctx)
	if err != nil {
		return nil, err
	}
	session, err := client.NewSession()
	if err != nil {
		_ = client.Close()
		return nil, err
	}
	reader, writer := io.Pipe()
	session.Stdout = writer
	session.Stderr = io.Discard
	session.Stdin = input
	stop := context.AfterFunc(ctx, func() { _ = session.Close(); _ = client.Close() })
	go func() {
		err := session.Run(command)
		_ = writer.CloseWithError(c.redactErr(err))
		stop()
		_ = session.Close()
		_ = client.Close()
	}()
	return &exportReader{PipeReader: reader, closeSource: func() { stop(); _ = session.Close(); _ = client.Close() }}, nil
}

//go:embed restore_workspace.py
var restoreWorkspaceScript string

// RestoreWorkspace stages an archive and publishes it only after extraction
// succeeds. A repeated recovery after an uncertain commit preserves new edits.
func (s *Sandbox) RestoreWorkspace(ctx context.Context, pointID string, archive io.Reader) error {
	return s.RestoreWorkspaceChecked(ctx, pointID, archive, context.Context.Err)
}

// RestoreWorkspaceChecked checks ownership again after each blocking step.
// In particular, unpacking a large archive cannot authorize a late publish.
func (s *Sandbox) RestoreWorkspaceChecked(ctx context.Context, pointID string, archive io.Reader, check func(context.Context) error) (err error) {
	workspace := s.WorkspaceDir
	if strings.TrimSpace(workspace) == "" {
		return errors.New("sandbox workspace is unavailable")
	}
	if !path.IsAbs(workspace) || path.Clean(workspace) == "/" {
		return errors.New("refusing to replace an unsafe workspace root")
	}
	if err := validateShellArg(workspace); err != nil {
		return err
	}
	if pointID == "" {
		return errors.New("missing recovery point identity")
	}
	c := s.creds()
	// A Runner may register before sshd has loaded the injected key.
	// Never retry a partially consumed archive.
	if err := c.waitReady(ctx, 90*time.Second); err != nil {
		return err
	}
	digest := sha256.Sum256([]byte(pointID))
	key := hex.EncodeToString(digest[:])
	// An attempt names one extraction, even across retries by the same
	// writer. It carries no SSH credentials.
	attempt := rand.Text()
	previous := "empty"
	step := func(ctx context.Context, phase string) (string, error) {
		cmd, err := newSafeCmd("python3", "-I", "-", phase, workspace, key, attempt, previous)
		if err != nil {
			return "", err
		}
		out, err := c.runInput(ctx, workspaceRestoreTimeout, cmd, strings.NewReader(restoreWorkspaceScript))
		if err != nil {
			if cause := lastLine(string(out)); cause != "" {
				return "", errors.New("restore workspace: " + cause)
			}
			return "", err
		}
		return strings.TrimSpace(string(out)), nil
	}
	if err := check(ctx); err != nil {
		return err
	}
	observed, err := step(ctx, "mkdir")
	if err != nil {
		return err
	}
	if observed != "" {
		previous = observed
	}
	if err := check(ctx); err != nil {
		return err
	}
	defer func() {
		if err != nil {
			// A lost reply may mean publication already started. The guest
			// can discard only our own, still uncommitted extraction.
			cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
			defer cancel()
			_, _ = step(cleanup, "discard")
		}
	}()
	state, err := step(ctx, "prepare")
	const installed = "installed"
	if err != nil || state == installed {
		return err
	}
	stage := path.Join(workspace, ".grasp-restore-"+key+"-"+attempt)
	cmd, err := newSafeCmd("python3", "-I", path.Join(stage, "unpack.py"), "-xzf", "-")
	if err != nil {
		return err
	}
	if err := check(ctx); err != nil {
		return err
	}
	out, err := c.runInput(ctx, workspaceRestoreTimeout, cmd, archive)
	if err != nil {
		if tail := lastLine(string(out)); tail != "" {
			return errors.New("restore workspace: " + tail)
		}
		return err
	}
	if err := check(ctx); err != nil {
		return err
	}
	_, err = step(ctx, "publish")
	return err
}

func lastLine(s string) string {
	s = strings.TrimSpace(s)
	if i := strings.LastIndexByte(s, '\n'); i >= 0 {
		return s[i+1:]
	}
	return s
}

type exportReader struct {
	*io.PipeReader
	closeSource func()
}

func (r *exportReader) Close() error { r.closeSource(); return r.PipeReader.Close() }
