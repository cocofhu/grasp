package app

import (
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
// for Solo references.
func (s *ConversationHistoryService) ReferenceBindings() refapi.Bindings {
	return refapi.Bindings{Solo: refapi.Actions{ReadPage: s.readAttachedSolo}}
}
