package api

// PreviewBinding identifies the current resident without its launch configuration.
type PreviewBinding struct {
	ID        uint
	Name      string
	Profile   string
	SessionID string

	WorkDir string
	Token   string `json:"-"`
	Running bool
}
