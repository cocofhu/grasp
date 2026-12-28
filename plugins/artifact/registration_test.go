package artifact_test

import (
	"context"
	"crypto/sha256"
	"fmt"
	"io"
	"strings"
	"sync"
	"testing"
	"testing/iotest"

	"gorm.io/gorm"

	"github.com/cocofhu/grasp/internal/databasetest"
	"github.com/cocofhu/grasp/plugins/artifact"
	"github.com/cocofhu/grasp/plugins/artifact/internal/delivery"
	artifactschema "github.com/cocofhu/grasp/plugins/artifact/schema"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/attachments"
	conversation "github.com/cocofhu/grasp/plugins/conversation/records/api/storage"
	conversationschema "github.com/cocofhu/grasp/plugins/conversation/records/schema"
	"github.com/cocofhu/grasp/plugins/storage/database"
	config "github.com/cocofhu/grasp/plugins/storage/settings"
)

func registrationService(t *testing.T, db *gorm.DB) (attachments.Delivery, attachments.Service) {
	t.Helper()
	for _, id := range []string{"left", "right"} {
		if err := db.Create(&conversationschema.Conversation{ID: id, UserID: "owner"}).Error; err != nil {
			t.Fatal(err)
		}
	}
	owner := conversation.NewRecords(db)
	m, err := artifact.New(artifact.Inputs{DB: db, MaxFileBytes: 4096, LockSession: owner.LockSession, ArtifactPins: owner, ArtifactSessions: owner.ArtifactSessions})
	if err != nil {
		t.Fatal(err)
	}
	return m.Store.NewDelivery(attachments.DeliveryOptions{Replies: conversation.NewFileDeliveryReplies(db), CurrentTurn: func(_ context.Context, id string) (attachments.Turn, error) {
		return attachments.Turn{SessionID: id, TurnID: "turn"}, nil
	}}, delivery.Commit), m.API()
}

func manifest(name, op, body string) attachments.Registration {
	return attachments.Registration{Name: name, OperationID: op, Size: int64(len(body)), SHA256: fmt.Sprintf("%x", sha256.Sum256([]byte(body))), Body: strings.NewReader(body)}
}

func TestRegistrationDelayedReplay(t *testing.T) {
	withArtifactDatabases(t, func(t *testing.T, _ config.DatabaseDriver, db *gorm.DB, _ *fileSaveTrace) {
		files, store := registrationService(t, db)
		for _, name := range []string{"page.html", "document.html"} {
			t.Run(name, func(t *testing.T) {
				checkDelayedReplay(t, files, store, name)
			})
		}
	})
}

func checkDelayedReplay(t *testing.T, files attachments.Delivery, store attachments.Service, name string) {
	t.Helper()
	const a, b = "<html>alpha</html>", "<html>bravo</html>"
	upload := func(session, op, data string) attachments.ArtifactAttachment {
		t.Helper()
		file, err := files.Register(t.Context(), session, manifest(name, name+op, data))
		if err != nil {
			t.Fatal(err)
		}
		return file
	}
	first := upload("left", "A", a)
	second := upload("left", "B", b)
	if first.ArtifactID == "" || first.ArtifactID != second.ArtifactID || first.Revision != 1 || second.Revision != 2 || first.Kind != attachments.ArtifactKindHTML {
		t.Fatalf("first=%+v second=%+v", first, second)
	}
	if late := upload("left", "A", a); late != first {
		t.Fatalf("late A = %+v, want %+v", late, first)
	}
	current, ok, err := store.GetRecord(t.Context(), "left", name)
	if err != nil || !ok || current.Revision != 2 || current.Content != b || current.ID != first.ArtifactID {
		t.Fatalf("late A changed B: %+v %v", current, err)
	}
	if c := upload("left", "C", a); c.ArtifactID != first.ArtifactID || c.Revision != 3 {
		t.Fatalf("new C = %+v", c)
	}
	if other := upload("right", "A", a); other.ArtifactID == first.ArtifactID || other.Revision != 1 {
		t.Fatalf("Chat isolation: %+v", other)
	}
	checkRegistrationHistory(t, store, first.ArtifactID, name, []string{a, b, a})
	t.Log("A v1, B v2, late A v1, latest B v2, C v3; verified all three payloads and sibling Chat")
}

