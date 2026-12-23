package app

import (
	"github.com/cocofhu/grasp/kernel/i18n"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/chatref"
)

func ArtifactReferenceRevision(l i18n.Tag, ref chatref.Reference) (int, error) {
	return chatref.ArtifactRevision(l, ref)
}
