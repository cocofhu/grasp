package api

import (
	"github.com/cocofhu/grasp/internal/agentcapabilities"
	"github.com/cocofhu/grasp/internal/conversationwire"
	"github.com/cocofhu/grasp/internal/lang"
	"github.com/cocofhu/grasp/internal/repository"
)

// WorkflowOpen describes the frozen inputs for the run's resident session.
type WorkflowOpen struct {
	RunID, UserID, Title, AgentName string
	Language                        lang.Tag
	Repos                           []repository.SessionRepo
	ModelID, ConfigurationID        string
	ReasoningEffort, ServiceTier    string
}

// WorkflowInput belongs to one execution of a node. RequestID is stable
// across retries of the same logical submission.
type WorkflowInput struct {
	RunID, NodeID, RequestID string
	Instruction              string
	InstructionImages        []conversationwire.Image
	AllowCompletion          bool
	Capabilities             *agentcapabilities.AgentCapabilities
	Language                 lang.Tag
	StateRunID               uint
	Message                  conversationwire.Input
	Annotations              []conversationwire.Annotation
}
