package api

// CodexLoginStatus describes the health of a saved Codex credential.
//
//grasp:enum
type CodexLoginStatus string

const (
	CodexLoginOK           CodexLoginStatus = "ok"
	CodexLoginNeedsRelogin CodexLoginStatus = "needs_relogin"
	CodexLoginNetworkError CodexLoginStatus = "network_error"
)

// CredentialViewSource distinguishes personal workspace credentials from workflow declarations.
//
//grasp:enum
type CredentialViewSource string

const (
	CredentialViewSourceWorkspace CredentialViewSource = "workspace"
	CredentialViewSourceWorkflow  CredentialViewSource = "workflow"
)
