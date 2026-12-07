package gateshare

import implementation "github.com/cocofhu/grasp/internal/share/internal/links"

type (
	AuditEntry                   = implementation.AuditEntry
	AuditSink                    = implementation.AuditSink
	EmbedRef                     = implementation.EmbedRef
	GateShareLink                = implementation.GateShareLink
	GateShareNonce               = implementation.GateShareNonce
	GateShareVisitorConversation = implementation.GateShareVisitorConversation
	InboxKey                     = implementation.InboxKey
	InboxTarget                  = implementation.InboxTarget
	IPLimiter                    = implementation.IPLimiter
	LookupResult                 = implementation.LookupResult
	NonceStore                   = implementation.NonceStore
	PreviewActiveItem            = implementation.PreviewActiveItem
	PreviewAnnotation            = implementation.PreviewAnnotation
	PreviewExtras                = implementation.PreviewExtras
	PreviewSessionHub            = implementation.PreviewSessionHub
	PreviewTicketClaims          = implementation.PreviewTicketClaims
	PreviewTurn                  = implementation.PreviewTurn
	PublicPreview                = implementation.PublicPreview
	RateBucket                   = implementation.RateBucket
	Service                      = implementation.Service
	SparsePreviewKnown           = implementation.SparsePreviewKnown
	TicketStore                  = implementation.TicketStore
)

const (
	ActionCancel              = implementation.ActionCancel
	ActionDecide              = implementation.ActionDecide
	ActionLive                = implementation.ActionLive
	ActionReply               = implementation.ActionReply
	HeaderIssueNonce          = implementation.HeaderIssueNonce
	HeaderKnownStructuredHash = implementation.HeaderKnownStructuredHash
	HeaderKnownTurnsHash      = implementation.HeaderKnownTurnsHash
	HeaderKnownUpstreamHash   = implementation.HeaderKnownUpstreamHash
	HeaderKnownVisualHTMLHash = implementation.HeaderKnownVisualHTMLHash
	HeaderSilentPoll          = implementation.HeaderSilentPoll
	MaxVisitorLanesPerLink    = implementation.MaxVisitorLanesPerLink
	PreviewRateMax            = implementation.PreviewRateMax
	ProductKindAppPreview     = implementation.ProductKindAppPreview
	ProductKindStructured     = implementation.ProductKindStructured
	ProductKindUnset          = implementation.ProductKindUnset
	ProductKindVisual         = implementation.ProductKindVisual
	PublicDialogueNodeID      = implementation.PublicDialogueNodeID
	PublicPreviewModeURL      = implementation.PublicPreviewModeURL
	RateBucketDecide          = implementation.RateBucketDecide
	RateBucketPreview         = implementation.RateBucketPreview
	RateBucketPreviewEvents   = implementation.RateBucketPreviewEvents
	RateBucketTicket          = implementation.RateBucketTicket
)

var (
	Allow                       = implementation.Allow
	ApplySparsePreview          = implementation.ApplySparsePreview
	BuildPreviewDTO             = implementation.BuildPreviewDTO
	BuildReviewPreviewDTO       = implementation.BuildReviewPreviewDTO
	ClampComment                = implementation.ClampComment
	ClampExternalName           = implementation.ClampExternalName
	DialogueImageCatalog        = implementation.DialogueImageCatalog
	ErrActionConflict           = implementation.ErrActionConflict
	ErrAuditRequired            = implementation.ErrAuditRequired
	ErrCommentRequired          = implementation.ErrCommentRequired
	ErrGateNotPending           = implementation.ErrGateNotPending
	ErrInvalidPermissionPreset  = implementation.ErrInvalidPermissionPreset
	ErrInvalidTTL               = implementation.ErrInvalidTTL
	ErrNameRequired             = implementation.ErrNameRequired
	ErrNoStandardAction         = implementation.ErrNoStandardAction
	ErrNotActive                = implementation.ErrNotActive
	ErrNotFound                 = implementation.ErrNotFound
	ErrNotHumanGate             = implementation.ErrNotHumanGate
	ErrNotReviewSession         = implementation.ErrNotReviewSession
	ErrPermissionDenied         = implementation.ErrPermissionDenied
	ErrReviewBusy               = implementation.ErrReviewBusy
	ErrReviewNotPending         = implementation.ErrReviewNotPending
	ErrReviewValidation         = implementation.ErrReviewValidation
	ErrRunEnded                 = implementation.ErrRunEnded
	ErrTokenInvalid             = implementation.ErrTokenInvalid
	ErrUsedReadonly             = implementation.ErrUsedReadonly
	FilterPublicBrokerFrame     = implementation.FilterPublicBrokerFrame
	FilterPublicLaneFrame       = implementation.FilterPublicLaneFrame
	HashToken                   = implementation.HashToken
	InferPreviewMode            = implementation.InferPreviewMode
	IsFailAction                = implementation.IsFailAction
	IsWhitelistedExternalAction = implementation.IsWhitelistedExternalAction
	MaskIP                      = implementation.MaskIP
	NewIPLimiter                = implementation.NewIPLimiter
	NewNonceStore               = implementation.NewNonceStore
	NewPreviewSessionHub        = implementation.NewPreviewSessionHub
	NewTicketStore              = implementation.NewTicketStore
	PublicLiveSession           = implementation.PublicLiveSession
	PublicOriginFromRequest     = implementation.PublicOriginFromRequest
	SanitizeActiveItemFrom      = implementation.SanitizeActiveItemFrom
	SanitizeAnnotations         = implementation.SanitizeAnnotations
	SanitizeLiveEvents          = implementation.SanitizeLiveEvents
	SanitizeParts               = implementation.SanitizeParts
	SanitizeTurnsFrom           = implementation.SanitizeTurnsFrom
	SanitizeUpstream            = implementation.SanitizeUpstream
	SummarizeUA                 = implementation.SummarizeUA
	ValidCredentialShape        = implementation.ValidCredentialShape
	ValidTokenShape             = implementation.ValidTokenShape
	VisitorLane                 = implementation.VisitorLane
	WantPreviewNonce            = implementation.WantPreviewNonce
)
