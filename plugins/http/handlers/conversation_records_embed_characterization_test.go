package handlers_test

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/cocofhu/grasp/plugins/agent/catalog/api/clicatalog"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/attachments"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/chatref"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/message"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/sessionstate"
	conversationschema "github.com/cocofhu/grasp/plugins/conversation/records/schema"
	embedapi "github.com/cocofhu/grasp/plugins/page-harness/embed/api"
	"github.com/cocofhu/grasp/plugins/sandbox/gateway/sandboxtest"
	"github.com/cocofhu/grasp/plugins/sandbox/records/api/sandboxstate"
	sandboxschema "github.com/cocofhu/grasp/plugins/sandbox/records/schema"
	"github.com/cocofhu/grasp/plugins/storage/blob"
	"github.com/cocofhu/grasp/plugins/usage/api/tokens"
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
		Status: sandboxstate.SandboxStatusRunning, CreatedAt: now, UpdatedAt: now,
	}
	seedM4HTTPRows(t, hn, sb)
	seedM4HTTPRows(t, hn, &conversationschema.Conversation{
		ID: sessionID, UserID: "admin", SandboxID: sb.ID, AgentName: "saved-agent", ProjectID: project, SpaceID: "root",
		Status: sessionstate.Running, Title: "Embedded",
		CreatedAt: now, UpdatedAt: now,
	})
	seedM4HTTPRows(t, hn, &conversationschema.ConversationMessage{
		ID: "saved-user", SessionID: sessionID, Role: message.ConversationMessageRoleUser,
		Content: "Original prompt", CreatedAt: now,
	}, &conversationschema.ConversationMessage{
		ID: "saved-reply", SessionID: sessionID, TurnID: "saved-user",
		Role: message.ConversationMessageRoleAssistant, Status: message.ConversationMessageStatusOK,
		Content: "Original reply", CreatedAt: now.Add(time.Second), DurationMs: 45,
		Images:      []blob.PromptImage{{Ref: ref.String(), MimeType: "text/plain", Name: "notes.txt", SizeBytes: 16}},
		Files:       []attachments.ArtifactAttachment{{ArtifactID: "saved-file", Revision: 2, Name: "note.txt", Kind: attachments.ArtifactKindText, SizeBytes: 5}},
		Annotations: []message.ReactAnnotation{{Quote: "section", TagName: "H2", Note: "Keep"}},
		References: []chatref.Reference{{
			ID: "saved-ref", Kind: chatref.ReferenceKindConversation, Target: "other-session", Title: "Pinned",
			Anchor: "other-reply", Messages: 3, Access: chatref.ReferenceAccessOK, CreatedAt: now,
		}},
		Questions:    []message.ReactQuestion{{ID: "follow-up", Prompt: "Proceed?", Options: []message.ReactOption{{ID: "yes", Label: "Yes", Recommended: true}}}},
		Forms:        []message.ReactForm{{Title: "Details", Fields: []message.ReactFormField{{Name: "remarks", Label: "Remarks", Required: true}}}},
		Events:       []json.RawMessage{json.RawMessage([]byte("{\"kind\":\"provider_extension\",\"output\":{\"saved\":true}}"))},
		Usage:        &tokens.TokenUsage{InputTokens: 4, OutputTokens: 3, CacheReadTokens: 2},
		UsageByModel: tokens.TokenUsageByModel{"test-model": {InputTokens: 4, Source: tokens.TokenUsageSourceBridge, Filled: true}},
		Execution: &message.ChatExecution{
			AgentName: "saved-agent", Backend: clicatalog.BackendCursor, ModelID: "test-model",
			ConfigurationID: "saved-configuration", StartedAt: now,
		},
	})
	path := "/embed-api/conversations/" + sessionID
	const msgPath = "/messages/saved-reply/blobs/"
	blobPath := path + msgPath + strings.TrimPrefix(ref.String(), "blob:")
	if !embedSelected() {
		for _, route := range []string{path, path + "/messages", blobPath} {
			assertEmbedRouteAbsent(t, hn.doEmbed(http.MethodGet, route, nil, nil), route)
		}
		return
	}
	ticket, _, err := hn.drawer.IssueTicket(context.Background(), embedapi.EmbedClaims{
		Kind: embedapi.EmbedConversation, SessionID: sessionID, Username: "admin", GraspOrigin: "http://" + publicHost,
	})
	if err != nil {
		t.Fatal(err)
	}
	token, ok := redeem(t, hn, ticket)["token"].(string)
	if !ok || token == "" {
		t.Fatal("missing embed token")
	}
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
