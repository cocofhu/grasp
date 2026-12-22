package handlers_test

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/cocofhu/grasp/internal/clicatalog"
	"github.com/cocofhu/grasp/internal/models"
	conversationschema "github.com/cocofhu/grasp/plugins/conversation/records/schema"
	shareapi "github.com/cocofhu/grasp/plugins/identity/share/api"
	"github.com/cocofhu/grasp/plugins/sandbox/gateway/sandboxtest"
	sandboxschema "github.com/cocofhu/grasp/plugins/sandbox/records/schema"
	"github.com/cocofhu/grasp/plugins/storage/blob"
)

func TestM4ConversationRecordEmbedReads(t *testing.T) {
	hn := newHarness(t)

	hn.h.Preview = newPreviewFixture(hn.db, hn.mgr)
	hn.h.Blobs = blob.NewMemory()
	ref, err := hn.h.Blobs.Put(context.Background(), strings.NewReader("saved attachment"), blob.Meta{MimeType: "text/plain", Name: "notes.txt"})
	if err != nil {
		t.Fatal(err)
	}
	const sessionID = "record-embed-session"
	project := "record-embed-project"
	now := time.Date(2025, time.January, 2, 10, 0, 0, 0, time.UTC)
	sb := &sandboxschema.Sandbox{
		Name: sandboxtest.LocalID("record-embed-box"), ProjectID: project, ProjectOwner: "admin",
		Status: models.SandboxStatusRunning, CreatedAt: now, UpdatedAt: now,
	}
	seedM4HTTPRows(t, hn, sb)
	seedM4HTTPRows(t, hn, &conversationschema.Conversation{
		ID: sessionID, UserID: "admin", SandboxID: sb.ID, AgentName: "saved-agent", ProjectID: project, SpaceID: "root",
		Status: models.ConversationStatusRunning, Title: "Embedded", AgentLanguage: "en",
		CreatedAt: now, UpdatedAt: now,
	})
	seedM4HTTPRows(t, hn, &conversationschema.ConversationMessage{
		ID: "saved-user", SessionID: sessionID, Role: models.ConversationMessageRoleUser,
		Content: "Original prompt", CreatedAt: now,
	}, &conversationschema.ConversationMessage{
		ID: "saved-reply", SessionID: sessionID, TurnID: "saved-user",
		Role: models.ConversationMessageRoleAssistant, Status: models.ConversationMessageStatusOK,
		Content: "Original reply", CreatedAt: now.Add(time.Second), DurationMs: 45,
		Images:      []models.PromptImage{{Ref: ref.String(), MimeType: "text/plain", Name: "notes.txt", SizeBytes: 16}},
		Files:       []models.ArtifactAttachment{{ArtifactID: "saved-file", Revision: 2, Name: "note.txt", Kind: models.ArtifactKindText, SizeBytes: 5}},
		Annotations: []models.ReactAnnotation{{Quote: "section", TagName: "H2", Note: "Keep"}},
		References: []models.MessageReference{{
			ID: "saved-ref", Kind: models.ReferenceKindConversation, Target: "other-session", Title: "Pinned",
			Anchor: "other-reply", Messages: 3, Access: models.ReferenceAccessOK, CreatedAt: now,
		}},
		Questions:    []models.ReactQuestion{{ID: "follow-up", Prompt: "Proceed?", Options: []models.ReactOption{{ID: "yes", Label: "Yes", Recommended: true}}}},
		Forms:        []models.ReactForm{{Title: "Details", Fields: []models.ReactFormField{{Name: "remarks", Label: "Remarks", Required: true}}}},
		Events:       []json.RawMessage{json.RawMessage([]byte("{\"kind\":\"provider_extension\",\"output\":{\"saved\":true}}"))},
		Usage:        &models.TokenUsage{InputTokens: 4, OutputTokens: 3, CacheReadTokens: 2},
		UsageByModel: models.TokenUsageByModel{"test-model": {InputTokens: 4, Source: models.TokenUsageSourceBridge, Filled: true}},
		Execution: &models.ChatExecution{
			AgentName: "saved-agent", Backend: clicatalog.BackendCursor, ModelID: "test-model",
			ConfigurationID: "saved-configuration", StartedAt: now,
		},
	})
	ticket, _, err := hn.h.Embed.IssueTicket(context.Background(), shareapi.EmbedClaims{
		Kind: shareapi.EmbedConversation, SessionID: sessionID, Username: "admin", GraspOrigin: "http://" + publicHost,
	})
	if err != nil {
		t.Fatal(err)
	}
	token, ok := redeem(t, hn, ticket)["token"].(string)
	if !ok || token == "" {
		t.Fatal("missing embed token")
	}
	path := "/embed-api/conversations/" + sessionID
	embed := newM4HTTPContract(t, hn)
	headers := bearerHeader(token)
	embed.record("session_owner", hn.doEmbed(http.MethodGet, path, nil, headers), http.StatusOK)
	embed.record("session_wrong_session", hn.doEmbed(http.MethodGet, "/embed-api/conversations/another", nil, headers), http.StatusUnauthorized)
	for name, suffix := range map[string]string{"messages_default": "/messages", "messages_page": "/messages?limit=2"} {
		page := embed.record(name, hn.doEmbed(http.MethodGet, path+suffix, nil, headers), http.StatusOK)
		fields, ok := page.(map[string]any)
		if !ok {
			t.Fatalf("embedded message page = %#v", page)
		}
		normalizeConversationEmbedAttachment(t, fields["messages"], ref.String())
	}
	embed.record("messages_invalid_limit", hn.doEmbed(http.MethodGet, path+"/messages?limit=x", nil, headers), http.StatusBadRequest)
	const msgPath = "/messages/saved-reply/blobs/"
	blobPath := path + msgPath + strings.TrimPrefix(ref.String(), "blob:")
	embed.record("blob_unknown", hn.doEmbed(http.MethodGet, path+msgPath+"unknown", nil, headers), http.StatusNotFound)
	embed.record("blob_unauthorized", hn.doEmbed(http.MethodGet, blobPath, nil, nil), http.StatusUnauthorized)

	for _, tc := range []struct {
		name, requestRange, text, responseRange string
		status                                  int
	}{
		{"full", "", "saved attachment", "", http.StatusOK},
		{"seek", "bytes=6-15", "attachment", "bytes 6-15/16", http.StatusPartialContent},
	} {
		t.Run(tc.name, func(t *testing.T) {
			header := bearerHeader(token)
			if tc.requestRange != "" {
				header["Range"] = tc.requestRange
			}
			response := hn.doEmbed(http.MethodGet, blobPath, nil, header)
			if response.Code != tc.status || response.Body.String() != tc.text ||
				response.Header().Get("Content-Range") != tc.responseRange ||
				response.Header().Get("Cache-Control") != "no-store" ||
				response.Header().Get("Content-Type") != "text/plain" ||
				response.Header().Get("X-Content-Type-Options") != "nosniff" ||
				response.Header().Get("Content-Security-Policy") != "sandbox; default-src 'none'" ||
				response.Header().Get("Content-Disposition") != "inline; filename=notes.txt" {
				t.Fatalf("embedded attachment = %d, %s, %q", response.Code, response.Header(), response.Body.String())
			}
		})
	}
	embed.assertGolden("conversation_m4_records_embed_contract.json")
}

func normalizeConversationEmbedAttachment(t *testing.T, body any, reference string) {
	t.Helper()
	rows, ok := body.([]any)
	if !ok || len(rows) != 2 {
		t.Fatalf("saved messages = %#v", body)
	}
	reply, ok := rows[1].(map[string]any)
	if !ok {
		t.Fatalf("saved reply = %#v", rows[1])
	}
	images, ok := reply["images"].([]any)
	if !ok || len(images) != 1 {
		t.Fatalf("saved attachments = %#v", reply["images"])
	}
	image, ok := images[0].(map[string]any)
	if !ok || image["ref"] != reference {
		t.Fatalf("saved attachment = %#v, want reference %q", images[0], reference)
	}
	image["ref"] = "blob:<stored-id>"
}
