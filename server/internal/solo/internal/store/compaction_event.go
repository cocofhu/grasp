package store

const compactionEvent = "context_compaction"

//grasp:enum
type compactionMode string

const (
	compactNative  compactionMode = "native"
	compactExcerpt compactionMode = "excerpt"
)

//grasp:enum
type CompactionState string

const (
	compactRunning     CompactionState = "running"
	compactSkipped     CompactionState = "skipped"
	CompactFailed      CompactionState = "failed"
	CompactCancelled   CompactionState = "cancelled"
	CompactUnknown     CompactionState = "unknown"
	compactCompleted   CompactionState = "completed"
	CompactUnsupported CompactionState = "unsupported"
	compactPending     CompactionState = "pending"
	compactSuperseded  CompactionState = "superseded"
	compactApplied     CompactionState = "applied"
)

// Compaction is stored as one sanitized event on a context_compact marker.
// No native identifiers, summary text or error bodies belong in this record.
type Compaction struct {
	Type         string          `json:"type"`
	OpID         string          `json:"opId"`
	Mode         compactionMode  `json:"mode"`
	State        CompactionState `json:"state"`
	Revision     int             `json:"revision"`
	BeforeTokens *int64          `json:"beforeTokens,omitempty"`
	AfterTokens  *int64          `json:"afterTokens,omitempty"`
	Trimmed      bool            `json:"trimmed,omitempty"`
}

// NativeOutcome rejects intermediate phases and excerpt states from the wire.
func (e Compaction) NativeOutcome() bool {
	switch e.State {
	case compactCompleted, CompactFailed, compactSkipped, CompactCancelled, CompactUnknown, CompactUnsupported:
		return true
	case compactRunning, compactPending, compactApplied, compactSuperseded:
		return false
	}
	return false
}
