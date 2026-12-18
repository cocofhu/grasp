// Package previewbinding describes the resident selected for a preview.
package previewbinding

// Binding identifies the current resident without its launch configuration.
type Binding struct {
	ID       uint
	Name     string
	Profile  string
	RunID    string
	NodeID   string
	ThreadID string
	WorkDir  string
	Token    string `json:"-"`
	Running  bool
	Solo     bool
}
