package keys

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/cocofhu/grasp/internal/workflow/workflowtest"

	"github.com/cocofhu/grasp/internal/databasetest"
	"github.com/cocofhu/grasp/internal/workflow/keyowner"
)

func TestAPIKeyServiceLifecycle(t *testing.T) {
	db, err := databasetest.OpenSQLiteTest(filepath.Join(t.TempDir(), "apikey.db"))
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&workflowtest.Definition{ID: "wf-a", Name: "A", Version: 1, PublishedVersion: 1}).Error; err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	svc := NewAPIKeyService(db, keyowner.New(db).Check)

	if _, err := svc.Create(ctx, "missing", "x"); err == nil {
		t.Fatal("expected missing workflow error")
	}
	if _, err := svc.Create(ctx, "wf-a", "  "); err == nil {
		t.Fatal("expected empty name error")
	}

	res, err := svc.Create(ctx, "wf-a", "ci")
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	if res.Plaintext == "" || res.Key.ID == "" {
		t.Fatalf("empty result: %+v", res)
	}
	wfID, ok := svc.ValidateBearer(ctx, res.Plaintext)
	if !ok || wfID != "wf-a" {
		t.Fatalf("ValidateBearer = %q,%v", wfID, ok)
	}
	if _, ok := svc.ValidateBearer(ctx, "cf_wf_nope"); ok {
		t.Fatal("bad key should fail")
	}

	keys := svc.List(ctx, "wf-a")
	if len(keys) != 1 {
		t.Fatalf("List = %d", len(keys))
	}
	if !svc.Revoke(ctx, "wf-a", res.Key.ID) {
		t.Fatal("Revoke should succeed")
	}
	if svc.Revoke(ctx, "wf-a", res.Key.ID) {
		t.Fatal("second Revoke should be false")
	}
	if _, ok := svc.ValidateBearer(ctx, res.Plaintext); ok {
		t.Fatal("revoked key must not validate")
	}
	if len(svc.List(ctx, "wf-a")) != 0 {
		t.Fatal("List should exclude revoked keys")
	}
}
