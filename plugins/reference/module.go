package reference

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"strings"
	"time"

	"github.com/cocofhu/grasp/kernel/i18n"
	recordsapi "github.com/cocofhu/grasp/plugins/conversation/records/api"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/attachments"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/chatref"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/message"
	"github.com/cocofhu/grasp/plugins/reference/api"
)

const maxReferences = 5

type module struct {
	registry     api.Registry
	lookup       chatref.AttachmentLookup
	scopes       chatref.ReferenceScopes
	repositories Repositories
}

func newModule(sources []api.Contribution) (*module, error) {
	m := &module{}
	for _, item := range sources {
		if err := m.registry.Register(item.Kind, item.Entry); err != nil {
			return nil, err
		}
	}
	return m, nil
}

func (m *module) search(ctx context.Context, scope chatref.ReferenceScope, q chatref.ReferenceSearchQuery) (chatref.SearchResult, error) {
	source, ok := m.registry.Lane(q.Lane)
	if !ok {
		return chatref.SearchResult{}, api.UnsupportedLane(q)
	}
	return source.Search(ctx, scope, q)
}

func (m *module) Prepare(ctx context.Context, scope chatref.ReferenceScope, inputs []chatref.ReferenceInput) ([]chatref.Reference, error) {
	if len(inputs) == 0 {
		return nil, nil
	}
	seen := make(map[string]bool)
	out := make([]chatref.Reference, 0, len(inputs))
	for _, input := range inputs {
		input.Kind, input.Target = strings.TrimSpace(input.Kind), strings.TrimSpace(input.Target)
		kind := chatref.ReferenceKind(input.Kind)
		source, ok := m.registry.Lookup(kind)
		if !ok {
			return nil, api.UnsupportedKind(kind)
		}
		ref, err := source.Source.Prepare(ctx, scope, input)
		if err != nil {
			return nil, err
		}
		resolved, ok := m.registry.Lookup(ref.Kind)
		if !ok {
			return nil, api.UnsupportedKind(ref.Kind)
		}
		key := resolved.Key(ref)
		if seen[key] {
			continue
		}
		seen[key] = true
		if len(out) == maxReferences {
			return nil, api.TooManyReferences(maxReferences)
		}
		ref.ID, ref.CreatedAt = newID(), time.Now()
		out = append(out, ref)
	}
	return out, nil
}

func newID() string {
	var b [4]byte
	_, _ = rand.Read(b[:])
	return "ref-" + hex.EncodeToString(b[:])
}

func (m *module) Pin(ctx context.Context, scope chatref.ReferenceScope, refs []chatref.Reference) []chatref.Reference {
	if len(refs) == 0 {
		return nil
	}
	out := append([]chatref.Reference(nil), refs...)
	for i, ref := range out {
		if entry, ok := m.registry.Lookup(ref.Kind); ok {
			out[i] = entry.Source.Pin(ctx, scope, ref)
		}
	}
	return out
}

// Resolve the handle afresh even for subsequent pages and range requests.
func (m *module) attached(ctx context.Context, l i18n.Tag, sessionID, refID string) (chatref.Reference, api.Entry, error) {
	ref, err := m.lookup(ctx, l, sessionID, refID)
	if err != nil {
		return chatref.Reference{}, api.Entry{}, err
	}
	entry, ok := m.registry.Lookup(ref.Kind)
	if !ok {
		return chatref.Reference{}, api.Entry{}, recordsapi.ErrReferenceTargetNotFound
	}
	return ref, entry, nil
}

func (m *module) ReadAttached(ctx context.Context, sessionID, refID string, page message.ConversationHistoryRequest) (message.ConversationHistoryPage, error) {
	ref, entry, err := m.attached(ctx, page.Language, sessionID, refID)
	if err != nil {
		return message.ConversationHistoryPage{}, err
	}
	return entry.Source.Read(ctx, chatref.ReferenceReadRequest{SessionID: sessionID, Reference: ref, Page: page})
}

func (m *module) AttachedFile(ctx context.Context, sessionID, refID string) (attachments.FileRef, error) {
	ref, entry, err := m.attached(ctx, i18n.EN, sessionID, refID)
	if err != nil {
		return attachments.FileRef{}, err
	}
	if entry.File == nil {
		return attachments.FileRef{}, recordsapi.ErrReferenceTargetNotFound
	}
	return entry.File(ctx, ref)
}

func (m *module) Describe(ctx context.Context, req chatref.ReferenceDisplayRequest) chatref.ReferenceDisplay {
	entry, ok := m.registry.Lookup(req.Reference.Kind)
	if !ok {
		return chatref.ReferenceDisplay{}
	}
	return entry.Source.Describe(ctx, req)
}
