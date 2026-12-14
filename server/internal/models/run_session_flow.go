package models

import "time"

// RunSessionFlow keeps the orchestration cursor separate from the Solo
// dialogue and sandbox. A transition replaces the visit and its outbox in
// the same transaction that settles the previous StateRun.
type RunSessionFlow struct {
	Owner        string                       `json:"owner"`
	NodeID       string                       `json:"nodeId"`
	VisitID      uint                         `json:"visitId,omitempty"`
	AgentReady   bool                         `json:"agentReady,omitempty"`
	CloseQueued  bool                         `json:"closeQueued,omitempty"`
	Reopen       bool                         `json:"reopen,omitempty"`
	Handoff      string                       `json:"handoff,omitempty"`
	Turns        []RunSessionTurn             `json:"turns,omitempty"`
	Products     map[string]RunSessionProduct `json:"products,omitempty"`
	Completed    map[string]bool              `json:"completed,omitempty"`
	Rollbacks    map[string]int               `json:"rollbacks,omitempty"`
	SuccessSteps int                          `json:"successSteps,omitempty"`
	Retries      int                          `json:"retries,omitempty"`
	Nudges       int                          `json:"nudges,omitempty"`

	// AgentElapsed sums settled Agent execution intervals for the current visit.
	// The receipt records dispatch after sandbox and model preparation.
	AgentElapsed time.Duration `json:"agentElapsedNs,omitempty"`

	// ControlTurns records only generated delivery IDs for each archived visit.
	// An empty entry distinguishes a user-only visit from pre-attribution history.
	ControlTurns map[uint][]string `json:"controlTurns,omitempty"`
}

// RunSessionTurnKind identifies the reason the workflow sent a turn.
//
//grasp:enum
type RunSessionTurnKind string

const (
	RunSessionTurnAutomatic RunSessionTurnKind = "automatic"
	RunSessionTurnOpening   RunSessionTurnKind = "opening"
	RunSessionTurnReply     RunSessionTurnKind = "reply"
	RunSessionTurnConfirm   RunSessionTurnKind = "confirm"
)

// RunSessionTurn is an outbox record. Its stable request id is saved before
// Submit. Retryable inputs are retained until settlement proves dispatch.
type RunSessionTurn struct {
	RequestID         string             `json:"requestId"`
	TurnID            string             `json:"turnId,omitempty"`
	Kind              RunSessionTurnKind `json:"kind"`
	GeneratedOpening  bool               `json:"generatedOpening,omitempty"`
	UserConfirmation  bool               `json:"userConfirmation,omitempty"`
	Input             *CompositeText     `json:"input,omitempty"`
	Instruction       string             `json:"instruction,omitempty"`
	InstructionImages []PromptImage      `json:"instructionImages,omitempty"`
	Confirmation      string             `json:"confirmation,omitempty"` // Request-specific, never transferred with the task.
	Failure           string             `json:"failure,omitempty"`
	Annotations       []ReactAnnotation  `json:"annotations,omitempty"`
	Abort             bool               `json:"abort,omitempty"`
	// SupplementalProducts preserves the evidence of an automatic visit's
	// extra turns separately from the controlling turn's required outputs.
	SupplementalProducts map[string]RunSessionProduct `json:"supplementalProducts,omitempty"`
	// VerdictPending marks a terminal automatic turn whose execution time
	// is charged while earlier accepted supplements finish.
	VerdictPending bool `json:"verdictPending,omitempty"`
	Settled        bool `json:"settled,omitempty"`
}

// IsControl reports whether the visible input was supplied by the engine.
// A confirmation with user content still authorizes completion.
func (t RunSessionTurn) IsControl() bool {
	return t.GeneratedOpening || t.Kind == RunSessionTurnAutomatic || (t.Kind == RunSessionTurnConfirm && !t.UserConfirmation)
}

// DeliveryID also covers a submission accepted just before a lost acknowledgement.
func (t RunSessionTurn) DeliveryID(runID string) string {
	if t.TurnID != "" {
		return t.TurnID
	}
	return WorkflowDeliveryID(runID, t.RequestID)
}

// RunSessionProduct is the exact version written by a turn of the current visit.
type RunSessionProduct struct {
	ArtifactID string `json:"artifactId"`
	Revision   int    `json:"revision"`
}
