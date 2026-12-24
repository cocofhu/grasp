package artifact_test

import (
	"testing"
	"time"

	"gorm.io/gorm"

	"github.com/cocofhu/grasp/internal/databasetest"
	"github.com/cocofhu/grasp/plugins/artifact/artifacttest"
	artifactschema "github.com/cocofhu/grasp/plugins/artifact/schema"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/attachments"
	conversationschema "github.com/cocofhu/grasp/plugins/conversation/records/schema"
	config "github.com/cocofhu/grasp/plugins/storage/settings"
)

func TestArtifactAllPage(t *testing.T) {
	db := databasetest.TemporarySQLite(t)
	arts := artifacttest.New(t, db, 0).Store
	db.Create(&conversationschema.Conversation{ID: "r-art", UserID: "alice", Title: "Session Title"})
	id, err := arts.Save("r-art", "a.md", "markdown", "hi")
	if err != nil {
		t.Fatal(err)
	}
	page, total, pageErr := arts.AllPage(t.Context(), attachments.Filter{UserID: "alice"}, 1, 10)
	if pageErr != nil {
		t.Fatal(pageErr)
	}
	if total < 1 || len(page) < 1 {
		t.Fatalf("AllPage: total=%d n=%d", total, len(page))
	}
	for _, a := range page {
		if a.Content != "" {
			t.Fatalf("AllPage should omit Content, got %q for %s", a.Content, a.Name)
		}
		if a.Name == "" || a.SizeBytes == 0 {
			t.Fatalf("AllPage meta incomplete: %+v", a)
		}
		if a.SessionTitle != "Session Title" {
			t.Fatalf("AllPage session_title: got %q", a.SessionTitle)
		}
	}
	rec, ok, err := arts.GetByID(t.Context(), id)
	if err != nil {
		t.Fatal(err)
	}
	if !ok || rec.Content != "hi" {
		t.Fatalf("GetByID should include Content: %+v ok=%v", rec, ok)
	}
	if _, total, err = arts.AllPage(t.Context(), attachments.Filter{UserID: "alice", Q: "a_"}, 1, 10); err != nil || total != 0 {
		t.Fatalf("LIKE wildcard must be escaped, total=%d", total)
	}
	if _, total, err = arts.AllPage(t.Context(), attachments.Filter{UserID: "alice"}, 1, 10); err != nil || total != 1 {
		t.Fatalf("unfiltered page total=%d", total)
	}
}

func TestArtifactAllPageBySession(t *testing.T) {
	db := databasetest.TemporarySQLite(t)
	arts := artifacttest.New(t, db, 0).Store
	now := time.Now()

	// Three sessions for Alice; chat-new has two artifacts (newest latestAt).
	db.Create(&conversationschema.Conversation{ID: "chat-old", UserID: "alice", Title: "Old Session"})
	db.Create(&conversationschema.Conversation{ID: "chat-mid", UserID: "alice", Title: "Mid Session"})
	db.Create(&conversationschema.Conversation{ID: "chat-new", UserID: "alice", Title: "New Session"})
	db.Create(&conversationschema.Conversation{ID: "chat-other", UserID: "bob", Title: "Other session"})
	db.Create(&conversationschema.Conversation{ID: "chat-loose", UserID: "charlie", Title: "Loose"})

	db.Create(&artifactschema.Artifact{ID: "a-old", SessionID: "chat-old", Name: "old.md", CreatedAt: now.Add(-3 * time.Hour)})
	db.Create(&artifactschema.Artifact{ID: "a-mid", SessionID: "chat-mid", Name: "mid.md", CreatedAt: now.Add(-2 * time.Hour)})
	db.Create(&artifactschema.Artifact{ID: "a-new1", SessionID: "chat-new", Name: "plan.json", CreatedAt: now.Add(-time.Hour)})
	db.Create(&artifactschema.Artifact{ID: "a-new2", SessionID: "chat-new", Name: "research.json", CreatedAt: now})
	db.Create(&artifactschema.Artifact{ID: "a-other", SessionID: "chat-other", Name: "other.md", CreatedAt: now})
	db.Create(&artifactschema.Artifact{ID: "a-loose", SessionID: "chat-loose", Name: "loose.md", CreatedAt: now})

	// Page size 2 sessions: newest two are chat-new + chat-mid; total session count = 3 for Alice.
	page1, total, pageErr := arts.AllPageBySession(t.Context(), attachments.Filter{UserID: "alice"}, 1, 2)
	if pageErr != nil {
		t.Fatal(pageErr)
	}
	if total != 3 {
		t.Fatalf("AllPageBySession total want 3 Runs, got %d", total)
	}
	sessionIDs := uniqueSessionIDs(page1)
	if len(sessionIDs) != 2 {
		t.Fatalf("page1 want 2 Runs, got %v (arts=%d)", sessionIDs, len(page1))
	}
	if sessionIDs[0] != "chat-new" || sessionIDs[1] != "chat-mid" {
		t.Fatalf("page1 order want [chat-new, chat-mid], got %v", sessionIDs)
	}
	// Whole session: chat-new must bring both artifacts (not split across pages).
	newCount := 0
	for _, a := range page1 {
		if a.SessionID == "chat-new" {
			newCount++
		}
	}
	if newCount != 2 {
		t.Fatalf("chat-new whole session want 2 arts on page1, got %d", newCount)
	}

	page2, total2, pageErr := arts.AllPageBySession(t.Context(), attachments.Filter{UserID: "alice"}, 2, 2)
	if pageErr != nil {
		t.Fatal(pageErr)
	}
	if total2 != 3 {
		t.Fatalf("page2 total want 3, got %d", total2)
	}
	sessionIDs2 := uniqueSessionIDs(page2)
	if len(sessionIDs2) != 1 || sessionIDs2[0] != "chat-old" {
		t.Fatalf("page2 want [chat-old], got %v", sessionIDs2)
	}
	// Cross-page integrity: chat-new must not appear on page2.
	for _, a := range page2 {
		if a.SessionID == "chat-new" {
			t.Fatal("chat-new must not be split onto page2")
		}
	}

	// Search hits research.json only → still returns whole chat-new (plan.json too).
	hit, hitTotal, pageErr := arts.AllPageBySession(t.Context(), attachments.Filter{UserID: "alice", Q: "research"}, 1, 20)
	if pageErr != nil {
		t.Fatal(pageErr)
	}
	checkSessionSearchHit(t, hit, hitTotal)

	other, n, pageErr := arts.AllPageBySession(t.Context(), attachments.Filter{UserID: "bob", SessionID: "chat-other"}, 1, 20)
	if pageErr != nil {
		t.Fatal(pageErr)
	}
	if n != 1 || len(other) != 1 || other[0].Name != "other.md" {
		t.Fatalf("wrong owner: %+v total=%d", other, n)
	}
	if _, n, err := arts.AllPageBySession(t.Context(), attachments.Filter{UserID: "alice", SessionID: "chat-other"}, 1, 20); err != nil || n != 0 {
		t.Fatal("foreign session exposed")
	}
	if _, n, err := arts.AllPageBySession(t.Context(), attachments.Filter{}, 1, 20); err != nil || n != 0 {
		t.Fatal("anonymous catalog exposed")
	}
	empty, eTotal, pageErr := arts.AllPageBySession(t.Context(), attachments.Filter{UserID: "alice", Q: "zzznomatch999"}, 1, 20)
	if pageErr != nil {
		t.Fatal(pageErr)
	}
	if eTotal != 0 || len(empty) != 0 {
		t.Fatalf("no match want 0, got total=%d n=%d", eTotal, len(empty))
	}
}

