// Package previewbinding describes the resident selected for a preview.
package previewbinding

// Binding identifies the current resident without its launch configuration.
type Binding struct {
	ID        uint
	Name      string
	Profile   string
	SessionID string

	WorkDir string
	Token   string `json:"-"`
	Running bool
}
