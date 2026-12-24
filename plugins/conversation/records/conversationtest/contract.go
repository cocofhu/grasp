package conversationtest

import (
	"errors"
	"net/http"
	"slices"
	"testing"
	"time"

	apperr "github.com/cocofhu/grasp/kernel/errors"
	conversationcodes "github.com/cocofhu/grasp/plugins/conversation/api/errcodes"
	"github.com/cocofhu/grasp/plugins/conversation/records/api"
	sessionavatar "github.com/cocofhu/grasp/plugins/conversation/records/api/avatar"
	"github.com/cocofhu/grasp/plugins/projects/repositories/api/reporef"
)

// RunContract checks each case against a fresh Conversation record store.
func RunContract(t *testing.T, open func(*testing.T, Seed) Records) {
	t.Helper()
	t.Run("session_writes_and_ownership", func(t *testing.T) {
		checkSession(t, open(t, Seed{}))
	})
	t.Run("owned_session_order", func(t *testing.T) {
		checkOwnedOrder(t, open)
	})
	t.Run("saved_message_order_and_cursor", func(t *testing.T) {
		checkHistory(t, open)
	})
}

func checkSession(t *testing.T, records Records) {
	t.Helper()
	const repoName = "Docs"
	row := api.SessionRecord{
		ID: "conversation-new", UserID: "alice", Title: "Original", Status: statusStarting,
		Repos: []reporef.SessionRepo{{RepositoryID: "docs", Name: repoName}},
	}
	if err := records.CreateSession(&row); err != nil {
		t.Fatal(err)
	}
	if row.CreatedAt.IsZero() || row.UpdatedAt.Before(row.CreatedAt) {
		t.Fatalf("CreateSession timestamps = %v, %v", row.CreatedAt, row.UpdatedAt)
	}
	avatar := row.Avatar
	if !avatar.Valid() {
		t.Fatalf("invalid initial avatar: %+v", avatar)
	}
	if err := records.CreateSession(&row); err == nil {
		t.Fatal("duplicate CreateSession succeeded")
	}
	if err := records.UpdatePresentation(t.Context(), row.ID, row.UserID, api.SessionPatch{Title: new("Renamed")}); err != nil {
		t.Fatal(err)
	}
	got, err := records.Require(" conversation-new ", "alice")
	if err != nil || got == nil {
		t.Fatalf("reload newly created session: %+v, %v", got, err)
	}
	if got.ID != row.ID || got.Avatar != avatar || got.Title != "Renamed" || got.UserID != row.UserID ||
		got.Status != row.Status || !got.CreatedAt.Equal(row.CreatedAt) || got.UpdatedAt.Before(row.UpdatedAt) {
		t.Fatalf("Require returned unexpected session %+v", got)
	}
	if len(got.Repos) != 1 || got.Repos[0].Name != repoName {
		t.Fatalf("Require returned unexpected repositories %v", got.Repos)
	}
	selected := sessionavatar.Icon{Shape: "bloom", Color: "violet"}
	if err := records.UpdatePresentation(t.Context(), row.ID, row.UserID, api.SessionPatch{Avatar: &selected}); err != nil {
		t.Fatal(err)
	}
	got.Repos[0].Name = "Changed locally"
	again, err := records.Require(row.ID, row.UserID)
	if err != nil || again == nil || again.Avatar != selected || again.Title != "Renamed" || len(again.Repos) != 1 || again.Repos[0].Name != repoName {
		t.Fatalf("reloading session after modifying the returned repositories: %+v, %v", again, err)
	}
	for _, id := range []string{row.ID, "missing"} {
		hidden, err := records.Require(id, "bob")
		if hidden != nil {
			t.Fatalf("other reader can see session %+v", hidden)
		}
		requireNotFound(t, err)
	}
}

func checkOwnedOrder(t *testing.T, open func(*testing.T, Seed) Records) {
	t.Helper()
	stamp := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	records := open(t, Seed{Sessions: []api.SessionRecord{
		{ID: "closed", UserID: "alice", Status: statusClosed, UpdatedAt: stamp.Add(3 * time.Minute)},
		{ID: "oldest", UserID: "alice", Status: statusRunning, UpdatedAt: stamp},
		{ID: "other", UserID: "bob", Status: statusRunning, UpdatedAt: stamp.Add(5 * time.Minute)},
		{ID: "closing", UserID: "alice", Status: statusClosing, UpdatedAt: stamp.Add(time.Minute)},
		{ID: "starting", UserID: "alice", Status: statusStarting, UpdatedAt: stamp.Add(2 * time.Minute)},
	}})
	for _, tc := range []struct {
		user   string
		active bool
		ids    []string
	}{
		{"alice", false, []string{"closed", "starting", "closing", "oldest"}},
		{"alice", true, []string{"starting", "closing", "oldest"}},
		{"bob", true, []string{"other"}},
		{"bob", false, []string{"other"}},
		{"unseen", false, []string{}},
	} {
		rows, err := records.ListOwned(tc.user, tc.active)
		got := make([]string, 0, len(rows))
		for _, row := range rows {
			got = append(got, row.ID)
		}
		if err != nil || !slices.Equal(got, tc.ids) {
			t.Errorf("ListOwned(%q, %t) = %v, %v; want %v", tc.user, tc.active, got, err, tc.ids)
		}
		if !tc.active {
			checkDetailVisibility(t, records, tc.user, got)
		}
	}
}

