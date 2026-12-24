package references

import (
	"strings"

	"github.com/cocofhu/grasp/plugins/conversation/records/api/chatref"
	"github.com/cocofhu/grasp/plugins/projects/repositories/api/reporef"
)

// SessionReferenceScope is the reference scope of session id for its owner.
func (s *Service) SessionReferenceScope(id, user string) (chatref.ReferenceScope, error) {
	row, err := s.records.Require(id, user)
	if err != nil {
		return chatref.ReferenceScope{}, err
	}
	return newConversationReferenceScope(row.ID, row.UserID, row.AgentName, row.Repos), nil
}

// LaunchReferenceScope stands in for the session a launch will create: the
// picked repositories and the chosen agent.
func (s *Service) LaunchReferenceScope(user, agentName string, repositoryIDs []string) (chatref.ReferenceScope, error) {
	choices := make([]reporef.RepoChoice, 0, len(repositoryIDs))
	for _, id := range repositoryIDs {
		if id = strings.TrimSpace(id); id != "" {
			choices = append(choices, reporef.RepoChoice{RepositoryID: id})
		}
	}
	repos, err := s.repositories.Snapshot(choices)
	if err != nil {
		return chatref.ReferenceScope{}, err
	}
	return chatref.ReferenceScope{UserID: user, AgentName: strings.TrimSpace(agentName), Repos: repos}, nil
}
