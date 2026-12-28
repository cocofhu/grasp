package agentloop

import (
	"context"
	"errors"
	"testing"

	"github.com/cocofhu/grasp/internal/databasetest"
	sessionapp "github.com/cocofhu/grasp/plugins/agent-loop/execution/session"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/sessionstate"
	conversation "github.com/cocofhu/grasp/plugins/conversation/records/api/storage"
	conversationschema "github.com/cocofhu/grasp/plugins/conversation/records/schema"
	sandboxrecords "github.com/cocofhu/grasp/plugins/sandbox/records/api/storage"
	sandboxschema "github.com/cocofhu/grasp/plugins/sandbox/records/schema"
)

func TestSessionAllocationRequiresAnActiveBinding(t *testing.T) {
	db := databasetest.TemporarySQLite(t)
	ctx := t.Context()
	var missing Project
	if missing.SessionAllocation() != nil {
		t.Fatal("exposed a lookup before opening the project")
	}
	var access error
	accessLookup := sessionapp.BindingLookup{ChatBinding: conversation.NewRecords(db).ChatBinding, Residents: sandboxrecords.NewRecords(db)}
	accessLookup.CheckMembership = func(_ context.Context, owner string) error {
		if owner != "owner" {
			t.Fatalf("unexpected owner %q", owner)
		}
		return access
	}
	svc := Project{access: accessLookup, sessions: &sessionapp.Service{}}
	project := "project"
	sb := sandboxschema.Sandbox{ProjectID: project, ProjectOwner: "owner", Name: "resident", Status: "running"}
	if err := db.Create(&sb).Error; err != nil {
		t.Fatal(err)
	}
	chat := conversationschema.Conversation{ID: "chat", ProjectID: project, UserID: "owner", SandboxID: sb.ID, Status: sessionstate.Running}
	if err := db.Create(&chat).Error; err != nil {
		t.Fatal(err)
	}
	lookup := svc.SessionAllocation()
	if _, resident := lookup(ctx, "other", ""); resident != nil {
		t.Fatal("allocated a missing chat")
	}
	if binding, resident := lookup(ctx, chat.ID, ""); resident == nil || binding.ID != chat.ID || resident.ID != sb.ID {
		t.Fatal("missing binding for active chat")
	}
	access = errors.New("account disabled")
	if _, resident := lookup(ctx, chat.ID, ""); resident != nil {
		t.Fatal("retained a binding after revocation")
	}
}
