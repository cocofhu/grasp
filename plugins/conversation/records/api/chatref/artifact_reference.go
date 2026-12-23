package chatref

import (
	"errors"
	"strconv"

	"github.com/cocofhu/grasp/internal/lang"
	"github.com/cocofhu/grasp/internal/prompts"
	conversationmsg "github.com/cocofhu/grasp/plugins/conversation/messages"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/attachments"
)

// ArtifactRevision returns the revision an attached artifact reference pinned.
func ArtifactRevision(l lang.Tag, ref Reference) (int, error) {
	revision, err := strconv.Atoi(ref.Anchor)
	if ref.Kind != ReferenceKindArtifact || ref.Target == "" || ref.UserID == "" || err != nil || revision < 1 {
		return 0, errors.New(prompts.Text(l, conversationmsg.ReferenceArtifactInvalid, nil))
	}
	return revision, nil
}

// InlinesArtifactExcerpt reports whether reading a reference to an artifact
// of this kind includes the start of the file.
func InlinesArtifactExcerpt(kind string) bool {
	switch attachments.ArtifactKind(kind) {
	case attachments.ArtifactKindText, attachments.ArtifactKindMarkdown, attachments.ArtifactKindJSON, attachments.ArtifactKindYAML, attachments.ArtifactKindHTML:
		return true
	} //exhaustive:ignore Only these text formats supply an inline excerpt.
	return false
}
