// Package historytest exposes the rendering surfaces used by the existing Solo golden tests.
package historytest

import (
	"github.com/cocofhu/grasp/internal/history/internal/app"
	"github.com/cocofhu/grasp/internal/lang"
	soloturn "github.com/cocofhu/grasp/internal/solo/api/turn"

	refapi "github.com/cocofhu/grasp/internal/reference/api"
)

const MaxAttachmentBytes = app.MaxHistoryAttachmentBytes

func RenderSummary(l lang.Tag, title string, instructions []soloturn.Instruction) string {
	return app.RenderContextBrief(l, title, instructions, app.OwnHistoryTool)
}

func ArtifactRevision(l lang.Tag, ref refapi.Reference) (int, error) {
	return app.ArtifactReferenceRevision(l, ref)
}

func RenderSteers(l lang.Tag, steers []string, budget int) string {
	return app.RenderSteers(l, steers, budget)
}

func RenderInstructions(l lang.Tag, rows []soloturn.Instruction, budget int) string {
	return app.RenderUserInstructions(l, rows, budget, app.OwnHistoryTool)
}
