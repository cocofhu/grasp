// Package historytest exposes the rendering surfaces used by the existing Conversation golden tests.
package historytest

import (
	"github.com/cocofhu/grasp/internal/lang"
	"github.com/cocofhu/grasp/plugins/agent-loop/history/internal/app"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/chatref"
	conversationturn "github.com/cocofhu/grasp/plugins/conversation/records/api/turn"
)

const MaxAttachmentBytes = app.MaxHistoryAttachmentBytes

func RenderSummary(l lang.Tag, title string, instructions []conversationturn.Instruction) string {
	return app.RenderContextBrief(l, title, instructions, app.OwnHistoryTool)
}

func ArtifactRevision(l lang.Tag, ref chatref.Reference) (int, error) {
	return app.ArtifactReferenceRevision(l, ref)
}

func RenderSteers(l lang.Tag, steers []string, budget int) string {
	return app.RenderSteers(l, steers, budget)
}

func RenderInstructions(l lang.Tag, rows []conversationturn.Instruction, budget int) string {
	return app.RenderUserInstructions(l, rows, budget, app.OwnHistoryTool)
}
