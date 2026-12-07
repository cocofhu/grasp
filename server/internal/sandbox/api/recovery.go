package api

// RunRecoveryTarget identifies the saved workflow execution to restore.
type RunRecoveryTarget struct {
	RunID   string
	NodeID  string
	Profile string
	Token   string
}
