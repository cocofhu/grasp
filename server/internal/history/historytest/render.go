// Package historytest exposes the rendering surfaces used by the existing Solo golden tests.
package historytest

import (
	"context"

	"github.com/cocofhu/grasp/internal/history/internal/app"
	"github.com/cocofhu/grasp/internal/lang"
	"github.com/cocofhu/grasp/internal/mcp"
	refapi "github.com/cocofhu/grasp/internal/reference/api"
	"github.com/cocofhu/grasp/internal/solo"
)

const MaxAttachmentBytes = app.MaxHistoryAttachmentBytes

func RenderSummary(l lang.Tag, title string, instructions []solo.Instruction) string {
	return app.RenderContextBrief(l, title, instructions, app.OwnHistoryTool)
}

func ArtifactRevision(l lang.Tag, ref refapi.Reference) (int, error) {
	return app.ArtifactReferenceRevision(l, ref)
}

func RenderSteers(l lang.Tag, steers []string, budget int) string {
	return app.RenderSteers(l, steers, budget)
}

func RenderInstructions(l lang.Tag, rows []solo.Instruction, budget int) string {
	return app.RenderUserInstructions(l, rows, budget, app.OwnHistoryTool)
}

func ReadArtifactReference(s *app.ConversationHistoryService, l lang.Tag, ref refapi.Reference) (mcp.ConversationHistoryPage, error) {
	return s.ReadArtifactReference(context.Background(), l, ref)
}
