package models

// ShareLinkKind identifies what a GateShareLink authorizes.
//
//grasp:enum
type ShareLinkKind string

const (
	ShareLinkKindHumanGate  ShareLinkKind = "human_gate"
	ShareLinkKindReview     ShareLinkKind = "review"
	ShareLinkKindAppPreview ShareLinkKind = "app_preview"
)

// ShareLinkState describes a share link in the public share API.
//
//grasp:enum
type ShareLinkState string

const (
	ShareLinkStateUnset   ShareLinkState = ""
	ShareLinkStateNone    ShareLinkState = "none"
	ShareLinkStateActive  ShareLinkState = "active"
	ShareLinkStateUsed    ShareLinkState = "used"
	ShareLinkStateRevoked ShareLinkState = "revoked"
	ShareLinkStateExpired ShareLinkState = "expired"
)

// EmbedKind identifies the scope of an EmbedTicket or EmbedSession.
//
//grasp:enum
type EmbedKind string

const (
	EmbedKindSession    EmbedKind = "session"
	EmbedKindShare      EmbedKind = "share"
	EmbedKindSolo       EmbedKind = "solo"
	EmbedKindAppPreview EmbedKind = "app-preview"
)

// PreviewTicketPurpose identifies the endpoint authorized by a GateSharePreviewTicket.
//
//grasp:enum
type PreviewTicketPurpose string

const (
	PreviewPurposeUnset PreviewTicketPurpose = ""
	PreviewPurposeVNC   PreviewTicketPurpose = "vnc"
	PreviewPurposeAPI   PreviewTicketPurpose = "api"
)
