package workspace

// WorkspaceKind describes the enduring relationship to a task.
//
//grasp:enum
type WorkspaceKind string

const (
	WorkspaceDefault  WorkspaceKind = "default"
	WorkspaceIsolated WorkspaceKind = "isolated"
)

// WorkspaceMode is the choice made for a single admission.
//
//grasp:enum
type WorkspaceMode string

const (
	WorkspaceInherit WorkspaceMode = "inherit"
	WorkspaceIsolate WorkspaceMode = "isolated"
)