func checkSessionSearchHit(t *testing.T, hit []artifactschema.Artifact, hitTotal int64) {
	t.Helper()
	if hitTotal != 1 {
		t.Fatalf("search total want 1 Run, got %d", hitTotal)
	}
	hitSessions := uniqueSessionIDs(hit)
	if len(hitSessions) != 1 || hitSessions[0] != "chat-new" {
		t.Fatalf("search want chat-new, got %v", hitSessions)
	}
	if len(hit) != 2 {
		t.Fatalf("search whole session want 2 arts, got %d names=%v", len(hit), artifactNames(hit))
	}
	names := map[string]bool{}
	for _, a := range hit {
		names[a.Name] = true
		if a.SessionTitle != "New Session" {
			t.Fatalf("search session_title want New Session, got %q", a.SessionTitle)
		}
	}
	if !names["plan.json"] || !names["research.json"] {
		t.Fatalf("search whole session missing files: %v", names)
	}
}

func uniqueSessionIDs(arts []artifactschema.Artifact) []string {
	seen := map[string]bool{}
	var out []string
	for _, a := range arts {
		if !seen[a.SessionID] {
			seen[a.SessionID] = true
			out = append(out, a.SessionID)
		}
	}
	return out
}

func artifactNames(arts []artifactschema.Artifact) []string {
	out := make([]string, len(arts))
	for i, a := range arts {
		out[i] = a.Name
	}
	return out
}

// Catalog filters must have identical escaping and ownership behavior on every driver.
func TestArtifactSessionSearch(t *testing.T) {
	withArtifactDatabases(t, func(t *testing.T, _ config.DatabaseDriver, db *gorm.DB, _ *fileSaveTrace) {
		catalog := artifacttest.New(t, db, 0).API()
		for _, owner := range []string{"alice", "bob"} {
			id := "chat-" + owner
			if err := db.Create(&conversationschema.Conversation{ID: id, UserID: owner, Title: "Check 50%"}).Error; err != nil {
				t.Fatal(err)
			}
			for _, name := range []string{"report_v1.page.html", "report-v1.page.html"} {
				if _, err := catalog.Save(t.Context(), id, name, "html", "<p>hello</p>"); err != nil {
					t.Fatal(err)
				}
			}
		}
		for term, want := range map[string]int{"REPORT_": 1, "50%": 2, "REPORT%": 0} {
			checkArtifactSearch(t, catalog, term, want)
		}
	})
}

func checkArtifactSearch(t *testing.T, catalog attachments.Service, term string, want int) {
	t.Helper()
	filter := attachments.Filter{UserID: "alice", Q: term}
	rows, n, pageErr := catalog.AllPage(t.Context(), filter, 1, 10)
	if pageErr != nil {
		t.Fatal(pageErr)
	}
	if int(n) != want || len(rows) != want {
		t.Fatalf("query %q: count=%d rows=%+v", term, n, rows)
	}
	group, count, pageErr := catalog.AllPageBySession(t.Context(), filter, 1, 10)
	if pageErr != nil {
		t.Fatal(pageErr)
	}
	if want == 0 {
		if count != 0 || len(group) != 0 {
			t.Fatalf("unexpected group %q: %+v", term, group)
		}
		return
	}
	if count != 1 || len(group) != 2 {
		t.Fatalf("session search %q: count=%d rows=%+v", term, count, group)
	}
	for _, row := range append(rows, group...) {
		if row.SessionID != "chat-alice" || row.SessionTitle != "Check 50%" {
			t.Fatalf("unexpected owner for %q: %+v", term, row)
		}
	}
}
