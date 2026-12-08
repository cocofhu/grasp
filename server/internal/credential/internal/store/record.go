package store

import (
	"time"

	"github.com/cocofhu/grasp/internal/models"
)

// Credential is a workspace secret managed from the settings UI.
// ValueEnc is AES-GCM ciphertext and is never serialized to API responses.
// Hash-based credentials (workflow keys) keep their existing
// dedicated models; this model is for reusable runtime secrets.
type Credential struct {
	ID             string                      `gorm:"primaryKey" json:"id"`
	Purpose        models.CredentialPurpose    `gorm:"index" json:"purpose,omitempty"`
	Issuer         string                      `json:"issuer,omitempty"`
	ToolID         string                      `json:"toolId,omitempty"`
	SecretKind     models.CredentialSecretKind `json:"secretKind,omitempty"`
	Host           string                      `json:"host,omitempty"`
	SecretRevision uint64                      `json:"secretRevision"`
	Type           models.CredentialType       `json:"type"` // ai | git | ssh | mcp | custom | workflow
	Provider       string                      `json:"provider,omitempty"`
	Name           string                      `json:"name"`
	Target         string                      `json:"target,omitempty"`
	EnvKey         string                      `gorm:"index" json:"envKey,omitempty"`
	ValueEnc       string                      `json:"-"`
	KnownHosts     string                      `gorm:"type:text" json:"knownHosts,omitempty"` // public OpenSSH known_hosts of an SSH key (purpose=ssh only)
	BuiltinSlot    string                      `json:"-"`
	Metadata       map[string]any              `gorm:"serializer:json" json:"metadata,omitempty"`
	Enabled        bool                        `json:"enabled"`
	RevokedAt      *time.Time                  `json:"revokedAt,omitempty"`
	CreatedAt      time.Time                   `json:"createdAt"`
	UpdatedAt      time.Time                   `json:"updatedAt"`
}
