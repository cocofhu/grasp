package expression

// templateFunction identifies callable functions in a workflow template expression.
//
//grasp:enum
type templateFunction string

const (
	templateFunctionExists   templateFunction = "exists"
	templateFunctionArtifact templateFunction = "artifact"
	templateFunctionJSON     templateFunction = "json"
)

// Keyword identifies a boolean in the workflow template grammar.
//
//grasp:enum
type Keyword string

const (
	KeywordTrue  Keyword = "true"
	KeywordFalse Keyword = "false"
)

// referencePart identifies reserved path components in a template reference.
//
//grasp:enum
type referencePart string

const (
	referencePartVars    referencePart = "vars"
	referencePartNodes   referencePart = "nodes"
	referencePartOutputs referencePart = "outputs"
)
