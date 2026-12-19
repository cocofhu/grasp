package api

import (
	"github.com/cocofhu/grasp/internal/lang"
	"github.com/cocofhu/grasp/internal/sandbox/api/previewbinding"
)

// PreviewBinding describes the sandbox currently selected for a preview.
type PreviewBinding = previewbinding.Binding

// PreviewRecords resolves current preview bindings and updates the Solo pin.
type PreviewRecords interface {
	Session(sessionID string) (PreviewBinding, lang.Tag, bool)
	OwnedSolo(sessionID, user string) (PreviewBinding, bool)
	PinSoloArtifact(sessionID, name string) error
}
