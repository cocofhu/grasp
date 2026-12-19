package api

import (
	"context"

	"github.com/cocofhu/grasp/internal/lang"
	"github.com/cocofhu/grasp/internal/repository"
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
	Language                                                   lang.Tag
	Running                                                    bool
}

// ProjectSessions provides the read side of guest authorization and activity.
type ProjectSessions interface {
	ChatBinding(context.Context, string) (ChatBinding, error)
	VisitWorkspaces(context.Context, uint, string, string, func(spaceID, dir string, repos []repository.SessionRepo) error) error
	SandboxKeepAlive(uint) (int64, error)
}
