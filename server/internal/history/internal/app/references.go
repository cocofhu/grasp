package app

import (
	"context"

	"github.com/cocofhu/grasp/internal/mcp"
	refapi "github.com/cocofhu/grasp/internal/reference/api"
)

func (s *ConversationHistoryService) references() refapi.Module {
	if s.referenceSources != nil {
		return s.referenceSources
	}
	return refapi.Bind(nil, refapi.Bindings{})
}

// UseReferences sets the reference service shared with Solo.
func (s *ConversationHistoryService) UseReferences(m refapi.Module) { s.referenceSources = m }

// ReferenceBindings supplies the read operation that conversation history owns
// for each reference kind.
func (s *ConversationHistoryService) ReferenceBindings() refapi.Bindings {
	github := refapi.Actions{
		ReadPage: func(_ context.Context, req refapi.ReadRequest) (refapi.HistoryPage, error) {
			return emptyReferencePage(), &mcp.ReferenceHintError{Hint: refapi.GitHubHint(req.Page.Language, req.Reference)}
		},
	}
	return refapi.Bindings{
		Solo:       refapi.Actions{ReadPage: s.readAttachedSolo},
		Issue:      github,
		Pull:       github,
		Discussion: github,
		Artifact: refapi.Actions{ReadPage: func(ctx context.Context, req refapi.ReadRequest) (refapi.HistoryPage, error) {
			return s.ReadArtifactReference(ctx, req.Page.Language, req.Reference)
		}},
	}
}
