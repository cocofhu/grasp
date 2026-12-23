// Package tool defines the tool declarations, invocation scope and callbacks offered to an Agent.
package tool

import (
	"context"

	"github.com/cocofhu/grasp/internal/lang"
)

type Group uint8

const (
	Base Group = iota
	Files
	Conversation
)

// ProviderName is the ID of the owning build plugin.
type ProviderName string

// ToolName identifies an entry. Incoming protocol names can be unregistered.
type ToolName string

type Invocation struct {
	SessionID string
	Token     string
	Arguments map[string]any
}

type Handler func(ctx context.Context, call Invocation) (text string, isError bool)

type Metadata func(lang.Tag) map[string]any

type Tool struct {
	// OmitBody replaces a successful payload with its type and byte count in audit records.
	OmitBody string
	Name     ToolName
	Group    Group
	Metadata Metadata
	Call     Handler
}

// Describe builds the protocol declaration for a listed tool.
func (t Tool) Describe(l lang.Tag) map[string]any {
	if t.Metadata == nil {
		return nil
	}
	metadata := t.Metadata(l)
	metadata["name"] = string(t.Name)
	return metadata
}

func Bind(call func(sessionID, token string, args map[string]any) (string, bool)) Handler {
	return func(_ context.Context, invocation Invocation) (string, bool) {
		return call(invocation.SessionID, invocation.Token, invocation.Arguments)
	}
}

func BindNamed(call func(sessionID, token, name string, args map[string]any) (string, bool), name ToolName) Handler {
	return func(_ context.Context, invocation Invocation) (string, bool) {
		return call(invocation.SessionID, invocation.Token, string(name), invocation.Arguments)
	}
}
