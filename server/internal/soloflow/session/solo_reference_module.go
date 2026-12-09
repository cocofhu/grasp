package session

import (
	"context"

	"github.com/cocofhu/grasp/internal/conversationwire"
	refapi "github.com/cocofhu/grasp/internal/reference/api"
)

func (s *SoloService) references() refapi.Module {
	if s.referenceSources != nil {
		return s.referenceSources
	}
	return refapi.Bind(nil, refapi.Bindings{})
}

// UseReferences sets the reference service shared with conversation history.
func (s *SoloService) UseReferences(m refapi.Module) { s.referenceSources = m }

// ReferenceBindings supplies the search, prepare, display and pin operations
// that Solo owns for Solo references.
func (s *SoloService) ReferenceBindings() refapi.Bindings {
	return refapi.Bindings{
		Solo: refapi.Actions{
			SearchPage: func(_ context.Context, scope refapi.Scope, q refapi.SearchQuery) (conversationwire.SearchResult, error) {
				return s.searchSoloReferences(scope, q)
			},
			PrepareReference: func(_ context.Context, scope refapi.Scope, in refapi.ReferenceInput) (conversationwire.Reference, error) {
				return s.prepareSoloReference(scope, in.Target)
			},
			DisplayReference: func(_ context.Context, req refapi.DisplayRequest) refapi.Display {
				return refapi.Display{Text: s.renderSoloReference(req.Language, req.Reference)}
			},
			PinReference: s.pinSoloReference,
		},
	}
}
