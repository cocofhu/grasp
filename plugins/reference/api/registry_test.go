package api

import (
	"testing"

	"github.com/cocofhu/grasp/plugins/conversation/records/api/chatref"
)

func TestRegisterValidatesSourceBeforePublishing(t *testing.T) {
	var r Registry
	var absent *Actions
	const kind = chatref.ReferenceKindConversation
	entry := Entry{Lane: LaneConversation, Key: ScopedKey}
	for _, src := range []Source{nil, absent} {
		entry.Source = src
		if err := r.Register(kind, entry); err == nil {
			t.Fatalf("accepted %T", src)
		}
		if _, found := r.Lane(entry.Lane); found || len(r.Kinds()) != 0 {
			t.Fatal("invalid source published")
		}
	}
	entry.Source = &Actions{}
	if err := r.Register(kind, entry); err != nil {
		t.Fatal(err)
	}
	if err := r.Register(kind, entry); err == nil {
		t.Fatal("duplicate accepted")
	}
	if got, ok := r.Lookup(kind); !ok || got.Source != entry.Source {
		t.Fatal("lost registered source")
	}
}
