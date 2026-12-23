package app

import (
	"github.com/cocofhu/grasp/internal/lang"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/chatref"
)

func ArtifactReferenceRevision(l lang.Tag, ref chatref.Reference) (int, error) {
	return chatref.ArtifactRevision(l, ref)
}
