// Package tool defines the tool declarations, invocation scope and callbacks offered to an Agent.
package tool

import (
	"context"
	"io"

	"github.com/cocofhu/grasp/kernel/i18n"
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
	Token     string `json:"-"`
	// Restricted scopes have their own grants and no conversation worker.
	Restricted bool
	// HasTool checks companion permissions in the same invocation scope.
	HasTool   func(string) bool `json:"-"`
	Arguments map[string]any
	// Download and Body are available only for transfers on the Runner listener.
	Download func(io.Reader, int64) error `json:"-"`
	Body     io.Reader                    `json:"-"`
	Size     int64                        `json:"-"`
}

// Invocation carries a private bearer and can include sensitive arguments.
func (Invocation) String() string   { return "[redacted]" }
func (Invocation) GoString() string { return "[redacted]" }

type Handler func(ctx context.Context, call Invocation) (text string, isError bool)

type Metadata func(i18n.Tag) map[string]any

type Tool struct {
	// OmitBody replaces a successful payload with its type and byte count in audit records.
	OmitBody string
	Name     ToolName
	Group    Group
	Metadata Metadata
	Call     Handler
}

// Describe builds the protocol declaration for a listed tool.
func (t Tool) Describe(l i18n.Tag) map[string]any {
	if t.Metadata == nil {
		return nil
	}
	metadata := t.Metadata(l)
	metadata["name"] = string(t.Name)
	return metadata
}
