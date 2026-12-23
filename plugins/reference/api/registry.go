package api

import (
	"fmt"
	"slices"
	"strings"

	"github.com/cocofhu/grasp/internal/conversationwire"
)

type Contribution struct {
	Kind  conversationwire.ReferenceKind
	Entry Entry
}

type Entry struct {
	Lane   conversationwire.SearchLane
	Source Source
	Key    func(conversationwire.Reference) string
}

// Registry retains registration order. A shared lane takes the search action
// of the first source registered for that lane.
type Registry struct {
	sources map[conversationwire.ReferenceKind]Entry
	lanes   map[conversationwire.SearchLane]Source
	order   []conversationwire.ReferenceKind
}

func (r *Registry) Register(kind conversationwire.ReferenceKind, entry Entry) error {
	if r.sources == nil {
		r.sources = make(map[conversationwire.ReferenceKind]Entry)
		r.lanes = make(map[conversationwire.SearchLane]Source)
	}
	var unsetLane conversationwire.SearchLane
	if _, duplicate := r.sources[kind]; duplicate || kind == conversationwire.UnsetReference || entry.Source == nil || entry.Key == nil || entry.Lane == unsetLane {
		return fmt.Errorf("invalid or duplicate reference source: %q", kind)
	}
	r.sources[kind] = entry
	r.order = append(r.order, kind)
	if _, found := r.lanes[entry.Lane]; !found {
		r.lanes[entry.Lane] = entry.Source
	}
	return nil
}

func (r *Registry) Lookup(kind conversationwire.ReferenceKind) (Entry, bool) {
	entry, ok := r.sources[kind]
	return entry, ok
}

func (r *Registry) Lane(lane conversationwire.SearchLane) (Source, bool) {
	source, ok := r.lanes[lane]
	return source, ok
}

func (r *Registry) Kinds() []conversationwire.ReferenceKind {
	return slices.Clone(r.order)
}

func ScopedKey(ref conversationwire.Reference) string {
	return string(ref.Kind) + "|" + ref.Target
}

func GitHubKey(ref conversationwire.Reference) string {
	return "github|" + strings.ToLower(ref.Target)
}

func DiscussionKey(ref conversationwire.Reference) string {
	return strings.ToLower(ScopedKey(ref))
}
