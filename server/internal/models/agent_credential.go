package models

import "time"

// CredentialPurposeAgent marks a credential an Agent takes on demand through
// grasp-tool. Its secret never enters the sandbox until a use_credential call.
const CredentialPurposeAgent = "agent"

// Agent credential kinds (Credential.SecretKind for purpose agent).
const (
	AgentCredentialLogin  = "login"
	AgentCredentialAPIKey = "api_key"
	AgentCredentialFile   = "file"
	AgentCredentialSSH    = "ssh_private_key"
)

// AgentCredentialPlacement records the files one use_credential call left in
// a sandbox, so a rotated, revoked or deleted credential can be taken back
// from every sandbox that still holds it.
type AgentCredentialPlacement struct {
	ID           string `gorm:"primaryKey" json:"id"`
	CredentialID string `gorm:"uniqueIndex:idx_agent_credential_placement;size:64" json:"credentialId"`
	SandboxName  string `gorm:"uniqueIndex:idx_agent_credential_placement;size:191" json:"sandboxName"`
	// ScopeID is the MCP namespace that placed it: a Solo run ID or a workflow run ID.
	ScopeID  string `gorm:"index" json:"scopeId"`
	NodeID   string `json:"nodeId,omitempty"`
	Revision uint64 `json:"revision"`
	// Entries are cleanup instructions: "rm:<path>", "restore:<path>" or
	// "sshblock:<credential id>". Paths start with "~/".
	Entries []string `gorm:"serializer:json" json:"entries"`
	// ReclaimPending marks files a change could not take back because the
	// sandbox was not running (an E2B pause keeps its disk). They are taken
	// back as soon as the sandbox runs again.
	ReclaimPending bool      `json:"reclaimPending,omitempty"`
	CreatedAt      time.Time `json:"createdAt"`
	UpdatedAt      time.Time `json:"updatedAt"`
}
