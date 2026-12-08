package models

// NodeType is Node.Type. The node registry defines how each type executes.
//
//grasp:enum
type NodeType string

const (
	NodeTypeInput     NodeType = "input"
	NodeTypeOutput    NodeType = "output"
	NodeTypeSetVar    NodeType = "set_var"
	NodeTypeBranch    NodeType = "branch"
	NodeTypeAgent     NodeType = "agent"
	NodeTypeHumanGate NodeType = "human_gate"
)

// VariableType identifies the declared value type on a workflow or workspace variable.
//
//grasp:enum
type VariableType string

const (
	VariableTypeUnset     VariableType = ""
	VariableTypeString    VariableType = "string"
	VariableTypeParagraph VariableType = "paragraph"
	VariableTypeNumber    VariableType = "number"
	VariableTypeBool      VariableType = "bool"
	VariableTypeSelect    VariableType = "select"
)
