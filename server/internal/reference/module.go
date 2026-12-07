package reference

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/cocofhu/grasp/internal/apperr"
	"github.com/cocofhu/grasp/internal/conversationwire"
	"github.com/cocofhu/grasp/internal/reference/api"
	"github.com/cocofhu/grasp/internal/reference/source/artifact"
	"github.com/cocofhu/grasp/internal/reference/source/githubdiscussion"
	"github.com/cocofhu/grasp/internal/reference/source/githubissue"
	"github.com/cocofhu/grasp/internal/reference/source/githubpr"
	"github.com/cocofhu/grasp/internal/reference/source/solo"
)

const maxReferences = 5

type Bindings struct {
	Solo       api.Actions
	Issue      api.Actions
	Pull       api.Actions
	Discussion api.Actions
	Artifact   api.Actions
}

type Module struct {
	registry api.Registry
}

func New(bindings Bindings) *Module {
	m := &Module{}
	m.registry.Register(conversationwire.SoloReference, solo.New(bindings.Solo))
	m.registry.Register(conversationwire.IssueReference, githubissue.New(bindings.Issue))
	m.registry.Register(conversationwire.PullReference, githubpr.New(bindings.Pull))
	m.registry.Register(conversationwire.DiscussionReference, githubdiscussion.New(bindings.Discussion))
	m.registry.Register(conversationwire.ArtifactReference, artifact.New(bindings.Artifact))
	return m
}

func (m *Module) Search(ctx context.Context, scope api.Scope, q api.SearchQuery) (conversationwire.SearchResult, error) {
	source, ok := m.registry.Lane(q.Lane)
	if !ok {
		return conversationwire.SearchResult{}, apperr.New(http.StatusBadRequest, apperr.ReferenceLaneInvalid,
			fmt.Sprintf("unsupported reference search lane %q", q.Lane), map[string]any{"lane": string(q.Lane)})
	}
	return source.Search(ctx, scope, q)
}

func (m *Module) Prepare(ctx context.Context, scope api.Scope, inputs []api.ReferenceInput) ([]conversationwire.Reference, error) {
	if len(inputs) == 0 {
		return nil, nil
	}
	seen := make(map[string]bool)
	out := make([]conversationwire.Reference, 0, len(inputs))
	for _, input := range inputs {
		input.Kind, input.Target = strings.TrimSpace(input.Kind), strings.TrimSpace(input.Target)
		kind := conversationwire.ReferenceKind(input.Kind)
		source, ok := m.registry.Lookup(kind)
		if !ok {
			return nil, apperr.New(http.StatusBadRequest, apperr.ReferenceKindInvalid,
				fmt.Sprintf("unsupported reference kind %q", kind), map[string]any{"kind": kind})
		}
		ref, err := source.Source.Prepare(ctx, scope, input)
		if err != nil {
			return nil, err
		}
		key := api.ScopedKey(ref)
		if resolved, ok := m.registry.Lookup(ref.Kind); ok {
			key = resolved.Key(ref)
		}
		if seen[key] {
			continue
		}
		seen[key] = true
		if len(out) == maxReferences {
			return nil, apperr.New(http.StatusBadRequest, apperr.ReferenceLimit,
				fmt.Sprintf("a message can include at most %d references", maxReferences), map[string]any{"limit": maxReferences})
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

func (m *Module) Pin(ctx context.Context, scope api.Scope, refs []conversationwire.Reference) []conversationwire.Reference {
	if len(refs) == 0 {
		return nil
	}
	out := append([]conversationwire.Reference(nil), refs...)
	for i, ref := range out {
		if entry, ok := m.registry.Lookup(ref.Kind); ok {
			out[i] = entry.Source.Pin(ctx, scope, ref)
		}
	}
	return out
}

func (m *Module) Read(ctx context.Context, req api.ReadRequest) (conversationwire.ConversationHistoryPage, error) {
	return m.existingReferenceSource(req.Reference.Kind).Read(ctx, req)
}

func (m *Module) Describe(ctx context.Context, req api.DisplayRequest) api.Display {
	return m.existingReferenceSource(req.Reference.Kind).Describe(ctx, req)
}

func (m *Module) existingReferenceSource(kind conversationwire.ReferenceKind) api.Source {
	if entry, ok := m.registry.Lookup(kind); ok {
		return entry.Source
	}
	// Older attached references with an unrecognized kind use the issue hint.
	fallback, _ := m.registry.Lookup(conversationwire.IssueReference)
	return fallback.Source
}
