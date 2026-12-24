package archguard

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestTransactionRules(t *testing.T) {
	root, err := filepath.Abs("testdata/transactions")
	if err != nil {
		t.Fatal(err)
	}
	var m manifest
	if err := readManifest(os.DirFS(root), &m); err != nil {
		t.Fatal(err)
	}
	const rows = "github.com/cocofhu/grasp/internal/archguard/testdata/transactions/internal/rows"
	orders := m.Modules["orders"]
	orders.Tables = []string{"Order"}
	m.Modules["orders"] = orders
	artifacts := m.Modules["artifacts"]
	artifacts.Tables = []string{"Artifact"}
	m.Modules["artifacts"] = artifacts
	tables := []tableInfo{
		{name: "Order", sql: "orders", typeID: rows + ".Order"},
		{name: "Artifact", sql: "artifacts", typeID: rows + ".Artifact"},
	}
	findings := inspect(t, root, m, tables, "./internal/...")
	var actual []string
	for _, f := range findings {
		if f.rule == transactionRule || f.rule == storeFieldRule || strings.HasPrefix(f.detail, "work unit ") {
			actual = append(actual, f.key+": "+f.detail)
		}
	}
	const unsafeTransaction = ": transaction involves artifacts, orders; use a registered app-layer unit of work"
	want := []string{
		unsafeTransaction,
		`: work unit "internal/orders/cases.go#RegisteredDomain" must name an existing app-layer function or method`,
		"internal/flow/remove.go#Operations.Unregistered" + unsafeTransaction,
		"internal/orders/cases.go#DirectContext" + unsafeTransaction,
		"internal/orders/cases.go#DirectDB" + unsafeTransaction,
		"internal/orders/cases.go#GORMArguments" + unsafeTransaction,
		"internal/orders/cases.go#HandleFor" + unsafeTransaction,
		"internal/orders/cases.go#InterfaceDB" + unsafeTransaction,
		"internal/orders/cases.go#LiteralDeletes" + unsafeTransaction,
		"internal/orders/cases.go#RawAndHelper" + unsafeTransaction,
		"internal/orders/cases.go#RegisteredDomain" + unsafeTransaction,
		"internal/orders/cases.go#SQLTableNames" + unsafeTransaction,
		"internal/orders/cases.go#Savepoint" + unsafeTransaction,
		"internal/orders/internal/store/fields.go#Legacy.Alias: Legacy.Alias holds *gorm.DB; use database.Handle",
		"internal/orders/internal/store/fields.go#Legacy.DB: Legacy.DB holds *gorm.DB; use database.Handle",
		"internal/orders/internal/store/fields.go#Legacy.Direct: Legacy.Direct holds *gorm.DB; use database.Handle",
	}
	slices.Sort(actual)
	slices.Sort(want)
	if !slices.Equal(actual, want) {
		t.Errorf("got:\n%s\n\nwant:\n%s", strings.Join(actual, "\n"), strings.Join(want, "\n"))
	}
}

func TestInternalStorageFile(t *testing.T) {
	for path, want := range map[string]bool{
		"plugins/artifact/internal/store/files.go":             true,
		"plugins/conversation/records/internal/store/turns.go": true,
		"plugins/agent/credentials/internal/app/service.go":    true,
		"plugins/storage/database/handle.go":                   false,
		"plugins/identity/internalize/foo.go":                  false,
		"internal/orders/internal/store/fields.go":             true,
	} {
		if internalStorageFile(path) != want {
			t.Errorf("internalStorageFile(%q) should be %v", path, want)
		}
	}
}
