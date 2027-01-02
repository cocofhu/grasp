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

// Client is valid only for the lifetime of the project lease.
type Client interface {
	Checkout
	RemoveWorktrees(context.Context, []Removal, bool) error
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

type CheckoutInput struct {
	VerifyOnly bool `json:"verifyOnly,omitempty"`
	Tree

	AllowClone   bool   `json:"allowClone"`
	BaseRef      string `json:"ref"`
	AutoBranch   bool   `json:"autoBranch"`
	NewRepo      bool   `json:"newRepo"`
	SourceBranch string `json:"sourceBranch"`
	CommitName   string `json:"commitName"`
	CommitEmail  string `json:"commitEmail"`
}

type CheckoutResult struct {
	Unborn    bool     `json:"unborn,omitempty"`
	BaseSHA   string   `json:"base"`
	Branch    string   `json:"branch"`
	Skipped   []string `json:"skipped"`
	Truncated bool     `json:"truncated"`
	Error     string   `json:"error"`
}

// Confirmed distinguishes an empty receipt from a verified empty repository.
// Linked worktrees and explicitly selected branches always need a commit.
func (r CheckoutResult) Confirmed(tree Tree) bool {
	return r.Error == "" && (r.BaseSHA != "" || r.Unborn && tree.SpaceID == "" && tree.RepoDir != "" && tree.Branch == "")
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
