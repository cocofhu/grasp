package projects

import (
	"context"
	"errors"
	"fmt"
	"testing"

	"github.com/cocofhu/grasp/plugins/projects/workspaces/api"
	"github.com/cocofhu/grasp/plugins/projects/workspaces/api/worktree"
)

func TestSnapshotReason(t *testing.T) {
	for _, tc := range []struct {
		code   string
		member int
		err    error
		want   string
	}{
		{checkoutUnsafeDirectory, 1, nil, "branch_mismatch"},
		{checkoutUnsafeDirectory, 0, nil, "unsafe_directory"},
		{checkoutUnsafeDirectory, 2, nil, "unsafe_directory"},
		{api.NestedRepository, 0, nil, "nested_repository"},
		{"snapshotChanged", 0, nil, "source_changed"},
		{checkoutFailed, 0, nil, "git_failed"},
		{"branchConflict", 0, nil, "branch_conflict"},
		{"", 0, nil, "member_count"},
		{"untrusted text", 0, nil, "checkout_failed"},
		{"", 0, fmt.Errorf("wrapped: %w", context.DeadlineExceeded), "deadline"},
		{"", 0, context.Canceled, "canceled"},
		{"", 0, errors.New("untrusted message"), "sandbox_request"},
	} {
		r := worktree.CheckoutResult{Error: tc.code, BranchMismatchMember: tc.member, ErrorPath: "private-directory"}
		if got := snapshotReason(r, tc.err, 1); got != tc.want {
			t.Fatalf("snapshot classification: got %q, want %q", got, tc.want)
		}
	}
}