func checkRegistrationHistory(t *testing.T, store attachments.Service, id, name string, versions []string) {
	t.Helper()
	for i, want := range versions {
		f, err := store.OpenFile(t.Context(), attachments.FileRef{ID: id, Revision: i + 1})
		if err != nil {
			t.Fatal(err)
		}
		data, err := io.ReadAll(f.Reader)
		_ = f.Reader.Close()
		if err != nil || string(data) != want || f.SHA256 != manifest(name, "", want).SHA256 {
			t.Fatalf("v%d: %q %v", i+1, data, err)
		}
	}
}

func TestRegistrationConcurrentOperation(t *testing.T) {
	cfg := config.DatabaseConfig{Driver: config.DatabaseDriverPostgres, DSN: databasetest.PostgresDSN(t)}
	db, err := databasetest.OpenWithFiles(cfg, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = database.Close(db) })
	files, _ := registrationService(t, db)
	const workers = 16
	var wg sync.WaitGroup
	start := make(chan struct{})
	results := make([]attachments.ArtifactAttachment, workers)
	for i := range workers {
		wg.Go(func() {
			<-start
			file, err := files.Register(t.Context(), "left", manifest("same.md", "shared", "first"))
			if err != nil {
				t.Error(err)
			}
			results[i] = file
		})
	}
	close(start)
	wg.Wait()
	for _, file := range results {
		if file != results[0] || file.ArtifactID == "" || file.Revision != 1 {
			t.Fatalf("divergent receipts: %+v", results)
		}
	}
	for _, in := range []attachments.Registration{manifest("same.md", "shared", "other"), manifest("other.md", "shared", "first")} {
		if _, err := files.Register(t.Context(), "left", in); err == nil {
			t.Fatal("operation reused with a different payload")
		}
	}
	for _, test := range []struct {
		model any
		want  int64
	}{{&artifactschema.Artifact{}, 1}, {&artifactschema.ArtifactRegistration{}, 1}, {&artifactschema.ArtifactVersion{}, 0}, {&artifactschema.ArtifactDelivery{}, 0}} {
		var got int64
		if err := db.Model(test.model).Count(&got).Error; err != nil || got != test.want {
			t.Fatalf("%T: %d %v", test.model, got, err)
		}
	}
}

func TestRegistrationFailureIsInvisible(t *testing.T) {
	withArtifactDatabases(t, func(t *testing.T, _ config.DatabaseDriver, db *gorm.DB, _ *fileSaveTrace) {
		files, store := registrationService(t, db)
		for _, test := range []struct {
			name   string
			change func(*attachments.Registration)
		}{
			{"interrupted", func(in *attachments.Registration) {
				in.Body = io.MultiReader(strings.NewReader("par"), iotest.ErrReader(io.ErrUnexpectedEOF))
			}},
			{"size", func(in *attachments.Registration) { in.Size++ }},
			{"digest", func(in *attachments.Registration) { in.SHA256 = strings.Repeat("0", 64) }},
			{"declared limit", func(in *attachments.Registration) { in.Size = 4097 }},
			{"actual limit", func(in *attachments.Registration) { in.Body = strings.NewReader(strings.Repeat("a", 4097)) }},
		} {
			in := manifest("incomplete.txt", "A", "partial")
			test.change(&in)
			if f, err := files.Register(t.Context(), "left", in); err == nil || f.ArtifactID != "" {
				t.Fatalf("accepted %s", test.name)
			}
		}
		if list, err := store.List(t.Context(), "left"); err != nil || len(list) != 0 {
			t.Fatalf("visible partial uploads: %v %v", list, err)
		}
		if f, err := files.Register(t.Context(), "left", manifest("incomplete.txt", "A", strings.Repeat("a", 4096))); err != nil || f.Revision != 1 {
			t.Fatalf("retry: %+v %v", f, err)
		}
	})
}
