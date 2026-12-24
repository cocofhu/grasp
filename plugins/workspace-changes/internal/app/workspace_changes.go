package app

import (
	"context"
	_ "embed"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"strconv"
	"time"

	captureapi "github.com/cocofhu/grasp/plugins/projects/workspaces/api/changes/capture"
	"github.com/cocofhu/grasp/plugins/projects/workspaces/api/worktree"
)

// WorkspaceGit runs this plugin's scripts on a bound sandbox.
type WorkspaceGit struct{ captureapi.Guest }

//go:embed workspace_changes.py
var workspaceChangesScript string

func (s *WorkspaceGit) CaptureWorkspaceTrees(ctx context.Context, queries []worktree.Query) ([]worktree.Snapshot, error) {
	return runWorkspaceGit[worktree.Snapshot](ctx, s, "capture", queries)
}

func (s *WorkspaceGit) CompareWorkspaceTrees(ctx context.Context, queries []worktree.Query) ([]worktree.Diff, error) {
	return runWorkspaceGit[worktree.Diff](ctx, s, "compare", queries)
}

// ExportWorkspaceTree streams a standalone pack of the tree and its file
// objects. A new clone can load it without contacting the remote.
func (s *WorkspaceGit) ExportWorkspaceTree(ctx context.Context, query worktree.Query) (io.ReadCloser, error) {
	script, err := s.workspaceGitScript("export-tree", []worktree.Query{query})
	if err != nil {
		return nil, err
	}
	return s.StreamScript(ctx, "python3", script)
}

// RestoreWorkspaceTree streams the pack to Git's object database. It does not
// check out files or update the real index.
func (s *WorkspaceGit) RestoreWorkspaceTree(ctx context.Context, query worktree.Query, pack io.Reader) error {
	script, err := s.workspaceGitScript("restore-tree", []worktree.Query{query})
	if err != nil {
		return err
	}
	return s.ExecScriptInput(ctx, 25*time.Second, "python3", script, pack)
}

func (s *WorkspaceGit) workspaceGitScript(operation string, queries []worktree.Query) (string, error) {
	req, err := json.Marshal(struct {
		Workspace    string           `json:"workspace"`
		Operation    string           `json:"operation"`
		Repositories []worktree.Query `json:"repositories"`
	}{s.WorkspacePath(), operation, queries})
	if err != nil {
		return "", err
	}
	return "import base64, json\nrequest = json.loads(base64.b64decode(" +
		strconv.Quote(base64.StdEncoding.EncodeToString(req)) + "))\n" + workspaceChangesScript, nil
}

func runWorkspaceGit[T any](ctx context.Context, s *WorkspaceGit, operation string, queries []worktree.Query) ([]T, error) {
	script, err := s.workspaceGitScript(operation, queries)
	if err != nil {
		return nil, err
	}
	result, err := s.ExecScript(ctx, 25*time.Second, "python3", script)
	if err != nil {
		return nil, fmt.Errorf("read workspace changes: %w", err)
	}
	var values []T
	if err := json.Unmarshal([]byte(result), &values); err != nil || len(values) != len(queries) {
		return nil, fmt.Errorf("invalid workspace changes response")
	}
	return values, nil
}
