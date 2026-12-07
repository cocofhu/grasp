package legacy

import "github.com/cocofhu/grasp/internal/models"

type Run = models.Run
type SoloSession = models.SoloSession
type SessionRepo = models.SessionRepo
type WorkspaceChangeKind = models.WorkspaceChangeKind

const (
	WorkspaceChangesSolo = models.WorkspaceChangesSolo
	WorkspaceChangesRun  = models.WorkspaceChangesRun
)
