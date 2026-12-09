package app

import (
	"github.com/cocofhu/grasp/internal/conversationwire"
	"github.com/cocofhu/grasp/internal/lang"
	"github.com/cocofhu/grasp/internal/models"
)

func ArtifactReferenceRevision(l lang.Tag, ref models.MessageReference) (int, error) {
	return conversationwire.ArtifactRevision(l, ref)
}
