package serverschema_test

import (
	"slices"
	"strings"
	"sync"
	"testing"

	"gorm.io/gorm/schema"

	"github.com/cocofhu/grasp/cmd/grasp/serverschema"
	"github.com/cocofhu/grasp/internal/databasetest"
	"github.com/cocofhu/grasp/internal/plugintest"
)

func TestTableRegistration(t *testing.T) {
	// Check every registration against the expected table set for this build.
	want := strings.Fields(`
    installation_profiles
    artifacts
    artifact_versions
    artifact_deliveries
    sandboxes
    sandbox_logs
    settings
    installations
    accounts
    sessions
    workspace_change_baselines
    workspace_change_snapshots
    workspace_change_contents
    workspace_change_garbages
    session_preview_ports
    preview_issues
    audit_events
    credentials
    credential_keys
    model_connections
    model_configurations
    embed_tickets
    embed_sessions
    notification_reads
    notification_baselines
    token_usage_events
    token_usage_reports
    repositories
    projects
    task_spaces
    conversations
    conversation_attachments
    conversation_creation_keys
    conversation_messages
    chat_capacities
    chat_executions
    chat_stream_frames
    chat_pending_turns
    chat_receipts
    chat_queue_edits
    user_ssh_keys
	`)
	cache := &sync.Map{}
	models := serverschema.Tables()
	want = slices.DeleteFunc(want, func(table string) bool {
		return !plugintest.Selected("artifact") && strings.HasPrefix(table, "artifact") || !plugintest.Selected("workspace-changes") && strings.HasPrefix(table, "workspace_change_")
	})
	if len(databasetest.Tables()) < len(models) {
		t.Fatal("product tables missing from the provider test fixture")
	}
	got := make([]string, 0, len(models))
	for _, model := range models {
		definition, err := schema.Parse(model, cache, schema.NamingStrategy{})
		if err != nil {
			t.Fatal(err)
		}
		got = append(got, definition.Table)
	}
	slices.Sort(want)
	slices.Sort(got)
	if !slices.Equal(got, want) {
		t.Fatalf("GORM registration = %v, want %v", got, want)
	}
}
