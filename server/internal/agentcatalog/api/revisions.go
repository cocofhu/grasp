package api

import "time"

// VcsSource identifies the action that produced a workspace commit.
//
//grasp:enum
type VcsSource string

const (
	VcsSourceSystem  VcsSource = "system"
	VcsSourceStudio  VcsSource = "studio"
	VcsSourceRestore VcsSource = "restore"
	VcsSourceUnset   VcsSource = ""
)

// VcsPathOp records the operation represented by a workspace path change.
//
//grasp:enum
type VcsPathOp string

const (
	VcsPathOpBaseline VcsPathOp = "baseline"
	VcsPathOpRename   VcsPathOp = "rename"
	VcsPathOpRestore  VcsPathOp = "restore"
	VcsPathOpWrite    VcsPathOp = "write"
	VcsPathOpDelete   VcsPathOp = "delete"
)

// VcsCommitMeta is metadata stored in each workspace revision.
type VcsCommitMeta struct {
	SHA       string          `json:"sha"`
	ParentSHA string          `json:"parentSha,omitempty"`
	CreatedAt time.Time       `json:"createdAt"`
	Author    string          `json:"author"`
	Source    VcsSource       `json:"source"`
	Reason    string          `json:"reason"`
	Changes   []VcsPathChange `json:"changes"`
}

// VcsPathChange describes one path operation in a revision.
type VcsPathChange struct {
	Path     string    `json:"path"`
	Op       VcsPathOp `json:"op"` // write, delete, mkdir, rename, restore
	FromPath string    `json:"fromPath,omitempty"`
}
