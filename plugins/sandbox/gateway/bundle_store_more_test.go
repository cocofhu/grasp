package gateway

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"gorm.io/gorm"

	"github.com/cocofhu/grasp/internal/databasetest"
	sandboxrecord "github.com/cocofhu/grasp/plugins/sandbox/records/api/record"
	sandboxrecords "github.com/cocofhu/grasp/plugins/sandbox/records/api/storage"
	sandboxschema "github.com/cocofhu/grasp/plugins/sandbox/records/schema"
)

type bundleFixture struct {
	sandboxrecords.Bundles
	db *gorm.DB
}

func testBundles(t *testing.T, names ...string) *bundleFixture {
	t.Helper()
	db := databasetest.TemporarySQLite(t)
	for _, name := range names {
		if err := db.Create(&sandboxschema.Sandbox{Name: name, ProjectID: name, ProjectOwner: "owner", Token: "allocation"}).Error; err != nil {
			t.Fatal(err)
		}
	}
	return &bundleFixture{sandboxrecords.NewBundles(db, databasetest.S3Bucket(t)), db}
}

func (s *bundleFixture) publish(t *testing.T, ttl time.Duration, inputs ...[]byte) sandboxrecord.BundleSet {
	t.Helper()
	set, err := s.Publish(t.Context(), "fixture", ttl, inputs...)
	if err != nil || len(set.Refs) != len(inputs) || set.Token == "" {
		t.Fatalf("publish: %v", err)
	}
	return set
}

func (s *bundleFixture) assertNoGrants(t *testing.T) {
	t.Helper()
	var row sandboxschema.Sandbox
	if err := s.db.First(&row).Error; err != nil || len(row.WorkspaceLeases.Bundles) != 0 {
		t.Fatalf("stale resume retained temporary inputs: %v", err)
	}
}

func TestBundleStoreServeHTTPAndSweep(t *testing.T) {
	store := testBundles(t, "fixture")
	set := store.publish(t, time.Minute, []byte("abc"))
	var row sandboxschema.Sandbox
	if err := store.db.First(&row).Error; err != nil {
		t.Fatal(err)
	}
	for k, grant := range row.WorkspaceLeases.Bundles {
		grant.Until = time.Unix(1, 0)
		row.WorkspaceLeases.Bundles[k] = grant
	}
	if err := store.db.Save(&row).Error; err != nil {
		t.Fatal(err)
	}
	if _, err := store.Read(t.Context(), set.Refs[0], set.Token); err == nil {
		t.Fatal("expired should miss")
	}
	if err := store.Sweep(t.Context()); err != nil {
		t.Fatal(err)
	}
	store.assertNoGrants(t)
	set = store.publish(t, time.Minute, []byte("xyz"))
	id, token := set.Refs[0], set.Token
	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/internal/bootstrap/"+id, nil)
	req.Header.Set("Authorization", "Bearer wrong")
	handler := BundleHandler{Store: store}
	handler.ServeHTTP(w, req)
	if w.Code == http.StatusOK {
		t.Fatal("wrong token")
	}
	w = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodHead, "/internal/bootstrap/"+id, nil)
	req.Header.Set("Authorization", "Bearer "+token)
	handler.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("head: %d", w.Code)
	}
	if err := store.Revoke(t.Context(), set.Grant); err != nil {
		t.Fatal(err)
	}
	if _, err := store.Read(t.Context(), id, token); err == nil {
		t.Fatal("deleted")
	}
	nilStore := sandboxrecords.NewBundles(nil, nil)
	if set, err := nilStore.Publish(t.Context(), "fixture", time.Minute, []byte("x")); err == nil || set.Grant != "" || set.Token != "" {
		t.Fatal("nil put")
	}
	if _, err := nilStore.Read(t.Context(), id, token); err == nil {
		t.Fatal("nil get")
	}
	if err := nilStore.Revoke(t.Context(), set.Grant); err == nil {
		t.Fatal("nil revoke")
	}
}
