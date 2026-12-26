package api

import (
	"maps"

	"github.com/cocofhu/grasp/plugins/conversation/api/historyargs"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/chatref"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/message"
)

type Attached = chatref.Attached
type ReferenceHintError = chatref.ReferenceHintError

// ParseReferencePage passes only the page arguments to the conversation parser.
// The reference provider validates ref separately and retains the original invocation.
func ParseReferencePage(args map[string]any) (message.ConversationHistoryRequest, error) {
	page := maps.Clone(args)
	delete(page, "ref")
	return historyargs.Parse(page)
}
