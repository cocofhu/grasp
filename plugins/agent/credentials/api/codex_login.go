package api

import (
	"errors"
	"time"
)

// CodexLoginHooks receives Codex login lifecycle changes made through the
// credential service: a saved login is pushed to running sandboxes, a gone one
// is no longer handed out. Info decorates the credential list.
type CodexLoginHooks interface {
	CodexLoginSaved(credentialID string)
	CodexLoginGone(credentialID string)
	CodexLoginInfo(credentialID string) *CodexLoginInfo
}

// CodexLoginInfo is the token-free login state shown on the credentials page.
type CodexLoginInfo struct {
	Email       string           `json:"email,omitempty"`
	LastRefresh *time.Time       `json:"lastRefresh,omitempty"`
	Status      CodexLoginStatus `json:"status"`
}

// StoredCodexLogin is one decrypted Codex login with the ciphertext and
// revision it was read at, for a compare-and-swap save.
type StoredCodexLogin struct {
	ID       string
	Body     string
	ValueEnc string
	Revision uint64
}

// ErrCodexLoginConflict reports that the login changed since it was read (the
// user signed in again, or it was revoked): the stored value wins.
var ErrCodexLoginConflict = errors.New("Codex login credential changed during refresh")
