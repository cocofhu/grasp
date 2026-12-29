package preview

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/cocofhu/grasp/internal/databasetest"
	conversationapi "github.com/cocofhu/grasp/plugins/conversation/records/api"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/message"
	previewtypes "github.com/cocofhu/grasp/plugins/mcp/api/preview"
	previewschema "github.com/cocofhu/grasp/plugins/preview/schema"
	"github.com/cocofhu/grasp/plugins/preview/settings"
	sandboxrecord "github.com/cocofhu/grasp/plugins/sandbox/records/api/record"
	"github.com/cocofhu/grasp/plugins/sandbox/records/api/sandboxstate"
	sandbox "github.com/cocofhu/grasp/plugins/sandbox/settings"
	"github.com/cocofhu/grasp/plugins/storage/blob"
)

func TestProjectPreviewDoesNotTakeOverDesktop(t *testing.T) {
	s, rt := newRegistration(t)
	rt.direct = true
	policy, _, err := NewPolicy(settings.PolicyOptions{PublicAdvertise: "https://grasp.example.com", Connections: []sandbox.PreviewConnection{{ConnID: "", BaseURL: "https://preview.example.net"}}})
	if err != nil {
		t.Fatal(err)
	}
	s.opts.Policy = policy
	s.desktop = rt
	id := message.ProjectIDPrefix + "demo"
	reg, err := s.setPreviewPort(t.Context(), id, 5173, "app", "/api?a=1")
	if err != nil || reg.DesktopURL != "" || reg.PublicURL != "" || reg.ProxyURL != "/preview/"+id+"/5173/api?a=1" || len(rt.shown) != 0 {
		t.Fatal("shared registration", reg, rt.shown, err)
	}
	active := activePreviewOrFail(t, s, id)
	if active.ExposeKey != "" || active.DirectURL != "" || active.ExposeStrategy != settings.StrategyNone {
		t.Fatal("published isolated URL for a shared chat")
	}
}

func TestPreviewInterruptedClaimAndConcurrentClear(t *testing.T) {
	ctx := t.Context()
	db := databasetest.TemporarySQLite(t)
	rt := &shotRuntime{wait: make(chan struct{})}
	alloc := func(context.Context, string, string) (conversationapi.ChatBinding, *sandboxrecord.Resident) {
		return conversationapi.ChatBinding{ProjectID: "p"}, &sandboxrecord.Resident{Name: "box", Status: sandboxstate.SandboxStatusRunning}
	}
	s := New(db, rt, Options{Allocation: alloc})
	rec := previewtypes.PreviewPort{SessionID: "s", Port: 3000, SandboxName: "box", ProxyURL: "/preview/s/3000/"}
	if err := s.ReplacePreview(ctx, rec); err != nil {
		t.Fatal(err)
	}
	reg := activePreviewOrFail(t, s, "s")
	row := previewschema.PreviewShot{RegistrationID: reg.RegistrationID, ProjectID: "p", Attempt: "interrupted", LeaseUntil: time.Now().Add(-time.Minute).Unix()}
	if err := db.Create(&row).Error; err != nil {
		t.Fatal(err)
	}
	s.blobs = blob.NewMemory()
	s.shots = make(chan struct{}, 1)
	s.background = ctx
	if err := s.maintain(ctx); err != nil {
		t.Fatal(err)
	}
	peer := New(db, rt, s.opts)
	peer.blobs = s.blobs
	peer.shots = make(chan struct{}, 1)
	if err := peer.startShot(ctx, reg, &row); err != nil {
		t.Fatal(err)
	}
	close(rt.wait)
	deadline := time.Now().Add(5 * time.Second)
	for s.Thumbnail(ctx, row.RegistrationID).Pending && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	shot := s.Thumbnail(ctx, row.RegistrationID)
	if rt.calls.Load() != 1 || shot.Version == "" || shot.Failed {
		t.Fatal("recovery", rt.calls.Load(), shot)
	}
	var count int64
	if err := db.Model(&previewschema.PreviewShotCleanup{}).Count(&count).Error; err != nil || count != 0 {
		t.Fatal("published files scheduled for deletion", count, err)
	}
	if err := peer.ChangeShot(ctx, reg.SessionID, reg.RegistrationID, false); err != nil {
		t.Fatal(err)
	}
	if err := s.startShot(ctx, reg, &row); err != nil {
		t.Fatal(err)
	}
	if err := db.Model(&previewschema.PreviewShot{}).Count(&count).Error; err != nil || count != 0 {
		t.Fatal("late recovery recreated cleared shot", count, err)
	}
}

