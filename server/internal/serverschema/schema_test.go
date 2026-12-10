package serverschema_test

import (
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/cocofhu/grasp/internal/serverschema"
	"gorm.io/gorm/schema"
)

func TestTableRegistrationOrder(t *testing.T) {
	// The schema snapshots compare sorted catalogs. This checks the order that
	// startup passes to GORM when individual modules register their tables.
	want := strings.Fields(`
    workspaces
    workflow_defs
    workflow_versions
    runs
    state_runs
    run_variables
    artifacts
    artifact_versions
    artifact_deliveries
    gates
    react_conversations
    run_references
    sandboxes
    sandbox_logs
    settings
    installations
    accounts
    sessions
    workflow_api_keys
    workspace_change_baselines
    workspace_change_snapshots
    workspace_change_contents
    workspace_change_garbages
    run_preview_ports
    preview_issues
    audit_events
    credentials
    model_connections
    model_configurations
    gate_share_links
    gate_share_visitor_conversations
    gate_share_nonces
    gate_share_preview_tickets
    embed_tickets
    embed_sessions
    notification_reads
    notification_baselines
    live_sessions
    token_usage_events
    token_usage_reports
    projects
    solo_sessions
    solo_messages
    chat_pending_turns
    workflow_turns
    user_ssh_keys
	`)
	cache := &sync.Map{}
	models := serverschema.Tables()
	got := make([]string, 0, len(models))
	for _, model := range models {
		definition, err := schema.Parse(model, cache, schema.NamingStrategy{})
		if err != nil {
			t.Fatal(err)
		}
		got = append(got, definition.Table)
	}
	if !slices.Equal(got, want) {
		t.Fatalf("GORM registration order = %v, want %v", got, want)
	}
}
