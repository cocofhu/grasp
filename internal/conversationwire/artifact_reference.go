package conversationwire

import (
	"errors"
	"strconv"

	"github.com/cocofhu/grasp/internal/lang"
	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/prompts"
)

// ArtifactRevision returns the revision an attached artifact reference pinned.
func ArtifactRevision(l lang.Tag, ref Reference) (int, error) {
	revision, err := strconv.Atoi(ref.Anchor)
	if ref.Kind != models.ReferenceKindArtifact || ref.Target == "" || ref.UserID == "" || err != nil || revision < 1 {
		return 0, errors.New(prompts.Text(l, prompts.ReferenceArtifactInvalid, nil))
	}
	return revision, nil
}

// InlinesArtifactExcerpt reports whether reading a reference to an artifact
// of this kind includes the start of the file.
func InlinesArtifactExcerpt(kind string) bool {
	switch models.ArtifactKind(kind) {
	case models.ArtifactKindText, models.ArtifactKindMarkdown, models.ArtifactKindJSON, models.ArtifactKindYAML, models.ArtifactKindHTML:
		return true
	} //exhaustive:ignore Only these text formats supply an inline excerpt.
	return false
}
