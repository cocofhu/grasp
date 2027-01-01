package transcript

// MessageMatch identifies one published message and a short plain-text excerpt.
type MessageMatch struct {
	SessionID string `json:"sessionId"`
	MessageID string `json:"messageId"`
	Snippet   string `json:"snippet"`
}

// SearchPage advances by scanned messages, even on pages without hits.
type SearchPage struct {
	Matches    []MessageMatch `json:"matches"`
	NextCursor string         `json:"nextCursor,omitempty"`
}
