package gateshare

// RateBucket identifies which public share operation uses a rate limit.
//
//grasp:enum
type RateBucket string

const (
	RateBucketPreview RateBucket = "preview"
	RateBucketDecide  RateBucket = "decide"
	RateBucketTicket  RateBucket = "ticket"
	// Reconnecting viewers must not consume the ticket issuance/renewal quota.
	RateBucketPreviewEvents RateBucket = "preview_events"
	RateBucketUnset         RateBucket = ""
)

// ProductKind identifies the preview product on a public share.
//
//grasp:enum
type ProductKind string

const (
	ProductKindVisual     ProductKind = "visual"
	ProductKindStructured ProductKind = "structured"
	ProductKindAppPreview ProductKind = "app"
	ProductKindUnset      ProductKind = ""
)

// publicPayloadField identifies public payload keys that receive special sanitization.
//
//grasp:enum
type publicPayloadField string

const (
	publicPayloadFieldRunid        publicPayloadField = "runid"
	publicPayloadFieldRunID        publicPayloadField = "run_id"
	publicPayloadFieldWorkflowid   publicPayloadField = "workflowid"
	publicPayloadFieldWorkflowID   publicPayloadField = "workflow_id"
	publicPayloadFieldWorkflowname publicPayloadField = "workflowname"
	publicPayloadFieldWorkflowName publicPayloadField = "workflow_name"
	publicPayloadFieldURL          publicPayloadField = "url"
	publicPayloadFieldHref         publicPayloadField = "href"
)

// PublicPreviewMode selects the remote, same-origin, or URL preview surface.
//
//grasp:enum
type PublicPreviewMode string

const (
	PublicPreviewModeVNC PublicPreviewMode = "vnc"
	PublicPreviewModeAPI PublicPreviewMode = "api"
	PublicPreviewModeURL PublicPreviewMode = "url"
)
