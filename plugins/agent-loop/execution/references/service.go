// Package references resolves conversation scopes, pins references
// for queued turns and renders them through the installed reference sources.
package references

import (
	"context"

	"github.com/cocofhu/grasp/kernel/i18n"
	conversationapi "github.com/cocofhu/grasp/plugins/conversation/records/api"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/chatref"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/turn"
)

type records interface {
	Require(id, user string) (*conversationapi.Session, error)
	ReadReferenceInstructions(targetID, anchorID string) ([]turn.Instruction, bool)
}

type projectAccess interface {
	ExecutionOwner(context.Context, string, string) (string, error)
}

// Summary renders the saved user instructions pinned to a particular reference.
type Summary func(i18n.Tag, []turn.Instruction, int, string) string

// Service needs read access to owned conversations.
// It cannot start a sandbox, enqueue a turn or change a conversation.
type Service struct {
	records
	projects      projectAccess
	sessionAccess func(string, string) (*conversationapi.Session, error)
	sources       chatref.ReferenceService
	summary       Summary
}

// SetSessionAccess connects both picker entry points before startup.
func (s *Service) SetSessionAccess(access func(string, string) (*conversationapi.Session, error), projects projectAccess) {
	s.projects = projects
	s.sessionAccess = access
}

func New(rows records, summary Summary) *Service {
	return &Service{records: rows, summary: summary, sources: chatref.Unavailable()}
}