func TestPreviewRecoveryReapsAbandonedUploadsAndExpiredGrants(t *testing.T) {
	ctx := t.Context()
	db := databasetest.TemporarySQLite(t)
	objects, err := databasetest.NewBucket(t.TempDir(), 0)
	if err != nil {
		t.Fatal(err)
	}
	s := New(db, nil, Options{})
	s.blobs = blob.New(objects)
	id := message.ProjectIDPrefix + "demo"
	reg := previewtypes.PreviewPort{SessionID: id, RegistrationID: 23}
	key, err := s.GrantPreviewAssets(ctx, reg, "login", time.Now().Add(time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	login, err := s.PreviewAssetLogin(ctx, reg, key)
	if err != nil || login != "login" {
		t.Fatal(login, err)
	}
	if err := db.Model(&previewschema.PreviewAccessGrant{}).Where("registration_id = ?", 23).Update("expires_at", 1).Error; err != nil {
		t.Fatal(err)
	}
	if _, err := s.PreviewAssetLogin(ctx, reg, key); err == nil {
		t.Fatal("expired grant accepted")
	}
	ref, err := s.putShotFile(ctx, "p", []byte("new"))
	if err != nil {
		t.Fatal(err)
	}
	if err := s.maintain(ctx); err != nil {
		t.Fatal(err)
	}
	r, _, err := s.blobs.Open(ctx, ref)
	if err != nil {
		t.Fatal("upload deleted while staging", err)
	}
	_ = r.Close()
	if err := db.Model(&previewschema.PreviewShotCleanup{}).Where("file_id = ?", ref.ID()).Update("delete_after", time.Now().Add(-time.Minute).Unix()).Error; err != nil {
		t.Fatal(err)
	}
	restarted := New(db, nil, Options{})
	restarted.blobs = s.blobs
	if err := restarted.maintain(ctx); err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.blobs.Open(ctx, ref); err == nil {
		t.Fatal("orphan upload retained")
	}
	for _, table := range []any{&previewschema.PreviewShotCleanup{}, &previewschema.PreviewAccessGrant{}} {
		var count int64
		if err := db.Model(table).Count(&count).Error; err != nil || count != 0 {
			t.Fatal(count, err)
		}
	}
}

func TestPreviewClearSurvivesStorageOutage(t *testing.T) {
	ctx := t.Context()
	db := databasetest.TemporarySQLite(t)
	files := &testImages{}
	s := New(db, nil, Options{})
	s.blobs = files
	id := seedPreview(t, s, "s")
	s.blobs = failDelete{files}
	if err := s.ChangeShot(ctx, "s", id, false); err != nil {
		t.Fatal(err)
	}
	if _, err := s.ReadShot(ctx, "s", id, "v1", 640); err == nil {
		t.Fatal("deleted image still readable")
	}
	if err := s.maintain(ctx); err == nil || files.live.Load() != 3 {
		t.Fatal("cleanup not retained", err)
	}
	s.blobs = files
	if err := s.maintain(ctx); err != nil || files.live.Load() != 0 {
		t.Fatal("cleanup retry", err)
	}
	if err := s.maintain(ctx); err != nil || files.live.Load() != 0 {
		t.Fatal("repeated cleanup", err)
	}
}

func TestPreviewTrackedUploadRequiresJournal(t *testing.T) {
	ctx := t.Context()
	store, err := databasetest.NewBucket(t.TempDir(), 0)
	if err != nil {
		t.Fatal(err)
	}
	dst := blob.New(store)
	var proposed blob.Ref
	_, err = dst.PutTracked(ctx, strings.NewReader("data"), blob.Meta{}, func(ref blob.Ref) error {
		proposed = ref
		return errShot
	})
	if err != errShot || proposed == "" {
		t.Fatal(err)
	}
	if _, _, err := dst.Open(ctx, proposed); err == nil {
		t.Fatal("wrote bytes without a journal")
	}
}

func TestProjectPreviewArchiveRevokesOnlyAffectedGrants(t *testing.T) {
	ctx := t.Context()
	db := databasetest.TemporarySQLite(t)
	s := New(db, nil, Options{})
	s.blobs = blob.NewMemory()
	grant := func(id string) (previewtypes.PreviewPort, string) {
		t.Helper()
		if err := s.ReplacePreview(ctx, previewtypes.PreviewPort{SessionID: id, Port: 5173, Healthy: true}); err != nil {
			t.Fatal(err)
		}
		reg := activePreviewOrFail(t, s, id)
		token, err := s.GrantPreviewAssets(ctx, reg, "login", time.Now().Add(time.Minute))
		if err != nil {
			t.Fatal(err)
		}
		return reg, token
	}
	a, ta := grant(message.ProjectIDPrefix + "a")
	b, tb := grant(message.ProjectIDPrefix + "b")
	if err := s.RetireProject(ctx, "p", []string{a.SessionID}, false); err != nil {
		t.Fatal(err)
	}
	if _, err := s.PreviewAssetLogin(ctx, a, ta); err == nil || activePreviewOrFail(t, s, a.SessionID).Healthy {
		t.Fatal("archived registration retained a grant or stale health")
	}
	if _, err := s.PreviewAssetLogin(ctx, b, tb); err != nil {
		t.Fatal("unrelated grant affected", err)
	}
	file, err := s.putShotFile(ctx, "p", []byte("pending"))
	if err != nil {
		t.Fatal(err)
	}
	if err := s.RetireProject(ctx, "p", []string{a.SessionID}, true); err == nil {
		t.Fatal("purge completed while upload could still be in flight")
	}
	if err := db.Model(&previewschema.PreviewShotCleanup{}).Where("file_id = ?", file.ID()).Update("delete_after", 0).Error; err != nil {
		t.Fatal(err)
	}
	if err := s.RetireProject(ctx, "p", []string{a.SessionID}, true); err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.blobs.Open(ctx, file); err == nil {
		t.Fatal("unpublished file survived deletion")
	}
}
