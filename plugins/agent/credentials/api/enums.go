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
