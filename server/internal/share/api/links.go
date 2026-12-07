package api

import (
	"context"
	"time"

	"github.com/cocofhu/grasp/internal/run/sharefacts"
)

// LinkKind identifies the instance associated with a share link.
//
//grasp:enum
type LinkKind string

const (
	KindHumanGate  LinkKind = "human_gate"
	KindReview     LinkKind = "review"
	KindAppPreview LinkKind = "app_preview"
)

// LinkState is the lifecycle state reported to a share caller.
//
//grasp:enum
type LinkState string

const (
	StateUnset   LinkState = ""
	StateNone    LinkState = "none"
	StateActive  LinkState = "active"
	StateUsed    LinkState = "used"
	StateRevoked LinkState = "revoked"
	StateExpired LinkState = "expired"
)

// Link describes a resolved share credential for internal authorization.
// HTTP handlers return Status or CreatedLink for link management responses.
type Link struct {
	ID               string     `json:"id"`
	TokenHash        string     `json:"-"`
	Kind             LinkKind   `json:"kind"`
	RunID            string     `json:"runId"`
	NodeID           string     `json:"nodeId"`
	Iteration        int        `json:"iteration"`
	GateID           *uint      `json:"gateId,omitempty"`
	PreviewPort      int        `json:"-"`
	PreviewSandboxID uint       `json:"-"`
	PreviewChatMode  string     `json:"-"`
	CreatedBy        string     `json:"createdBy"`
	TTLTier          string     `json:"ttlTier"`
	PermissionPreset string     `json:"permissionPreset"`
	ExpiresAt        time.Time  `json:"expiresAt"`
	RevokedAt        *time.Time `json:"revokedAt,omitempty"`
	UsedAt           *time.Time `json:"usedAt,omitempty"`
	UsedAction       string     `json:"usedAction,omitempty"`
	UsedLane         string     `json:"usedLane,omitempty"`
	CreatedAt        time.Time  `json:"createdAt"`
}

// Lookup contains the share link and the frozen run facts used to authorize it.
type Lookup struct {
	Link Link             `json:"link"`
	Kind LinkKind         `json:"kind"`
	Gate sharefacts.Gate  `json:"gate"`
	Run  sharefacts.Run   `json:"run"`
	Node *sharefacts.Node `json:"node,omitempty"`
}

// Status is the link management view without a bearer credential.
type Status struct {
	State            LinkState  `json:"state"`
	TTLTier          string     `json:"ttlTier,omitempty"`
	PermissionPreset string     `json:"permissionPreset,omitempty"`
	ExpiresAt        *time.Time `json:"expiresAt,omitempty"`
	RemainingSec     *int64     `json:"remainingSec,omitempty"`
	UsedAt           *time.Time `json:"usedAt,omitempty"`
	RevokedAt        *time.Time `json:"revokedAt,omitempty"`
	CanCreate        bool       `json:"canCreate"`
	CanManage        bool       `json:"canManage"`
	HasPass          bool       `json:"hasPass"`
	HasFail          bool       `json:"hasFail"`
}

type CreatedLink struct {
	ID               string    `json:"id"`
	URL              string    `json:"url"`
	TTLTier          string    `json:"ttlTier"`
	PermissionPreset string    `json:"permissionPreset"`
	ExpiresAt        time.Time `json:"expiresAt"`
	State            LinkState `json:"state"`
}

// ManagedLinks serves one family of approval or review links.
type ManagedLinks interface {
	Status(ctx context.Context, runID, nodeID string) (Status, error)
	Create(ctx context.Context, runID, nodeID, ttlTier, permissionPreset, createdBy, origin string) (*CreatedLink, error)
	Regenerate(ctx context.Context, runID, nodeID, createdBy, origin string) (*CreatedLink, error)
	Revoke(ctx context.Context, runID, nodeID, actor string) error
}

type ApprovalLinks interface {
	LookupByToken(ctx context.Context, token string) (*Lookup, LinkState, error)
	LoadLinkByTokenHash(ctx context.Context, hash string) (*Link, error)
	ConsumeCAS(ctx context.Context, linkID, action string) (bool, *Link, error)
	RollbackConsume(ctx context.Context, linkID string) error
	RecordUsedLane(ctx context.Context, linkID, lane string)
	RecordUseAudit(ctx context.Context, runID, nodeID, action, externalName, maskedIP, uaSummary string,
		createdAt, expiresAt time.Time, revokedAt, usedAt *time.Time)
}

type AppPreviews interface {
	CreateAppPreview(ctx context.Context, runID, nodeID string, sandboxID uint, port, iteration int, mode, owner, origin string) (*CreatedLink, error)
	RevokeAppPreview(ctx context.Context, runID, nodeID string, sandboxID uint, port int, mode string) error
	LookupAppPreview(ctx context.Context, token string) (*Link, bool)
	LookupAppPreviewByHash(ctx context.Context, hash string) (*Link, bool)
}

type Revocations interface {
	RevokeUnusedForRun(ctx context.Context, runID string)
	RevokeUnusedForGate(ctx context.Context, runID, nodeID string, iteration int)
	RevokeUnusedForNode(ctx context.Context, runID, nodeID string)
}

type InboxKey struct {
	RunID     string `json:"runId"`
	NodeID    string `json:"nodeId"`
	Iteration int    `json:"iteration"`
}

type InboxTarget struct {
	Key     InboxKey                `json:"key"`
	Review  bool                    `json:"review"`
	Done    bool                    `json:"done"`
	Actions []sharefacts.GateAction `json:"actions,omitempty"`
}

type InboxStatusReader interface {
	InboxStatuses(ctx context.Context, keys []InboxKey, targets []InboxTarget) []Status
}

// Links binds the separate share contracts used by the server entry points.
type Links struct {
	Gate        ManagedLinks
	Review      ManagedLinks
	Approval    ApprovalLinks
	AppPreviews AppPreviews
	Revocations Revocations
	Inbox       InboxStatusReader
}
