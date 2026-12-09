package handlers_test

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/cocofhu/grasp/internal/lifecycle/lifecycletest"

	"github.com/cocofhu/grasp/internal/workflow/workflowtest"

	"github.com/cocofhu/grasp/internal/credential/credentialtest"
	"github.com/cocofhu/grasp/internal/modelconfig"
	"github.com/cocofhu/grasp/internal/models"
)

func TestM4WorkflowImportHTTPContract(t *testing.T) {
	hn := newHarness(t)
	contract := newM4HTTPContract(t, hn)
	const url = "/api/workflows/import"
	contract.request("schema_unsupported", http.MethodPost, url, map[string]any{"schemaVersion": 100}, 400)
	contract.request("schema_argument_missing", http.MethodPost, url, map[string]any{"schemaVersion": models.ExportSchemaVersion}, 400)
	contract.request("invalid_json_shape", http.MethodPost, url, "old scalar body", 400)
	var count int64
	if err := hn.db.Model(&workflowtest.Definition{}).Count(&count).Error; err != nil || count != 0 {
		t.Fatalf("rejected import wrote a workflow: %d, %v", count, err)
	}
	before := time.Now()
	body := contract.request("import_draft", http.MethodPost, url, map[string]any{
		"schemaVersion": models.ExportSchemaVersion,
		"name":          "Contract import",
		"description":   "Existing portable workflow format",
		"needsRepo":     true,
		"graph": map[string]any{
			"language": "en",
			"nodes":    []map[string]any{{"id": "start", "type": "input", "label": "Start"}, {"id": "end", "type": "output", "label": "End"}},
			"edges":    []map[string]any{{"id": "edge", "source": "start", "target": "end"}},
		},
	}, 200)
	after := time.Now()
	obj := body.(map[string]any)
	id, ok := obj["id"].(string)
	if !ok || !strings.HasPrefix(id, "wf-") {
		t.Fatalf("import ID = %v", obj["id"])
	}
	var row workflowtest.Definition
	if err := hn.db.First(&row, "id = ?", id).Error; err != nil {
		t.Fatal(err)
	}
	m4HTTPRequestTime(t, body, "updatedAt", row.UpdatedAt, before, after)
	obj["id"] = "<persisted-workflow-id>"
	contract.assertGolden("workflow_import_m4_contract.json")
}

func TestM4CredentialPlatformHTTPContract(t *testing.T) {
	setSecretsKey(t)
	hn := newHarness(t)
	hn.h.Credentials = lifecycletest.NewCredentialService(hn.db, modelconfig.DeleteConnectionsForCredential)
	contract := newM4HTTPContract(t, hn)
	const url = "/api/workspace/credentials"
	const fixtureSecret = "synthetic-stage3-fixture-value"
	contract.request("empty_list", http.MethodGet, url, nil, 200)
	contract.request("case_sensitive_tool_rejection", http.MethodPost, url,
		map[string]any{"purpose": "tool_auth", "toolId": "Cursor", "name": "Case rejection", "value": fixtureSecret}, 400)
	contract.request("wrong_secret_kind", http.MethodPost, url,
		map[string]any{"purpose": "tool_auth", "toolId": "cursor", "secretKind": "ssh_private_key", "name": "Type rejection", "value": fixtureSecret}, 400)
	var count int64
	if err := hn.db.Model(&credentialtest.Record{}).Count(&count).Error; err != nil || count != 0 {
		t.Fatalf("rejected credential wrote a row: %d, %v", count, err)
	}
	before := time.Now()
	body := contract.request("create_default_tool_secret", http.MethodPost, url,
		map[string]any{"purpose": "tool_auth", "toolId": " cursor ", "name": "Contract tool", "value": fixtureSecret}, 200)
	after := time.Now()
	obj := body.(map[string]any)
	id, ok := obj["id"].(string)
	if !ok || id == "" {
		t.Fatalf("credential ID = %v", obj["id"])
	}
	var stored credentialtest.Record
	if err := hn.db.First(&stored, "id = ?", id).Error; err != nil {
		t.Fatal(err)
	}
	m4HTTPRequestTime(t, body, "createdAt", stored.CreatedAt, before, after)
	m4HTTPRequestTime(t, body, "updatedAt", stored.UpdatedAt, before, after)
	obj["id"] = "<persisted-credential-id>"
	firstRevision := stored.SecretRevision
	firstCipher := stored.ValueEnc

	contract.request("edit_missing", http.MethodPatch, url+"/missing", map[string]any{"name": "Missing"}, 404)
	for _, change := range []struct{ method, name, snapshot string }{
		{http.MethodPut, "Renamed Tool", "put_keeps_secret"},
		{http.MethodPatch, "Patched Tool", "patch_keeps_secret"},
	} {
		before = time.Now()
		body = contract.request(change.snapshot, change.method, url+"/"+id, map[string]any{"name": change.name}, 200)
		after = time.Now()
		if err := hn.db.First(&stored, "id = ?", id).Error; err != nil {
			t.Fatal(err)
		}
		if stored.ValueEnc != firstCipher || stored.SecretRevision != firstRevision {
			t.Fatal("metadata edit changed the stored secret")
		}
		obj = body.(map[string]any)
		if obj["id"] != id {
			t.Fatalf("edit ID changed: %v", obj["id"])
		}
		obj["id"] = "<persisted-credential-id>"
		if obj["createdAt"] != stored.CreatedAt.Format(time.RFC3339Nano) {
			t.Fatalf("edit changed the creation time: %v", obj["createdAt"])
		}
		obj["createdAt"] = "<persisted-request-time>"
		// The existing update response uses its edit timestamp while GORM can
		// assign a separate timestamp to the row. Both belong to this request.
		raw, ok := obj["updatedAt"].(string)
		rendered, parseErr := time.Parse(time.RFC3339Nano, raw)
		if !ok || parseErr != nil || rendered.Before(before) || rendered.After(after) ||
			stored.UpdatedAt.Before(rendered) || stored.UpdatedAt.After(after) {
			t.Fatalf("edit time = %v, persisted %s, request [%s, %s]", obj["updatedAt"], stored.UpdatedAt, before, after)
		}
		obj["updatedAt"] = "<request-time>"
	}
	listed := contract.request("list_configured", http.MethodGet, url, nil, 200).(map[string]any)
	items := listed["items"].([]any)
	if len(items) != 1 {
		t.Fatalf("listed %d credentials, want the single current fixture", len(items))
	}
	obj = items[0].(map[string]any)
	if obj["id"] != id || obj["name"] != stored.Name || obj["createdAt"] != stored.CreatedAt.Format(time.RFC3339Nano) {
		t.Fatalf("credential list does not describe the stored row: %v", obj)
	}
	obj["id"], obj["createdAt"] = "<persisted-credential-id>", "<persisted-request-time>"
	m4HTTPRequestTime(t, obj, "updatedAt", stored.UpdatedAt, before, after)
	for name, snapshot := range contract.responses {
		raw, err := json.Marshal(snapshot)
		if err != nil || strings.Contains(string(raw), fixtureSecret) {
			t.Fatalf("credential contract %s leaks a synthetic value or failed to encode", name)
		}
	}
	contract.assertGolden("credential_platform_m4_contract.json")
}
