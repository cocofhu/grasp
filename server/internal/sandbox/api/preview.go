package api

import "github.com/cocofhu/grasp/internal/lang"

// PreviewBinding describes the sandbox currently selected for a preview.
type PreviewBinding struct {
	ID       uint
	Name     string
	Profile  string
	RunID    string
	NodeID   string
	ThreadID string
	Token    string `json:"-"`
	Running  bool
	Solo     bool
}

// PreviewRecords resolves current preview bindings and updates the Solo pin.
type PreviewRecords interface {
	RunNode(runID, nodeID string) (PreviewBinding, error)
	SoloNode(runID, nodeID string) (PreviewBinding, lang.Tag, bool)
	OwnedSolo(runID, user string) (PreviewBinding, bool)
	PinSoloArtifact(runID, nodeID, name string) error
}
