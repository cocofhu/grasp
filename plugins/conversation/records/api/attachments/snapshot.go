package attachments

// ArtifactAttachment pins the exact delivered revision. It contains no storage
// path or bytes and is safe to keep on a message and return to an authorized UI.
type ArtifactAttachment struct {
	// DeliveryID is the opaque receipt key. Only message JSON needs a copy.
	DeliveryID string       `gorm:"-" json:"deliveryId,omitempty"`
	ArtifactID string       `json:"artifactId"`
	Revision   int          `json:"revision"`
	Name       string       `json:"name"`
	Kind       ArtifactKind `json:"kind"`
	MimeType   string       `json:"mimeType,omitempty"`
	SizeBytes  int          `json:"sizeBytes"`
	Caption    string       `json:"caption,omitempty"`
}
