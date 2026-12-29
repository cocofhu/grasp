package turn

const CompactionEvent = "context_compaction"

//grasp:enum
type CompactionMode string

const (
	CompactNative  CompactionMode = "native"
	CompactExcerpt CompactionMode = "excerpt"
)

//grasp:enum
type CompactionState string

const (
	CompactRunning     CompactionState = "running"
	CompactSkipped     CompactionState = "skipped"
	CompactFailed      CompactionState = "failed"
	CompactCancelled   CompactionState = "cancelled"
	CompactUnknown     CompactionState = "unknown"
	CompactCompleted   CompactionState = "completed"
	CompactUnsupported CompactionState = "unsupported"
	CompactPending     CompactionState = "pending"
	CompactSuperseded  CompactionState = "superseded"
	CompactApplied     CompactionState = "applied"
)

// Compaction is stored as one sanitized event on a context_compact marker.
// No native identifiers, summary text or error bodies belong in this record.
type Compaction struct {
	Type         string          `json:"type"`
	OpID         string          `json:"opId"`
	Mode         CompactionMode  `json:"mode"`
	State        CompactionState `json:"state"`
	Revision     int             `json:"revision"`
	BeforeTokens *int64          `json:"beforeTokens,omitempty"`
	AfterTokens  *int64          `json:"afterTokens,omitempty"`
	UsagePartial bool            `json:"usagePartial,omitempty"`
	Trimmed      bool            `json:"trimmed,omitempty"`
}

// NativeOutcome rejects intermediate phases and excerpt states from the wire.
func (e Compaction) NativeOutcome() bool {
	switch e.State {
	case CompactCompleted, CompactFailed, CompactSkipped, CompactCancelled, CompactUnknown, CompactUnsupported:
		return true
	case CompactRunning, CompactPending, CompactApplied, CompactSuperseded:
		return false
	}
	return false
}
