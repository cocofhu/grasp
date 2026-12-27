package schema

// PlatformTarget is the authenticated execution identity. A Server lease or a
// Gateway connection can change without replacing the underlying launch.
type PlatformTarget struct {
	TenantID, PoolID, InstanceID, Generation string
	WorkerGeneration                         string
	SessionID, ChatID, TurnID, OperationID   string
}

// PlatformSubject is resolved from the current conversation and resident.
type PlatformSubject struct {
	UserID, ProjectID, AgentName string
	SandboxID                    uint
	ChatVersion                  uint64
}

type PlatformBinding struct {
	Target  PlatformTarget
	Subject PlatformSubject
	Tools   []string
}

// PlatformGrant is embedded in the active execution. It has no table, key or
// independent lifecycle. A non-nil binding prevents a second issuance even
// after revocation has erased the digest.
type PlatformGrant struct {
	PlatformDigest    []byte           `json:"-"`
	PlatformExpiresAt int64            `json:"-"`
	PlatformBinding   *PlatformBinding `gorm:"serializer:json;type:text" json:"-"`
}
