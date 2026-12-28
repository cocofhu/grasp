package artifact_test

import (
	"errors"
	"io"
	"sync"
	"sync/atomic"
	"testing"

	"gorm.io/gorm"

	"github.com/cocofhu/grasp/plugins/artifact"
	artifactschema "github.com/cocofhu/grasp/plugins/artifact/schema"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/attachments"
	conversationschema "github.com/cocofhu/grasp/plugins/conversation/records/schema"
	config "github.com/cocofhu/grasp/plugins/storage/settings"
)

type countedUpload struct {
	io.Reader
	bytes *atomic.Int64
}

func (r countedUpload) Read(p []byte) (int, error) {
	n, err := r.Reader.Read(p)
	r.bytes.Add(int64(n))
	return n, err
}

func TestSendArtifactResumesAfterRegistrationAndDelivery(t *testing.T) {
	withArtifactDatabases(t, checkSendArtifactRecovery)
}

func checkSendArtifactRecovery(t *testing.T, driver config.DatabaseDriver, db *gorm.DB, _ *fileSaveTrace) {
	files, store := registrationService(t, db)
	ctx := t.Context()
	var transferred atomic.Int64
	send := func(caption string) (attachments.ArtifactAttachment, error) {
		in := manifest("report.md", "publish", "first")
		in.Body = countedUpload{in.Body, &transferred}
		return files.SendUpload(ctx, "left", in, caption)
	}
	// Disconnect after the registration commit and before the reply write.
	dropped := errors.New("no reply")
	var once atomic.Bool
	if err := db.Callback().Create().Before("gorm:create").Register("test:drop_after_upload", func(tx *gorm.DB) {
		if tx.Statement.Table == "artifact_deliveries" && !once.Swap(true) {
			_ = tx.AddError(dropped)
		}
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := send("first caption"); !errors.Is(err, dropped) {
		t.Fatalf("missing fault: %v", err)
	}
	assertSendRows(t, db, 1, 0)
	latest, err := files.Register(ctx, "left", manifest("report.md", "replace", "second"))
	if err != nil || latest.Revision != 2 {
		t.Fatalf("replace: %+v %v", latest, err)
	}
	if _, err := files.SendExisting(ctx, "left", attachments.FileRef{ID: latest.ArtifactID, Revision: 2}, "publish", "wrong"); err == nil {
		t.Fatal("a different revision claimed a pending upload")
	}
	// Ignore the successful response. Replay both forms after v2 became current.
	if _, err := send("first caption"); err != nil {
		t.Fatal(err)
	}
	delivered, err := send("retry")
	if err != nil || delivered.ArtifactID != latest.ArtifactID || delivered.Revision != 1 || delivered.Caption != "first caption" || transferred.Load() != 5 {
		t.Fatalf("resumed: %+v, bytes=%d %v", delivered, transferred.Load(), err)
	}
	ref := attachments.FileRef{ID: latest.ArtifactID, Revision: 1}
	if replay, err := files.SendExisting(ctx, "left", ref, "publish", "changed"); err != nil || replay != delivered {
		t.Fatalf("same operation: %+v %v", replay, err)
	}
	if _, err := files.SendExisting(ctx, "right", ref, "publish", ""); err == nil {
		t.Error("sent a sibling artifact")
	}
	ref.Revision = 2
	if _, err := files.SendExisting(ctx, "left", ref, "publish", ""); err == nil {
		t.Error("operation retargeted")
	}
	if _, err := files.SendUpload(ctx, "left", manifest("report.md", "publish", "third"), ""); err == nil {
		t.Error("operation changed content")
	}
	if _, err := files.Register(ctx, "left", manifest("report.md", "next", "third")); err != nil {
		t.Fatal(err)
	}
	assertSendRows(t, db, 3, 1)
	var reply conversationschema.ConversationMessage
	if err := db.Take(&reply, "id = ?", "reply:turn").Error; err != nil || len(reply.Files) != 1 || reply.Files[0] != delivered {
		t.Fatalf("history: %+v %v", reply.Files, err)
	}
	history, err := artifact.ConversationReads(db).ConversationDeliveries(ctx, "left", "turn")
	if err != nil || len(history) != 1 || history[0].Model() != delivered {
		t.Fatalf("rehydrated: %+v %v", history, err)
	}
	checkRegistrationHistory(t, store, latest.ArtifactID, "report.md", []string{"first", "second", "third"})
	t.Logf("%s: 5 bytes read once, v1 delivered once, v3 current", driver)
}

func TestSendArtifactConcurrentExisting(t *testing.T) {
	withArtifactDatabases(t, func(t *testing.T, _ config.DatabaseDriver, db *gorm.DB, _ *fileSaveTrace) {
		files, _ := registrationService(t, db)
		file, err := files.Register(t.Context(), "left", manifest("report.md", "create", "one"))
		if err != nil {
			t.Fatal(err)
		}
		start := make(chan struct{})
		var wg sync.WaitGroup
		replies := make([]attachments.ArtifactAttachment, 16)
		for i := range replies {
			wg.Go(func() {
				<-start
				got, err := files.SendExisting(t.Context(), "left", attachments.FileRef{ID: file.ArtifactID, Revision: 1}, "publish", "")
				replies[i] = got
				if err != nil {
					t.Errorf("retry: %+v %v", got, err)
				}
			})
		}
		close(start)
		wg.Wait()
		if file.DeliveryID != "" || replies[0].DeliveryID == "" {
			t.Fatal("expected a receipt ID only after delivery")
		}
		file.DeliveryID = replies[0].DeliveryID
		for _, got := range replies {
			if got != file {
				t.Fatalf("retry: %+v, want %+v", got, file)
			}
		}
		var transferred atomic.Int64
		conflict := manifest("report.md", "publish", "two")
		conflict.Body = countedUpload{conflict.Body, &transferred}
		if _, err := files.SendUpload(t.Context(), "left", conflict, ""); err == nil || transferred.Load() != 0 {
			t.Fatalf("consumed bytes for an operation already delivered by ID: %d, %v", transferred.Load(), err)
		}
		assertSendRows(t, db, 1, 1)
		var reply conversationschema.ConversationMessage
		if err := db.Take(&reply, "id = ?", "reply:turn").Error; err != nil || len(reply.Files) != 1 || reply.Files[0] != file {
			t.Fatalf("reply: %+v %v", reply.Files, err)
		}
	})
}

func assertSendRows(t *testing.T, db *gorm.DB, registrations, deliveries int64) {
	t.Helper()
	for _, tc := range []struct {
		model any
		want  int64
	}{
		{&artifactschema.ArtifactRegistration{}, registrations},
		{&artifactschema.ArtifactDelivery{}, deliveries},
		{&conversationschema.ConversationMessage{}, deliveries},
	} {
		var got int64
		if err := db.Model(tc.model).Count(&got).Error; err != nil || got != tc.want {
			t.Fatalf("%T: %d want %d (%v)", tc.model, got, tc.want, err)
		}
	}
}
