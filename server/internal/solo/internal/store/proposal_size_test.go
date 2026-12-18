package store_test

import (
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/cocofhu/grasp/internal/config"
	"github.com/cocofhu/grasp/internal/database"
	"github.com/cocofhu/grasp/internal/databasetest"
	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/solo/internal/store"
)

func TestHandoffStoresFullPromptAndEditedClaim(t *testing.T) {
	for _, fixture := range []struct {
		driver config.DatabaseDriver
		dsn    func(*testing.T) string
	}{{config.DatabaseDriverSQLite, nil}, {config.DatabaseDriverMySQL, databasetest.MySQLDSN}, {config.DatabaseDriverPostgres, databasetest.PostgresDSN}} {
		t.Run(string(fixture.driver), func(t *testing.T) {
			root := t.TempDir()
			cfg := config.DatabaseConfig{Driver: fixture.driver, Path: filepath.Join(root, "handoff.db")}
			if fixture.dsn != nil {
				cfg.DSN = fixture.dsn(t)
			}
			db, err := databasetest.OpenWithFiles(cfg, filepath.Join(root, "payloads"))
			if err != nil {
				t.Fatal(err)
			}
			defer func() {
				if err := database.Close(db); err != nil {
					t.Error(err)
				}
			}()
			r := store.NewRecords(db)
			encode := func(c string) string {
				b, err := json.Marshal(map[string]string{"prompt": strings.Repeat(c, 128*1024)})
				if err != nil {
					t.Fatal(err)
				}
				return string(b)
			}
			// JSON escaping can expand a valid prompt well beyond its input byte limit.
			source := &models.SoloSession{ID: "source", ChatID: "chat"}
			row := r.PendingProposal(source, "handoff", models.ProposalHandoff, false, encode("a"), "digest", time.Now().Add(time.Hour))
			if ok, err := r.InsertProposal(t.Context(), &row); err != nil || !ok {
				t.Fatalf("insert: %t %v", ok, err)
			}
			row.Claim = encode("<")
			if ok, err := r.AdvanceProposal(t.Context(), &row); err != nil || !ok {
				t.Fatalf("claim: %t %v", ok, err)
			}
			got, err := r.Proposal(t.Context(), source.ID, row.ID)
			if err != nil || got.Payload != row.Payload || got.Claim != row.Claim {
				t.Fatalf("payload=%d claim=%d err=%v", len(got.Payload), len(got.Claim), err)
			}
		})
	}
}
