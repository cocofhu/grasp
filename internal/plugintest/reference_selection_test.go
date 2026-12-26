package plugintest

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/cocofhu/grasp/internal/databasetest"
	"github.com/cocofhu/grasp/plugins/agent-loop/execution/references"
	"github.com/cocofhu/grasp/plugins/agent-loop/history"
	hostingapi "github.com/cocofhu/grasp/plugins/code-hosting/api"
	"github.com/cocofhu/grasp/plugins/code-hosting/codehostingtest"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/chatref"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/message"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/sessionstate"
	conversation "github.com/cocofhu/grasp/plugins/conversation/records/api/storage"
	conversationschema "github.com/cocofhu/grasp/plugins/conversation/records/schema"
	sandboxapi "github.com/cocofhu/grasp/plugins/sandbox/records/api"
)

// The profile builder runs this after physically removing unselected packages.
func TestCompiledReferenceSources(t *testing.T) {
	db := databasetest.TemporarySQLite(t)
	row := conversationschema.Conversation{ID: "current", UserID: "owner", AgentName: "dev", SandboxID: 1, Status: sessionstate.Running}
	if err := db.Create(&row).Error; err != nil {
		t.Fatal(err)
	}
	records := conversation.NewRecords(db)
	reader := history.New(records, func(_ context.Context, id string) (sandboxapi.SessionBinding, bool) {
		return sandboxapi.SessionBinding{SessionID: row.ID, UserID: row.UserID, AgentName: row.AgentName, SandboxID: row.SandboxID}, id == row.ID
	})
	_, upstream := codehostingtest.NewGitHub(t)
	product := useReferences(t, db, capabilities{
		reads: reader, endpoint: hostingapi.GitHubEndpoint{BaseURL: upstream.URL, Client: upstream.Client()},
	}, references.New(records, history.ReferenceInstructions))
	search, reads := product.Searcher(), product.Reader()
	if !Selected("reference") {
		if search != nil || reads != nil {
			t.Fatal("reference handlers installed without the plugin")
		}
		return
	}
	ctx := t.Context()
	for lane, part := range map[chatref.SearchLane]string{
		chatref.SearchLaneArtifact: "artifact", chatref.SearchLaneConversation: "conversation",
		chatref.SearchLaneGitHub: "github", chatref.SearchLaneDiscussion: "github",
	} {
		_, err := search.SearchReferences(ctx, row.ID, row.UserID, chatref.ReferenceSearchQuery{Lane: lane})
		if (err == nil) != Selected("reference/"+part) {
			t.Fatalf("lane %q does not match selected sources: %v", lane, err)
		}
	}
	query := chatref.ReferenceSearchQuery{Lane: chatref.SearchLaneGitHub, Query: "acme/web#7"}
	scope := chatref.ReferenceScope{SessionID: row.ID, UserID: row.UserID}
	refs, err := product.References.Prepare(ctx, scope, []chatref.ReferenceInput{{Kind: string(chatref.ReferenceKindGitHubIssue), Target: query.Query}})
	if !Selected("reference/github") {
		if err == nil || len(refs) != 0 {
			t.Fatal("unselected GitHub source accepted a target")
		}
		return
	}
	if err != nil || len(refs) != 1 || refs[0].Kind != chatref.ReferenceKindGitHubPR {
		t.Fatalf("local PR resolution: %+v %v", refs, err)
	}
	result, err := search.SearchReferences(ctx, row.ID, row.UserID, query)
	items, ok := result.Items.([]hostingapi.GitHubItem)
	if err != nil || !ok || len(items) != 1 || items[0].Title != "Fix login" {
		t.Fatalf("local GitHub search: %+v %v", result, err)
	}
	saved := conversationschema.ConversationMessage{ID: "prompt", SessionID: row.ID, Role: message.ConversationMessageRoleUser, References: product.References.Pin(ctx, scope, refs)}
	if err := db.Create(&saved).Error; err != nil {
		t.Fatal(err)
	}
	read := func() error {
		_, err := reads.ReadAttached(ctx, row.ID, refs[0].ID, message.ConversationHistoryRequest{})
		return err
	}
	var hint *chatref.ReferenceHintError
	if err := read(); !errors.As(err, &hint) || !strings.Contains(hint.Hint, "gh pr view 7 -R acme/web") {
		t.Fatalf("attached GitHub read: %v", err)
	}
	if _, err := reads.AttachedFile(ctx, row.ID, refs[0].ID); err == nil {
		t.Fatal("GitHub handle resolved as a file")
	}
	if err := db.Model(&conversationschema.Conversation{}).Where("id = ?", row.ID).Update("user_id", "another").Error; err != nil {
		t.Fatal(err)
	}
	if _, err := search.SearchReferences(ctx, row.ID, row.UserID, query); err == nil {
		t.Fatal("revoked user could still query")
	}
	if err := read(); err == nil || errors.As(err, &hint) {
		t.Fatalf("revoked binding obtained reference: %v", err)
	}
}
