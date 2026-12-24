package store

import (
	"time"

	"github.com/cocofhu/grasp/plugins/agent/credentials/api/envauth"
)

// Credential is an installation secret managed from the settings UI.
// ValueEnc is AES-GCM ciphertext and is never serialized to API responses.
type Credential struct {
	ID             string                       `gorm:"primaryKey" json:"id"`
	Purpose        envauth.CredentialPurpose    `gorm:"index" json:"purpose,omitempty"`
	Issuer         string                       `json:"issuer,omitempty"`
	ToolID         string                       `json:"toolId,omitempty"`
	SecretKind     envauth.CredentialSecretKind `json:"secretKind,omitempty"`
	Host           string                       `json:"host,omitempty"`
	SecretRevision uint64                       `json:"secretRevision"`
	Type           envauth.CredentialType       `json:"type"`
	Provider       string                       `json:"provider,omitempty"`
	Name           string                       `json:"name"`
	Target         string                       `json:"target,omitempty"`
	EnvKey         string                       `gorm:"index" json:"envKey,omitempty"`
	ValueEnc       string                       `json:"-"`
	KnownHosts     string                       `gorm:"type:text" json:"knownHosts,omitempty"` // public OpenSSH known_hosts of an SSH key (purpose=ssh only)
	BuiltinSlot    string                       `json:"-"`
	Metadata       map[string]any               `gorm:"serializer:json" json:"metadata,omitempty"`
	Enabled        bool                         `json:"enabled"`
	RevokedAt      *time.Time                   `json:"revokedAt,omitempty"`
	CreatedAt      time.Time                    `json:"createdAt"`
	UpdatedAt      time.Time                    `json:"updatedAt"`
}
