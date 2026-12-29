package provider

import "context"

// Compactor runs on the same native conversation as Prompt. The bridge owns
// serialization, progress reporting and the single final prompt_done frame.
// Only Unsupported guarantees that no action was dispatched.
type Compactor interface {
	Compact(context.Context) Compaction
}

type CompactState string

const (
	CompactCompleted   CompactState = "completed"
	CompactSkipped     CompactState = "skipped"
	CompactFailed      CompactState = "failed"
	CompactCancelled   CompactState = "cancelled"
	CompactUnknown     CompactState = "unknown"
	CompactUnsupported CompactState = "unsupported"
)

// Compaction carries only evidence reported by the tool. Billing usage is
// transferred separately from context size and never used to estimate it.
type Compaction struct {
	State        CompactState          `json:"state"`
	BeforeTokens *int64                `json:"beforeTokens,omitempty"`
	AfterTokens  *int64                `json:"afterTokens,omitempty"`
	Trimmed      bool                  `json:"trimmed,omitempty"`
	UsagePartial bool                  `json:"-"`
	Usage        map[string]TokenUsage `json:"-"`
}
