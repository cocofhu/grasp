package api

import (
	"github.com/cocofhu/grasp/plugins/conversation/records/api/attachments"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/chatref"
	"github.com/cocofhu/grasp/plugins/projects/workspaces/api/changes/capture"
)

// Bindings are resolved once all optional feature services exist.
type Bindings struct {
	Artifacts  *attachments.Capabilities `optional:"true"`
	Changes    *capture.Hooks            `optional:"true"`
	References chatref.ReferenceService  `optional:"true"`
}
