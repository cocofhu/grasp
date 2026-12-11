package expression

// guardFunction identifies callable functions in a workflow guard expression.
//
//grasp:enum
type guardFunction string

const (
	guardFunctionExists   guardFunction = "exists"
	guardFunctionArtifact guardFunction = "artifact"
	guardFunctionJSON     guardFunction = "json"
)

// Keyword identifies a boolean or default in the workflow guard grammar.
//
//grasp:enum
type Keyword string

const (
	KeywordTrue    Keyword = "true"
	KeywordFalse   Keyword = "false"
	KeywordDefault Keyword = "default"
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
