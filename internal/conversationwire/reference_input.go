package conversationwire

// ReferenceInput is what the client may send: the kind and a stable target.
// Titles, states and URLs are always resolved by the server.
type ReferenceInput struct {
	Kind   string `json:"kind"`
	Target string `json:"target"`
	// Revision pins an artifact reference to one stored version; 0 means the
	// current version. Other kinds ignore it.
	Revision int `json:"revision,omitempty"`
}
