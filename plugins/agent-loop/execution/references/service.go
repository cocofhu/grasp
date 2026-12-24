// Package references resolves conversation and launch scopes, pins references
// for queued turns and renders them through the installed reference sources.
package references

import (
	"github.com/cocofhu/grasp/kernel/i18n"
	conversationapi "github.com/cocofhu/grasp/plugins/conversation/records/api"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/chatref"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/turn"
	"github.com/cocofhu/grasp/plugins/projects/repositories/api/reporef"
)

type records interface {
	Require(id, user string) (*conversationapi.Session, error)
	ReadReferenceInstructions(targetID, anchorID string) ([]turn.Instruction, bool)
}

type repositories interface {
	Snapshot([]reporef.RepoChoice) ([]reporef.SessionRepo, error)
}

// Summary renders the saved user instructions pinned to a particular reference.
type Summary func(i18n.Tag, []turn.Instruction, int, string) string

// Service needs read access to owned conversations and repository metadata.
// It cannot start a sandbox, enqueue a turn or change a conversation.
type Service struct {
	records      records
	repositories repositories
	sources      chatref.ReferenceService
	summary      Summary
}

// New starts with no installed sources. The composition root provides the
// source registry after installing the selected parts.
func New(rows records, repos repositories, summary Summary) *Service {
	return &Service{records: rows, repositories: repos, summary: summary, sources: chatref.Unavailable()}
}
