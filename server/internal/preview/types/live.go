package previewtypes

import "time"

// LiveVariant is one variant the agent reported.
type LiveVariant struct {
	N     int    `json:"n"`
	Label string `json:"label,omitempty"`
}

// LiveSession represents one Live variant session: who asked,
// on which node, and where it stands. The page rebuilds its UI from source
// markers; this state drives the chat card, dedupe and the confirm gate.
type LiveSession struct {
	ID       string          `json:"sid"`
	RunID    string          `json:"runId"`
	NodeID   string          `json:"nodeId"`
	Owner    string          `json:"-"`
	Mode     LiveSessionMode `json:"mode"` // replace | insert | steer
	Action   LiveAction      `json:"action,omitempty"`
	Prompt   string          `json:"prompt,omitempty"`
	Count    int             `json:"count,omitempty"`
	Selector string          `json:"selector,omitempty"`
	Summary  string          `json:"summary,omitempty"` // tag + visible text
	URL      string          `json:"url,omitempty"`
	State    LiveState       `json:"state"`
	File     string          `json:"file,omitempty"`
	Variants []LiveVariant   `json:"variants,omitempty"`
	Selected int             `json:"selected,omitempty"`
	// FinalParams is the immutable parameter snapshot used for adoption.
	FinalParams map[string]any `json:"-"`
	RetryAccept bool           `json:"retryAccept,omitempty"`
	// MountAutoReported caps page-detected mount_failed at one per attempt:
	// every open preview tab and reload would otherwise report again after
	// each agent "ready", looping without the person doing anything.
	MountAutoReported bool      `json:"mountAutoReported,omitempty"`
	Error             string    `json:"error,omitempty"`
	CreatedAt         time.Time `json:"createdAt"`
	UpdatedAt         time.Time `json:"updatedAt"`
}

// Open reports whether the session still has (or will have) preview markers
// in source.
func (s *LiveSession) Open() bool { return LiveStateOpen(s.State) }

// LiveStateOpen reports whether state is non-terminal.
func LiveStateOpen(state LiveState) bool {
	switch state {
	case LiveStateAccepted, LiveStateDiscarded, LiveStateDone:
		return false
	} //exhaustive:ignore The predicate singles out states that close a live session.
	return true
}
