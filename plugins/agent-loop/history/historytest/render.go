// Package historytest exposes the rendering surfaces used by the existing Conversation golden tests.
package historytest

import (
	"github.com/cocofhu/grasp/kernel/i18n"
	"github.com/cocofhu/grasp/plugins/agent-loop/history/internal/app"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/chatref"
	conversationturn "github.com/cocofhu/grasp/plugins/conversation/records/api/turn"
)

const MaxAttachmentBytes = app.MaxHistoryAttachmentBytes

func RenderSummary(l i18n.Tag, title string, instructions []conversationturn.Instruction) string {
	return app.RenderContextBrief(l, title, instructions, app.OwnHistoryTool)
}

func ArtifactRevision(l i18n.Tag, ref chatref.Reference) (int, error) {
	return app.ArtifactReferenceRevision(l, ref)
}

func RenderSteers(l i18n.Tag, steers []string, budget int) string {
	return app.RenderSteers(l, steers, budget)
}

func RenderInstructions(l i18n.Tag, rows []conversationturn.Instruction, budget int) string {
	return app.RenderUserInstructions(l, rows, budget, app.OwnHistoryTool)
}
