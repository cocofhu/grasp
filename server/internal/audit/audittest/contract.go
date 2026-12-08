// Package audittest exercises the contracts used by audit callers.
package audittest

import (
	"testing"

	"github.com/cocofhu/grasp/internal/audit/api"
	"github.com/cocofhu/grasp/internal/models"
)

const (
	researchNodeID = "research"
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
		Action: models.AuditActionRunStart, ResourceType: "run", ResourceID: "run-1",
		RunID: "run-1", Outcome: string(models.AuditOutcomeOK), Summary: "start",
	})
	s.Record(api.Record{
		Actor:  api.Actor{Username: "alice"},
		Action: models.AuditActionRunCancel, ResourceType: "run", ResourceID: "run-1",
		RunID: "run-1", Outcome: string(models.AuditOutcomeOK), Summary: "cancel",
	})
	s.Record(api.Record{
		Actor:  api.Actor{Username: "bob"},
		Action: models.AuditActionMCPCall, ResourceType: "mcp", ResourceID: "tool.a",
		RunID: "run-1", NodeID: researchNodeID, Outcome: string(models.AuditOutcomeOK), Summary: "mcp",
	})

	facets, err := s.ListFacets(api.Filter{})
	if err != nil {
		t.Fatal(err)
	}
	if len(facets.Runs) != 1 || facets.Runs[0].RunID != "run-1" {
		t.Fatalf("runs: %#v", facets.Runs)
	}
	// Without runId scope, resources cover the whole window.
	if len(facets.Resources) != 2 {
		t.Fatalf("resources want 2 got %#v", facets.Resources)
	}

	scoped, err := s.ListFacets(api.Filter{RunID: "run-1"})
	if err != nil {
		t.Fatal(err)
	}
	if len(scoped.Nodes) != 1 || scoped.Nodes[0].NodeID != researchNodeID {
		t.Fatalf("nodes: %#v", scoped.Nodes)
	}
	if len(scoped.Resources) != 2 {
		t.Fatalf("scoped resources: %#v", scoped.Resources)
	}
}

func CheckRunFilter(t *testing.T, s Service) {
	t.Helper()

	s.Record(api.Record{
		Actor:  api.Actor{Username: "system", Unattributable: true},
		Action: models.AuditActionRunStart, ResourceType: "run", ResourceID: "run-a",
		RunID: "run-a", Outcome: string(models.AuditOutcomeOK), Summary: "start",
	})
	s.Record(api.Record{
		Actor:  api.Actor{Username: "system", Unattributable: true},
		Action: models.AuditActionMCPCall, ResourceType: "mcp", ResourceID: readArtifactID,
		RunID: "run-a", NodeID: researchNodeID, Outcome: string(models.AuditOutcomeOK), Summary: "mcp read",
	})
	s.Record(api.Record{
		Actor:  api.Actor{Username: "system", Unattributable: true},
		Action: models.AuditActionMCPCall, ResourceType: "mcp", ResourceID: "other",
		RunID: "run-b", Outcome: string(models.AuditOutcomeOK), Summary: "other run mcp",
	})
	// Workspace-level MCP without runId must not appear under selected run.
	s.Record(api.Record{
		Actor:  api.Actor{Username: "system", Unattributable: true},
		Action: models.AuditActionMCPCall, ResourceType: "mcp", ResourceID: "list_artifacts",
		Outcome: string(models.AuditOutcomeOK), Summary: "workspace mcp",
	})

	items, total, err := s.ListPage(api.Filter{RunID: "run-a", Page: 1, PageSize: 50})
	if err != nil {
		t.Fatal(err)
	}
	if total != 2 {
		t.Fatalf("run-a total=%d want 2 items=%#v", total, items)
	}
	var sawMCP bool
	for _, ev := range items {
		if ev.RunID != "run-a" {
			t.Fatalf("leaked run %s", ev.RunID)
		}
		if ev.Action == models.AuditActionMCPCall {
			sawMCP = true
			if models.CallerKind(ev.CallerKind) != models.CallerKindSystem {
				t.Fatalf("callerKind: %s", ev.CallerKind)
			}
		}
	}
	if !sawMCP {
		t.Fatal("expected mcp.call in run-a list")
	}

	stats, err := s.CountStats(api.Filter{RunID: "run-a"})
	if err != nil {
		t.Fatal(err)
	}
	if stats.Total != 2 || stats.MCP != 1 {
		t.Fatalf("stats=%#v", stats)
	}

	narrowed, nTotal, err := s.ListPage(api.Filter{
		RunID: "run-a", Resource: "mcp/" + readArtifactID, Page: 1, PageSize: 20,
	})
	if err != nil {
		t.Fatal(err)
	}
	if nTotal != 1 || len(narrowed) != 1 || narrowed[0].ResourceID != readArtifactID {
		t.Fatalf("resource narrow: total=%d %#v", nTotal, narrowed)
	}
}
