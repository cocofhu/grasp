package structured

// WorkKind classifies a work item in clarified requirement artifacts.
//
//grasp:enum
type WorkKind string

const (
	WorkKindBug     WorkKind = "bug"
	WorkKindFeature WorkKind = "feature"
	WorkKindOther   WorkKind = "other"
	WorkKindUnset   WorkKind = ""
)

// TestResultStatus records the canonical result of a structured test case.
//
//grasp:enum
type TestResultStatus string

const (
	TestResultStatusPassed  TestResultStatus = "passed"
	TestResultStatusSkipped TestResultStatus = "skipped"
	TestResultStatusFailed  TestResultStatus = "failed"
)

// testResultStatusAlias identifies historical aliases accepted by test result normalization.
//
//grasp:enum
type testResultStatusAlias string

const (
	testResultStatusAliasPass    testResultStatusAlias = "pass"
	testResultStatusAliasOk      testResultStatusAlias = "ok"
	testResultStatusAliasSuccess testResultStatusAlias = "success"
	testResultStatusAliasSkip    testResultStatusAlias = "skip"
)

// reviewDecision identifies the decision reported by a structured review.
//
//grasp:enum
type reviewDecision string

const (
	reviewDecisionApprove             reviewDecision = "approve"
	reviewDecisionApproveWithComments reviewDecision = "approve_with_comments"
	reviewDecisionRequestChanges      reviewDecision = "request_changes"
	reviewDecisionReject              reviewDecision = "reject"
)

// findingSeverity is the severity of a structured review finding.
//
//grasp:enum
type findingSeverity string

const (
	findingSeverityCritical findingSeverity = "critical"
	findingSeverityHigh     findingSeverity = "high"
	findingSeverityMedium   findingSeverity = "medium"
	findingSeverityLow      findingSeverity = "low"
)

// preflightProofSource identifies how an Agent established a preflight result.
//
//grasp:enum
type preflightProofSource string

const (
	preflightProofSourceSandboxProbe preflightProofSource = "sandbox_probe"
	preflightProofSourceUserAttested preflightProofSource = "user_attested"
	preflightProofSourceMixed        preflightProofSource = "mixed"
)

// preflightInteraction identifies the interaction requested by a preflight prompt.
//
//grasp:enum
type preflightInteraction string

const (
	preflightInteractionForm   preflightInteraction = "form"
	preflightInteractionChoice preflightInteraction = "choice"
	preflightInteractionChat   preflightInteraction = "chat"
)

// rootCauseDiagramKind identifies a supported diagram category for a root cause.
//
//grasp:enum
type rootCauseDiagramKind string

const (
	rootCauseDiagramKindFlowchart rootCauseDiagramKind = "flowchart"
	rootCauseDiagramKindSequence  rootCauseDiagramKind = "sequence"
	rootCauseDiagramKindActivity  rootCauseDiagramKind = "activity"
	rootCauseDiagramKindChart     rootCauseDiagramKind = "chart"
	rootCauseDiagramKindOther     rootCauseDiagramKind = "other"
)
