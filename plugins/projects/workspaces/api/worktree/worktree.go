// Package worktree defines the Git operations available on a leased project checkout.
package worktree

import (
	"context"

	hostingapi "github.com/cocofhu/grasp/plugins/code-hosting/api"
)

type Credentials interface {
	RefreshProjectGit(context.Context, []hostingapi.GitCredential) error
}

// Validator checks all managed checkouts. A live preflight only has read
// access. A restored sandbox also implements Credentials for new remotes.
type Validator interface {
	ValidateWorktrees(context.Context, []Tree) error
}

// InvalidCheckout identifies the first tree that failed a live preflight.
type InvalidCheckout struct{ Index int }

func (*InvalidCheckout) Error() string { return "workspace checkout failed validation" }

type Checkout interface {
	Credentials
	PrepareWorktree(context.Context, CheckoutInput) (CheckoutResult, error)
	CheckoutReceipt(context.Context, CheckoutInput) (CheckoutResult, error)
	PopulateWorktree(context.Context, Tree) (SetupResult, error)
	RunWorktreeSetup(context.Context, Tree, string) (SetupResult, error)
}

type Changes interface {
	ReviewWorktree(context.Context, Pair) (Review, error)
	MergeWorktree(context.Context, Pair, Review) (MergeResult, error)
	RemoveWorktrees(context.Context, []Removal, bool) error
}

// Client is valid only for the lifetime of the project lease.
type Client interface {
	Checkout
	Changes
}

// Tree identifies a trusted checkout under the sandbox workspace. The
// empty space ID designates the base clone, never a synthetic worktree.
type Tree struct {
	Isolated bool   `json:"isolated,omitempty"`
	Retained bool   `json:"retained,omitempty"`
	SpaceID  string `json:"space"`
	RepoDir  string `json:"repo"`
	URL      string `json:"url"`
	Branch   string `json:"branch"`
	BaseSHA  string `json:"base"`
}

// SnapshotInput groups every repository and ordinary file in a single publication.
type SnapshotInput struct {
	Source  string          `json:"source"`
	Members []CheckoutInput `json:"members"`
}

type CheckoutInput struct {
	// The project catalog can grow after publication. It only guides root
	// traversal and must not become part of a snapshot receipt.
	BaseURLs      map[string]string `json:"baseURLs,omitempty"`
	RetainedBases []Tree            `json:"retainedBases,omitempty"`
	VerifyOnly    bool              `json:"verifyOnly,omitempty"`
	Snapshot      *SnapshotInput    `json:"snapshot,omitempty"`
	Tree
	From          *Tree  `json:"from"`
	AllowClone    bool   `json:"allowClone"`
	BaseRef       string `json:"ref"`
	AutoBranch    bool   `json:"autoBranch"`
	NewRepo       bool   `json:"newRepo"`
	DefaultBranch string `json:"defaultBranch"`
	CommitName    string `json:"commitName"`
	CommitEmail   string `json:"commitEmail"`
}

type CheckoutResult struct {
	// BranchMismatchMember identifies the one-based input member for internal diagnostics only.
	BranchMismatchMember int              `json:"branchMismatchMember,omitempty"`
	ErrorPath            string           `json:"errorPath,omitempty"`
	Members              []CheckoutResult `json:"members,omitempty"`
	Unborn               bool             `json:"unborn,omitempty"`
	BaseSHA              string           `json:"base"`
	Branch               string           `json:"branch"`
	Skipped              []string         `json:"skipped"`
	Truncated            bool             `json:"truncated"`
	Error                string           `json:"error"`
}

// Confirmed distinguishes an empty receipt from a verified empty repository.
// Linked worktrees and explicitly selected branches always need a commit.
func (r CheckoutResult) Confirmed(tree Tree) bool {
	return r.Error == "" && (r.BaseSHA != "" || r.Unborn && tree.SpaceID == "" && tree.RepoDir != "" && tree.Branch == "")
}

type Pair struct {
	Source      Tree `json:"source"`
	Target      Tree `json:"target"`
	SummaryOnly bool `json:"summaryOnly,omitempty"`
}

type Review struct {
	HeadSHA      string `json:"headSha"`
	TargetSHA    string `json:"targetSha"`
	Branch       string `json:"branch"`
	TargetBranch string `json:"targetBranch"`
	Dirty        bool   `json:"dirty"`
	TargetDirty  bool   `json:"targetDirty"`
	TargetSparse bool   `json:"targetSparse,omitempty"`
	PathBlocked  bool   `json:"pathBlocked,omitempty"`
	Conflict     bool   `json:"conflict"`
	Mergeable    bool   `json:"mergeable"`
	Truncated    bool   `json:"truncated"`
	Diff         string `json:"diff"`
}

type MergeResult struct {
	SHA      string `json:"sha"`
	Conflict bool   `json:"conflict"`
}

type SetupResult struct {
	Copied int    `json:"copied"`
	Log    string `json:"log"`
	Failed bool   `json:"failed"`
}

// Removal only lists verified members of a workspace. Anything else
// present in its directory is user data and prevents removal.
type Removal struct {
	SpaceID      string `json:"space"`
	Trees        []Tree `json:"trees"`
	AllowMissing bool   `json:"allowMissing"`
}
