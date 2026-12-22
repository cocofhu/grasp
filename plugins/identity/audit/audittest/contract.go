// Package audittest exercises the contracts used by audit callers.
package audittest

import (
	"testing"

	"github.com/cocofhu/grasp/plugins/identity/audit/api"
	"github.com/cocofhu/grasp/internal/models"
)

const (
	readArtifactID = "read_artifact"
)

// Service exposes the recording and read behaviors covered by the contract.
type Service interface {
	api.Recorder
	api.Reader
}

func CheckFacets(t *testing.T, s Service) {
	t.Helper()

	s.Record(api.Record{
		Actor:  api.Actor{Username: "alice"},
		Action: "session.start", ResourceType: "session", ResourceID: "session-1",
		SessionID: "session-1", Outcome: string(models.AuditOutcomeOK), Summary: "start",
	})
	s.Record(api.Record{
		Actor:  api.Actor{Username: "alice"},
		Action: "session.cancel", ResourceType: "session", ResourceID: "session-1",
		SessionID: "session-1", Outcome: string(models.AuditOutcomeOK), Summary: "cancel",
	})
	s.Record(api.Record{
		Actor:  api.Actor{Username: "bob"},
		Action: models.AuditActionMCPCall, ResourceType: "mcp", ResourceID: "tool.a",
		SessionID: "session-1", Outcome: string(models.AuditOutcomeOK), Summary: "mcp",
	})

	facets, err := s.ListFacets(api.Filter{})
	if err != nil {
		t.Fatal(err)
	}
	if len(facets.Sessions) != 1 || facets.Sessions[0].SessionID != "session-1" {
		t.Fatalf("sessions: %#v", facets.Sessions)
	}
	// Without sessionId scope, resources cover the whole window.
	if len(facets.Resources) != 2 {
		t.Fatalf("resources want 2 got %#v", facets.Resources)
	}

	scoped, err := s.ListFacets(api.Filter{SessionID: "session-1"})
	if err != nil {
		t.Fatal(err)
	}
	if len(scoped.Resources) != 2 {
		t.Fatalf("scoped resources: %#v", scoped.Resources)
	}
}

func CheckSessionFilter(t *testing.T, s Service) {
	t.Helper()

	s.Record(api.Record{
		Actor:  api.Actor{Username: "system", Unattributable: true},
		Action: "session.start", ResourceType: "session", ResourceID: "session-a",
		SessionID: "session-a", Outcome: string(models.AuditOutcomeOK), Summary: "start",
	})
	s.Record(api.Record{
		Actor:  api.Actor{Username: "system", Unattributable: true},
		Action: models.AuditActionMCPCall, ResourceType: "mcp", ResourceID: readArtifactID,
		SessionID: "session-a", Outcome: string(models.AuditOutcomeOK), Summary: "mcp read",
	})
	s.Record(api.Record{
		Actor:  api.Actor{Username: "system", Unattributable: true},
		Action: models.AuditActionMCPCall, ResourceType: "mcp", ResourceID: "other",
		SessionID: "session-b", Outcome: string(models.AuditOutcomeOK), Summary: "other session mcp",
	})
	// Installation-level MCP without sessionId must not appear under selected session.
	s.Record(api.Record{
		Actor:  api.Actor{Username: "system", Unattributable: true},
		Action: models.AuditActionMCPCall, ResourceType: "mcp", ResourceID: "list_artifacts",
		Outcome: string(models.AuditOutcomeOK), Summary: "workspace mcp",
	})

	items, total, err := s.ListPage(api.Filter{SessionID: "session-a", Page: 1, PageSize: 50})
	if err != nil {
		t.Fatal(err)
	}
	if total != 2 {
		t.Fatalf("session-a total=%d want 2 items=%#v", total, items)
	}
	var sawMCP bool
	for _, ev := range items {
		if ev.SessionID != "session-a" {
			t.Fatalf("leaked session %s", ev.SessionID)
		}
		if ev.Action == models.AuditActionMCPCall {
			sawMCP = true
			if models.CallerKind(ev.CallerKind) != models.CallerKindSystem {
				t.Fatalf("callerKind: %s", ev.CallerKind)
			}
		}
	}
	if !sawMCP {
		t.Fatal("expected mcp.call in session-a list")
	}

	stats, err := s.CountStats(api.Filter{SessionID: "session-a"})
	if err != nil {
		t.Fatal(err)
	}
	if stats.Total != 2 || stats.MCP != 1 {
		t.Fatalf("stats=%#v", stats)
	}

	narrowed, nTotal, err := s.ListPage(api.Filter{
		SessionID: "session-a", Resource: "mcp/" + readArtifactID, Page: 1, PageSize: 20,
	})
	if err != nil {
		t.Fatal(err)
	}
	if nTotal != 1 || len(narrowed) != 1 || narrowed[0].ResourceID != readArtifactID {
		t.Fatalf("resource narrow: total=%d %#v", nTotal, narrowed)
	}
}
