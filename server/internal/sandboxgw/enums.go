package sandboxgw

// Driver identifies a sandbox gateway driver known to the server.
//
//grasp:enum
type Driver string

const (
	DriverUnset      Driver = ""
	DriverE2B        Driver = "e2b"
	DriverDocker     Driver = "docker"
	DriverKubernetes Driver = "kubernetes"
)

// runtimeManifestField identifies the keys the server reads from a sandbox runtime manifest.
//
//grasp:enum
type runtimeManifestField string

const (
	manifestVersion  runtimeManifestField = "version"
	manifestArch     runtimeManifestField = "arch"
	manifestMinImage runtimeManifestField = "min_image"
)

// ChangeVCS indicates how repositories are represented in a sandbox change report.
//
//grasp:enum
type ChangeVCS string

const (
	ChangeVCSUnset ChangeVCS = ""
	ChangeVCSGit   ChangeVCS = "git"
	ChangeVCSNone  ChangeVCS = "none"
	ChangeVCSMulti ChangeVCS = "multi"
)

// ChangedFileStatus describes a path change in a sandbox change report.
//
//grasp:enum
type ChangedFileStatus string

const (
	ChangedFileUnset      ChangedFileStatus = ""
	ChangedFileModified   ChangedFileStatus = "modified"
	ChangedFileUntracked  ChangedFileStatus = "untracked"
	ChangedFileAdded      ChangedFileStatus = "added"
	ChangedFileDeleted    ChangedFileStatus = "deleted"
	ChangedFileRenamed    ChangedFileStatus = "renamed"
	ChangedFileCopied     ChangedFileStatus = "copied"
	ChangedFileTypeChange ChangedFileStatus = "typechange"
)

// BranchSyncResult reports how SyncBranch handled a shared sandbox repository.
//
//grasp:enum
type BranchSyncResult string

const (
	BranchSyncUnset    BranchSyncResult = ""
	BranchSyncMissing  BranchSyncResult = "missing"
	BranchSyncCurrent  BranchSyncResult = "current"
	BranchSyncDirty    BranchSyncResult = "dirty"
	BranchSyncSwitched BranchSyncResult = "switched"
	BranchSyncAbsent   BranchSyncResult = "absent"
)
