package sandboxgw

import (
	"context"
	_ "embed"
	"encoding/base64"
	"encoding/json"
	"errors"
	"strconv"
	"strings"
	"time"
)

//go:embed worktree.py
var worktreeCoreScript string

var worktreeScript = worktreeSetupScript + "\n" + worktreeRemovalScript + "\n" + worktreeCoreScript

// Worktree identifies a trusted checkout under the sandbox workspace. The
// empty space ID designates the base clone, never a synthetic worktree.
type Worktree struct {
	SpaceID string `json:"space"`
	RepoDir string `json:"repo"`
	URL     string `json:"url"`
	Branch  string `json:"branch"`
	BaseSHA string `json:"base"`
}

type CheckoutInput struct {
	Worktree
	From          *Worktree `json:"from"`
	AllowClone    bool      `json:"allowClone"`
	BaseRef       string    `json:"ref"`
	AutoBranch    bool      `json:"autoBranch"`
	NewRepo       bool      `json:"newRepo"`
	DefaultBranch string    `json:"defaultBranch"`
	CommitName    string    `json:"commitName"`
	CommitEmail   string    `json:"commitEmail"`
}

type CheckoutResult struct {
	BaseSHA   string   `json:"base"`
	Branch    string   `json:"branch"`
	Skipped   []string `json:"skipped"`
	Truncated bool     `json:"truncated"`
	Error     string   `json:"error"`
}

type WorktreePair struct {
	Source      Worktree `json:"source"`
	Target      Worktree `json:"target"`
	SummaryOnly bool     `json:"summaryOnly,omitempty"`
}

type WorktreeReview struct {
	HeadSHA      string `json:"headSha"`
	TargetSHA    string `json:"targetSha"`
	Branch       string `json:"branch"`
	TargetBranch string `json:"targetBranch"`
	Dirty        bool   `json:"dirty"`
	TargetDirty  bool   `json:"targetDirty"`
	Conflict     bool   `json:"conflict"`
	Mergeable    bool   `json:"mergeable"`
	Truncated    bool   `json:"truncated"`
	Diff         string `json:"diff"`
}

type WorktreeMerge struct {
	SHA      string `json:"sha"`
	Conflict bool   `json:"conflict"`
}

// worktreeCommand sends a data-only JSON payload on stdin. The executable,
// operation and script are fixed by the server, and Git runs without a shell.
func (s *Sandbox) worktreeCommand(ctx context.Context, op string, data, dest any) error {
	root := s.workspaceDir()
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

func (s *Sandbox) PrepareWorktree(ctx context.Context, in CheckoutInput) (CheckoutResult, error) {
	var out CheckoutResult
	err := s.worktreeCommand(ctx, "prepare", in, &out)
	if err != nil && in.RepoDir != "" && ctx.Err() == nil {
		if recovered, checkErr := s.CheckoutReceipt(ctx, in); checkErr == nil && recovered.BaseSHA != "" {
			return recovered, nil
		}
	}
	return out, err
}

// CheckoutReceipt returns an empty result only for a missing directory. An
// existing checkout must prove its recorded identity even after a lost reply.
func (s *Sandbox) CheckoutReceipt(ctx context.Context, in CheckoutInput) (CheckoutResult, error) {
	var out CheckoutResult
	err := s.worktreeCommand(ctx, "checkoutReceipt", in, &out)
	return out, err
}

func (s *Sandbox) ValidateWorktrees(ctx context.Context, trees []Worktree) error {
	if len(trees) == 0 {
		return nil
	}
	return s.worktreeCommand(ctx, "validate", trees, nil)
}

func (s *Sandbox) ReviewWorktree(ctx context.Context, pair WorktreePair) (WorktreeReview, error) {
	var out WorktreeReview
	err := s.worktreeCommand(ctx, "review", pair, &out)
	if err == nil && (out.HeadSHA == "" || out.TargetSHA == "" || out.Branch == "" || out.TargetBranch == "") {
		return out, errors.New("invalid Git review result")
	}
	return out, err
}

func (s *Sandbox) MergeWorktree(ctx context.Context, pair WorktreePair, review WorktreeReview) (WorktreeMerge, error) {
	var out WorktreeMerge
	err := s.worktreeCommand(ctx, "merge", struct {
		WorktreePair
		Review WorktreeReview `json:"review"`
	}{pair, review}, &out)
	if err == nil && out.SHA == "" {
		return out, errors.New("invalid Git merge result")
	}
	return out, err
}

// RefreshProjectGit installs only the per-repository Git catalog. It does not
// restart the guest, change chat configuration, or place credentials in a tree.
func (s *Sandbox) RefreshProjectGit(ctx context.Context, credentials []GitCredential) error {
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
