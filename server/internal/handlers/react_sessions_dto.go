package handlers

import (
	"github.com/cocofhu/grasp/internal/chatsession"
	"github.com/cocofhu/grasp/internal/engine"
	"github.com/cocofhu/grasp/internal/handlers/internal/ports"
	inboxhttpapi "github.com/cocofhu/grasp/internal/inbox/httpapi"

	"github.com/gin-gonic/gin"
)

func projectReviewSessionsDTO(out gin.H, eng ports.ReviewProjection, runID string) {
	sessions := reviewSessionsPayload(eng, runID)
	out["reviewSessionGeneration"] = sessions.ReviewSessionGeneration
	if sessions.ReactSessions != nil {
		out["reactSessions"] = sessions.ReactSessions
	}
	out["dialogueByNode"] = sessions.DialogueByNode
}

// Capture the generation floor before reading the map. A session created
// during collection may be absent from it and must still be accepted live.
func reviewSessionsPayload(eng ports.ReviewProjection, runID string) *inboxhttpapi.ReviewSessions {
	return &inboxhttpapi.ReviewSessions{
		ReviewSessionGeneration: chatsession.CurrentSessionGeneration(),
		ReactSessions:           reactSessionsDTO(eng.ReviewSessionsForRun(runID)),
		DialogueByNode:          eng.DialoguesForRun(runID),
	}
}

// reactSessionsDTO maps engine review/clarify session snapshots to the
// per-node gin.H used by runDetailDTO and clarify inbox-context (refresh-resume).
func reactSessionsDTO(snaps []engine.ReviewSessionSnapshot) gin.H {
	if len(snaps) == 0 {
		return nil
	}
	byNode := gin.H{}
	for _, s := range snaps {
		row := gin.H{
			"sessionGeneration": s.SessionGeneration, "revision": s.Revision,
			"kind": s.Kind, "waiting": s.Waiting, "busy": s.Busy,
			"items": s.Items, "activeItem": s.ActiveItem,
		}
		// Same keys as the live queue_state frame, including explicit false,
		// so a refresh does not treat a missing field as "bridge idle".
		if s.SandboxKnown {
			row["sandboxBusy"] = s.SandboxBusy
			row["sandboxDesynced"] = s.SandboxDesynced
			row["sandboxSteerable"] = s.SandboxSteerable
			if s.SandboxWaiting != 0 {
				row["sandboxWaiting"] = s.SandboxWaiting
			}
			if s.SandboxRunningOpID != "" {
				row["sandboxRunningOpId"] = s.SandboxRunningOpID
			}
		} else if s.SandboxSteerPending {
			row["sandboxSteerPending"] = true
		}
		byNode[s.NodeID] = row
	}
	return byNode
}
