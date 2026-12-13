package main

import (
	"testing"

	auditapi "github.com/cocofhu/grasp/internal/audit/api"
	"github.com/cocofhu/grasp/internal/models"
	sandboxrecord "github.com/cocofhu/grasp/internal/sandbox/record"
	"github.com/cocofhu/grasp/internal/sshgateway"
)

type sshAuditEvents []auditapi.Record

func (events *sshAuditEvents) Record(record auditapi.Record) { *events = append(*events, record) }

func TestWorkflowSSHRecordsTheAccountAndRun(t *testing.T) {
	var events sshAuditEvents
	row := sandboxrecord.Resident{ID: 17, Purpose: models.SandboxPurposeSolo, RunID: "run-a", ThreadID: "session-a"}
	run := models.Run{ID: row.RunID, SessionID: row.ThreadID, ExecutionVersion: models.RunExecutionSession}
	connected := workflowSSHAudit(func(id uint) (*sandboxrecord.Resident, error) {
		if id != row.ID {
			t.Fatalf("looked up sandbox %d, want %d", id, row.ID)
		}
		return &row, nil
	}, func(id string) (models.Run, bool) { return run, id == run.ID }, &events)

	for i, username := range []string{"owner", "administrator"} {
		connected(sshgateway.Identity{Username: username, Fingerprint: "unused-fingerprint"}, row.ID)
		if len(events) != i+1 {
			t.Fatalf("expected one SSH audit event for %s, got %+v", username, events)
		}
		got := events[i]
		if got.Actor.Username != username || got.RunID != run.ID || got.Action != models.AuditActionRunSSH || got.ResourceID != "17" || got.Outcome != string(models.AuditOutcomeOK) {
			t.Fatalf("SSH connection recorded as %+v", got)
		}
	}
	row.RunID = "solo-personal"
	connected(sshgateway.Identity{Username: "owner"}, row.ID)
	row.RunID, row.ThreadID = run.ID, "different-session"
	connected(sshgateway.Identity{Username: "owner"}, row.ID)
	if len(events) != 2 {
		t.Fatalf("recorded connections outside the workflow session: %+v", events)
	}
}
