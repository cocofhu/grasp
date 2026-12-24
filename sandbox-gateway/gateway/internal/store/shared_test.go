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
