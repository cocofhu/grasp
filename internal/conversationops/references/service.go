// Package references resolves conversation and launch scopes, pins references
// for queued turns and renders them through the installed reference sources.
package references

import (
	"sync"

	"github.com/cocofhu/grasp/internal/conversationwire"

	hostingapi "github.com/cocofhu/grasp/internal/codehosting/api"
	"github.com/cocofhu/grasp/internal/lang"
	conversationapi "github.com/cocofhu/grasp/plugins/conversation/records/api"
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

// TokenLookup resolves a token for repositories already in the authorized scope.
type TokenLookup func([]reporef.SessionRepo, string, string) string

// Summary renders the saved user instructions pinned to a particular reference.
type Summary func(lang.Tag, []turn.Instruction, int, string) string

// Service needs read access to owned conversations and repository metadata.
// It cannot start a sandbox, enqueue a turn or change a conversation.
type Service struct {
	records      records
	repositories repositories
	token        TokenLookup
	sources      conversationwire.ReferenceService
	summary      Summary
	mu           sync.Mutex
	github       hostingapi.GitHubReferences
}

// New starts with no installed sources. The composition root provides the
// source registry after it has registered the history and GitHub capabilities.
func New(rows records, repos repositories, token TokenLookup, summary Summary) *Service {
	return &Service{records: rows, repositories: repos, token: token, summary: summary, sources: conversationwire.BindReferences(nil)}
}
