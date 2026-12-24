package worktree

// WorkspaceChangeStatus is the raw Git diff status letter in WorkspaceChangePath.Status.
//
//grasp:enum
type WorkspaceChangeStatus string

const (
	WorkspaceChangeStatusAdded      WorkspaceChangeStatus = "A"
	WorkspaceChangeStatusDeleted    WorkspaceChangeStatus = "D"
	WorkspaceChangeStatusModified   WorkspaceChangeStatus = "M"
	WorkspaceChangeStatusRenamed    WorkspaceChangeStatus = "R"
	WorkspaceChangeStatusCopied     WorkspaceChangeStatus = "C"
	WorkspaceChangeStatusTypeChange WorkspaceChangeStatus = "T"
)
