package api

import (
	"context"

	"github.com/cocofhu/grasp/plugins/projects/repositories/api/reporef"
)

// ChatBinding is the conversation-specific input to a worker. Credentials and
// transcript data never travel with the project allocation itself.
type ChatBinding struct {
	ID, ProjectID, SpaceID, UserID, WorkDir, AgentName         string
	ChatID, ToolToken                                          string
	SandboxID                                                  uint
	ChatVersion                                                uint64
	Closing                                                    bool
	CurrentConfigurationID                                     string
	CurrentModelID, CurrentReasoningEffort, CurrentServiceTier string
	ContextResetPending                                        string
	Running                                                    bool
}

// ProjectSessions provides current guest bindings and prepares sessions for recovery.
type ProjectSessions interface {
	PrepareRestoredSessions(context.Context, uint) error
	ChatBinding(context.Context, string) (ChatBinding, error)
	VisitWorkspaces(context.Context, uint, string, string, func(spaceID, dir string, repos []reporef.SessionRepo) error) error
}
