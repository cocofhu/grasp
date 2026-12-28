package store

import (
	"errors"
	"sandbox-gateway/internal/cluster"
	"sandbox-gateway/internal/models"
	"testing"
)

func TestEncryptedRecordsPreserveVersionsAndRejectTampering(t *testing.T) {
	s := testStore(t)
	db, err := s.db.DB()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	s.C, err = cluster.NewJournal(db, t.Name(), "AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA=")
	if err != nil {
		t.Fatal(err)
	}
	ctx := t.Context()
	v := &models.Sandbox{ID: "a", Name: "guest", EnvJSON: "private-env", SpecJSON: "private-spec", Status: "creating"}
	if err = s.Create(ctx, v); err != nil {
		t.Fatal(err)
	}
	if err = s.Create(ctx, v); err == nil {
		t.Fatal("duplicate write")
	}
	before, err := s.GetByName(ctx, v.Name)
	if err != nil || before.EnvJSON != v.EnvJSON {
		t.Fatal("decode", err)
	}
	v.Status = "running"
	if err = s.Save(ctx, v); err != nil {
		t.Fatal(err)
	}
	if err = s.Save(ctx, before); err == nil {
		t.Fatal("stale write")
	}
	rows, err := s.List(ctx, ListFilter{})
	if err != nil || len(rows) != 1 || rows[0].SpecJSON != v.SpecJSON {
		t.Fatal("list", err)
	}
	if _, err = db.Exec("UPDATE sandboxes SET env=spec"); err != nil {
		t.Fatal(err)
	}
	if _, err = s.List(ctx, ListFilter{}); err == nil {
		t.Fatal("relocated ciphertext accepted")
	}
	if _, err = s.Get(ctx, v.ID); err == nil || errors.Is(err, ErrNotFound) {
		t.Fatal("unreadable ciphertext treated as missing")
	}
}

func TestPoolVerificationAndRecoveryInventory(t *testing.T) {
	s := testStore(t)
	db, err := s.db.DB()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	s.C, err = cluster.NewJournal(db, t.Name(), "AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA=")
	if err != nil {
		t.Fatal(err)
	}
	ctx := t.Context()
	for range 2 {
		if err := s.ClaimPool(ctx, "verification"); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.ClaimPool(ctx, "changed"); err == nil {
		t.Fatal("replaced existing pool")
	}
	var raw string
	if err := db.QueryRowContext(ctx, "SELECT body FROM gateway_state WHERE name='gateway/pool/v1'").Scan(&raw); err != nil || raw == "verification" {
		t.Fatal("expected sealed verification record", err)
	}
	for _, row := range []*models.Sandbox{{ID: "one", Status: models.StatusCreating}, {ID: "two", Status: models.StatusDeleting}} {
		if err := s.Create(ctx, row); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := db.ExecContext(ctx, "UPDATE sandboxes SET env='unreadable' WHERE id='two'"); err != nil {
		t.Fatal(err)
	}
	if ids, err := s.DeletingIDs(ctx); err != nil || len(ids) != 1 || ids[0] != "two" {
		t.Fatal("deletion inventory must isolate pending IDs", ids, err)
	}
	observe, remove, err := s.ReconcileIDs(ctx)
	if err != nil || len(observe) != 1 || observe[0] != "one" || len(remove) != 1 || remove[0] != "two" {
		t.Fatal("inventory did not isolate damaged records", observe, remove, err)
	}
	if _, err := s.Get(ctx, "two"); err == nil {
		t.Fatal("corrupt record accepted for mutation")
	}
	if _, err := db.ExecContext(ctx, "UPDATE gateway_state SET body='unreadable' WHERE name='gateway/pool/v1'"); err != nil {
		t.Fatal(err)
	}
	if err := s.ClaimPool(ctx, "verification"); err == nil {
		t.Fatal("silently reset damaged pool marker")
	}
}
