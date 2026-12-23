package blob

// PromptImage is a chat attachment. New persistence uses Ref (blob:{id})
// with bytes in BlobStore; Data is base64 only on inbound requests and when
// hydrating for ACP wire format. Name is optional; when empty the Bridge falls
// back to attachment-N.ext.
type PromptImage struct {
	Data      string `json:"data,omitempty"`      // base64 (no data: prefix); cleared before DB write
	Ref       string `json:"ref,omitempty"`       // blob:{id} after externalization
	MimeType  string `json:"mimeType"`            // e.g. image/png or application/pdf
	Name      string `json:"name,omitempty"`      // original filename when known
	SizeBytes int64  `json:"sizeBytes,omitempty"` // decoded byte length when known
	// History is wire-only: an earlier turn's attachment re-sent so the
	// sandbox has it on disk again. Never set on persisted rows.
	History bool `json:"history,omitempty"`
}
