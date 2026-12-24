package references

import (
	"context"

	"github.com/cocofhu/grasp/plugins/conversation/records/api/chatref"
)

// SearchScopedReferences lists @ candidates in the sender's workspace and
// the scope's GitHub repositories.
func (s *Service) SearchScopedReferences(ctx context.Context, scope chatref.ReferenceScope, q chatref.ReferenceSearchQuery) (chatref.SearchResult, error) {
	return s.sources.Search(ctx, scope, q)
}
