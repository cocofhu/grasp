package gateway

import (
	"context"
	_ "embed"
	"encoding/base64"
	"encoding/json"
	"errors"
	"strconv"
	"strings"
	"time"

	hostingapi "github.com/cocofhu/grasp/plugins/code-hosting/api"
	"github.com/cocofhu/grasp/plugins/projects/workspaces/api/worktree"
)

//go:embed worktree.py
var worktreeCoreScript string

//go:embed worktree_snapshot.py
var worktreeSnapshotScript string

var worktreeScript = worktreeSnapshotScript + "\n" + worktreeSetupScript + "\n" + worktreeRemovalScript + "\n" + worktreeCoreScript

type worktreeLease struct {
	lifetime context.Context
	check    func(context.Context) error
}

// WithWorktreeLease scopes a copy to the acquiring reader, leaving other
// clients of the same live sandbox independent.
func (s *Sandbox) WithWorktreeLease(lifetime context.Context, check func(context.Context) error) *Sandbox {
	client := *s
	client.worktreeLease = &worktreeLease{lifetime, check}
	return &client
}

func (s *Sandbox) worktreeCommand(ctx context.Context, op string, data, dest any) error {
	if lease := s.worktreeLease; lease != nil {
		if err := lease.lifetime.Err(); err != nil {
			return err
		}
		call, cancel := context.WithCancel(ctx)
		stop := context.AfterFunc(lease.lifetime, cancel)
		defer stop()
		defer cancel()
		if err := lease.check(call); err != nil {
			return err
		}
		if err := s.runWorktreeCommand(call, op, data, dest); err != nil {
			return err
		}
		return lease.check(call)
	}
	return s.runWorktreeCommand(ctx, op, data, dest)
}

func (s *Sandbox) runWorktreeCommand(ctx context.Context, op string, data, dest any) error {
	root := s.WorkspaceDir
	if !strings.HasPrefix(root, "/") || root == "/" {
		return errors.New("invalid Git workspace")
	}
	req, err := json.Marshal(struct {
		Root      string `json:"root"`
		Operation string `json:"operation"`
		Data      any    `json:"data"`
	}{root, op, data})
	if err != nil {
		return err
	}
	script := "import base64, json\nrequest = json.loads(base64.b64decode(" + strconv.Quote(base64.StdEncoding.EncodeToString(req)) + "))\n" + worktreeScript
	out, err := s.ExecScript(ctx, 5*time.Minute, "python3", script)
	if err != nil {
		return err
	}
	var response struct {
		Error  string          `json:"error"`
		Result json.RawMessage `json:"result"`
	}
	if err := json.Unmarshal([]byte(out), &response); err != nil {
		return errors.New("invalid Git operation response")
	}
	if response.Error != "" {
		return errors.New("Git operation rejected: " + response.Error)
	}
	const jsonNull = "null"
	if len(response.Result) == 0 || dest != nil && string(response.Result) == jsonNull {
		return errors.New("missing Git operation result")
	}
	if dest != nil {
		return json.Unmarshal(response.Result, dest)
	}
	return nil
}

func (s *Sandbox) PrepareWorktree(ctx context.Context, in worktree.CheckoutInput) (worktree.CheckoutResult, error) {
	var out worktree.CheckoutResult
	err := s.worktreeCommand(ctx, "prepare", in, &out)
	if err != nil && in.RepoDir != "" && ctx.Err() == nil {
		if recovered, checkErr := s.CheckoutReceipt(ctx, in); checkErr == nil && recovered.Confirmed(in.Tree) {
			return recovered, nil
		}
	}
	return out, err
}

// CheckoutReceipt returns an empty result only for a missing directory. An
// existing checkout must prove its recorded identity even after a lost reply.
func (s *Sandbox) CheckoutReceipt(ctx context.Context, in worktree.CheckoutInput) (worktree.CheckoutResult, error) {
	var out worktree.CheckoutResult
	err := s.worktreeCommand(ctx, "checkoutReceipt", in, &out)
	return out, err
}

// WorktreePreflight only inspects the live checkout. Link repairs and Git
// catalog installation belong to the restored copy.
func (s *Sandbox) WorktreePreflight() worktree.Validator { return worktreePreflight{s} }

type worktreePreflight struct{ sandbox *Sandbox }

func (p worktreePreflight) ValidateWorktrees(ctx context.Context, trees []worktree.Tree) error {
	if len(trees) == 0 {
		return nil
	}
	var result struct{ Checked *int }
	if err := p.sandbox.worktreeCommand(ctx, "preflight", trees, &result); err != nil {
		return err
	}
	if result.Checked == nil || *result.Checked < 0 || *result.Checked > len(trees) {
		return errors.New("invalid worktree preflight result")
	}
	if *result.Checked < len(trees) {
		return &worktree.InvalidCheckout{Index: *result.Checked}
	}
	return nil
}

func (s *Sandbox) ValidateWorktrees(ctx context.Context, trees []worktree.Tree) error {
	if len(trees) == 0 {
		return nil
	}
	return s.worktreeCommand(ctx, "validate", trees, nil)
}

func (s *Sandbox) ReviewWorktree(ctx context.Context, pair worktree.Pair) (worktree.Review, error) {
	var out worktree.Review
	err := s.worktreeCommand(ctx, "review", pair, &out)
	if err == nil && (out.HeadSHA == "" || out.TargetSHA == "" || out.Branch == "" || out.TargetBranch == "") {
		return out, errors.New("invalid Git review result")
	}
	return out, err
}

func (s *Sandbox) MergeWorktree(ctx context.Context, pair worktree.Pair, review worktree.Review) (worktree.MergeResult, error) {
	var out worktree.MergeResult
	err := s.worktreeCommand(ctx, "merge", struct {
		worktree.Pair
		Review worktree.Review `json:"review"`
	}{pair, review}, &out)
	if err == nil && out.SHA == "" {
		return out, errors.New("invalid Git merge result")
	}
	return out, err
}

// RefreshProjectGit installs only the per-repository Git catalog. It does not
// restart the guest, change chat configuration, or place credentials in a tree.
func (s *Sandbox) RefreshProjectGit(ctx context.Context, credentials []hostingapi.GitCredential) error {
	// Installing a catalog replaces account-wide Git settings. A
	// directory alone (for example, a local worktree) is not a guest.
	if strings.TrimSpace(s.ID) == "" {
		return errors.New("installing a Git catalog requires an identified sandbox")
	}
	files, err := gitCatalogFiles(credentials)
	if err != nil {
		return err
	}
	catalog := make(map[string]string, len(files))
	for _, file := range files {
		catalog[file.name] = file.body
	}
	return s.worktreeCommand(ctx, "catalog", catalog, nil)
}