func checkDetailVisibility(t *testing.T, records Records, user string, listed []string) {
	t.Helper()
	for _, id := range []string{"closed", "oldest", "other", "closing", "starting"} {
		row, err := records.Require(id, user)
		if !slices.Contains(listed, id) {
			if row != nil {
				t.Fatalf("unlisted session %q visible to %q", id, user)
			}
			requireNotFound(t, err)
			continue
		}
		if err != nil || row == nil || row.ID != id || row.UserID != user {
			t.Fatalf("listed session %q for %q: %+v, %v", id, user, row, err)
		}
	}
}

func checkHistory(t *testing.T, open func(*testing.T, Seed) Records) {
	t.Helper()
	stamp := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	seed := Seed{
		Sessions: []api.SessionRecord{
			{ID: "mine", UserID: "alice"}, {ID: "empty", UserID: "alice"},
			{ID: "foreign", UserID: "bob"}, {ID: "tie", UserID: "alice"},
		},
		Messages: []api.Message{
			{ID: "01", SessionID: "mine", Role: roleUser, Content: "First question", CreatedAt: stamp},
			{ID: "02", SessionID: "mine", Role: roleAssistant, Content: "First answer", CreatedAt: stamp.Add(time.Second)},
			{ID: "03", SessionID: "mine", Role: roleUser, Content: "Follow-up", CreatedAt: stamp.Add(-2 * time.Second)},
			{ID: "04", SessionID: "mine", Role: roleAssistant, Content: "Follow-up answer", CreatedAt: stamp.Add(3 * time.Second)},
			{ID: "foreign-cursor", SessionID: "foreign", Role: roleUser, Content: "Private", CreatedAt: stamp},
			{ID: "tie-z", SessionID: "tie", Role: roleUser, Content: "Before", CreatedAt: stamp},
			{ID: "tie-b", SessionID: "tie", Role: roleAssistant, Content: "After", CreatedAt: stamp},
		},
	}
	records := open(t, seed)
	history, err := records.Messages("mine", "alice")
	if err != nil {
		t.Fatal(err)
	}
	requireMessages(t, history, seed.Messages[0], seed.Messages[1], seed.Messages[2], seed.Messages[3])

	rows, older, err := records.ReadMessagePage("mine", "alice", "", 3)
	if !older || err != nil {
		t.Fatalf("latest page older=%v error=%v", older, err)
	}
	requireMessages(t, rows, seed.Messages[2], seed.Messages[3])

	rows, older, err = records.ReadMessagePage("mine", "alice", "03", 2)
	if older || err != nil {
		t.Fatalf("previous page older=%v error=%v", older, err)
	}
	requireMessages(t, rows, seed.Messages[0], seed.Messages[1])

	rows, older, err = records.ReadMessagePage("tie", "alice", "tie-b", 2)
	if older || err != nil {
		t.Fatalf("same-time cursor older=%v error=%v", older, err)
	}
	requireMessages(t, rows, seed.Messages[5])

	for _, anchor := range []string{"unknown", "foreign-cursor"} {
		rows, older, err = records.ReadMessagePage("mine", "alice", anchor, 2)
		if rows == nil || len(rows) != 0 || older || err != nil {
			t.Fatalf("unknown anchor %q: rows=%v older=%v error=%v", anchor, rows, older, err)
		}
	}
	rows, older, err = records.ReadMessagePage("empty", "alice", "", 2)
	if rows == nil || len(rows) != 0 || older || err != nil {
		t.Fatalf("empty session: rows=%v older=%v error=%v", rows, older, err)
	}
	history, err = records.Messages("foreign", "alice")
	if history != nil {
		t.Fatalf("foreign session returned %v", history)
	}
	requireNotFound(t, err)
}

func requireMessages(t *testing.T, got []api.Message, want ...api.Message) {
	t.Helper()
	if len(got) != len(want) {
		t.Fatalf("history has %d messages, want %d: %+v", len(got), len(want), got)
	}
	for i, row := range got {
		expected := want[i]
		if row.ID != expected.ID || row.SessionID != expected.SessionID || row.Content != expected.Content ||
			row.Role != expected.Role || !row.CreatedAt.Equal(expected.CreatedAt) {
			t.Errorf("message %d = %+v, want %+v", i, row, expected)
		}
	}
}

func requireNotFound(t *testing.T, err error) {
	t.Helper()
	var coded *apperr.Error
	if !errors.As(err, &coded) || coded.Status != http.StatusNotFound || coded.Code != conversationcodes.SessionNotFound {
		t.Fatalf("want SessionNotFound, got %v", err)
	}
}
