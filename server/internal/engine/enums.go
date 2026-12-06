package engine

// dialogueRowPhase tracks a rendered dialogue row as it becomes sealed.
//
//grasp:enum
type dialogueRowPhase string

const (
	rowRunning dialogueRowPhase = "running"
	rowOrphan  dialogueRowPhase = "orphan"
	rowSealed  dialogueRowPhase = "sealed"
)

// dialoguePhase tracks a dialogue turn, including turns that have no rendered row.
//
//grasp:enum
type dialoguePhase string

const (
	DialogueTurnQueued  dialoguePhase = "queued"
	DialogueTurnRunning dialoguePhase = "running"
	turnOrphan          dialoguePhase = "orphan"
	turnEnded           dialoguePhase = "ended"
)

// outputCardKind is the type tag of an output card. The web client also maps historical Chinese labels.
//
//grasp:enum
type outputCardKind string

const (
	cardKindStructured outputCardKind = "structured"
	cardKindCustom     outputCardKind = "custom"
	cardKindMarkdown   outputCardKind = "markdown"
	cardKindFailed     outputCardKind = "failed"
)

// outputCardStatus records whether an output card resolved successfully.
//
//grasp:enum
type outputCardStatus string

const (
	cardStatusOK     outputCardStatus = "ok"
	cardStatusFailed outputCardStatus = "failed"
)

// sessionKind distinguishes a post-run review from a clarify session for queue and cancellation policies.
//
//grasp:enum
type sessionKind string

const (
	sessionKindReview  sessionKind = "review"
	sessionKindClarify sessionKind = "clarify"
	sessionKindUnset   sessionKind = ""
)

// ArtifactEditReason explains why a run artifact cannot be edited.
//
//grasp:enum
type ArtifactEditReason string

const (
	ArtifactEditReasonRunning     ArtifactEditReason = "run_running"
	ArtifactEditReasonEnded       ArtifactEditReason = "run_ended"
	ArtifactEditReasonSessionBusy ArtifactEditReason = "session_busy"
)

// dialogueDeliveryMode selects a full dialogue snapshot or a sealed tail update.
//
//grasp:enum
type dialogueDeliveryMode string

const (
	dialogueDeliveryModeFull dialogueDeliveryMode = "full"
	dialogueDeliveryModeTail dialogueDeliveryMode = "tail"
)

// outputSourceKind identifies how an output template refers to its source.
//
//grasp:enum
type outputSourceKind string

const (
	outputSourceKindNode     outputSourceKind = "node"
	outputSourceKindArtifact outputSourceKind = "artifact"
	outputSourceKindUnknown  outputSourceKind = "unknown"
)

// guardFunction identifies callable functions in a workflow guard expression.
//
//grasp:enum
type guardFunction string

const (
	guardFunctionExists   guardFunction = "exists"
	guardFunctionArtifact guardFunction = "artifact"
	guardFunctionJSON     guardFunction = "json"
)

// guardKeyword identifies a boolean or default in the workflow guard grammar.
//
//grasp:enum
type guardKeyword string

const (
	guardKeywordTrue    guardKeyword = "true"
	guardKeywordFalse   guardKeyword = "false"
	guardKeywordDefault guardKeyword = "default"
)

// guardReferencePart identifies reserved path components in a guard reference.
//
//grasp:enum
type guardReferencePart string

const (
	guardReferencePartVars    guardReferencePart = "vars"
	guardReferencePartNodes   guardReferencePart = "nodes"
	guardReferencePartOutputs guardReferencePart = "outputs"
)

// guardCertaintyValue distinguishes true, false, and undecidable guard evaluations.
//
//grasp:enum
type guardCertaintyValue string

const (
	guardCertaintyValuePass    guardCertaintyValue = "pass"
	guardCertaintyValueFail    guardCertaintyValue = "fail"
	guardCertaintyValueUnknown guardCertaintyValue = "unknown"
)

// annotationArtifactStatus describes whether a saved annotation payload contains marks.
//
//grasp:enum
type annotationArtifactStatus string

const (
	annotationArtifactStatusCleared annotationArtifactStatus = "cleared"
)

// annotationScreenshotState describes screenshot availability on an annotation pin.
//
//grasp:enum
type annotationScreenshotState string

const (
	annotationScreenshotStatePresent annotationScreenshotState = "present"
	annotationScreenshotStateMissing annotationScreenshotState = "MISSING"
)

// externalGateFormField identifies fields supplied with a standard external gate action.
//
//grasp:enum
type externalGateFormField string

const (
	externalGateFormFieldComment externalGateFormField = "comment"
)
