package database

import (
	"crypto/sha256"
	"embed"
	"errors"
	"fmt"
	"slices"
	"strings"

	"gorm.io/gorm"
)

//go:embed testdata/schema/*.golden
var contracts embed.FS

// A durable pending row distinguishes interrupted MySQL DDL from a damaged
// installation. Complete databases are never migrated or reseeded on open.
type bootstrap struct {
	ID          uint   `gorm:"primaryKey;autoIncrement:false"`
	ProductID   string `gorm:"size:64;not null"`
	Fingerprint string `gorm:"size:64;not null"`
	Complete    bool   `gorm:"not null"`
}

func (bootstrap) TableName() string { return "grasp_bootstrap" }

func (s *Schema) expectedSchema(db *gorm.DB) (string, error) {
	if len(s.productID) != 64 {
		return "", errors.New("missing product contract")
	}
	data, err := contracts.ReadFile("testdata/schema/" + db.Name() + ".golden")
	if err != nil {
		return "", err
	}
	want := map[string]bool{bootstrap{}.TableName(): true}
	for _, model := range s.tables {
		stmt := &gorm.Statement{DB: db}
		if err := stmt.Parse(model); err != nil {
			return "", err
		}
		if want[stmt.Table] {
			return "", fmt.Errorf("duplicate table provider %q", stmt.Table)
		}
		want[stmt.Table] = true
	}
	selected := snapshot{}
	for block := range strings.SplitSeq(strings.TrimSuffix(string(data), "\n"), "\n\n") {
		header, _, _ := strings.Cut(block, "\n")
		var table string
		if _, err := fmt.Sscanf(header, "table %q", &table); err != nil {
			return "", fmt.Errorf("invalid schema header %q: %w", header, err)
		}
		if want[table] {
			selected[table] = block + "\n"
			delete(want, table)
		}
	}
	if len(want) > 0 {
		return "", fmt.Errorf("table providers missing from the database contract: %v", want)
	}
	return selected.String(), nil
}

// Inspect every present table before continuing a partial installation.
// A same-named table with different columns, keys or indexes is foreign.
func (s *Schema) inspectSchema(db *gorm.DB, expected string) (snapshot, *bootstrap, error) {
	tables, err := readSchemaSnapshot(db)
	if err != nil || len(tables) == 0 {
		return tables, nil, err
	}
	if _, ok := tables[bootstrap{}.TableName()]; !ok {
		return nil, nil, errors.New("an empty Grasp database is required, found objects from another installation")
	}
	blocks := strings.Split(strings.TrimSuffix(expected, "\n"), "\n\n")
	for name, table := range tables {
		if !slices.Contains(blocks, strings.TrimSuffix(table, "\n")) {
			return nil, nil, fmt.Errorf("unexpected Grasp database structure for %q", name)
		}
	}
	var rows []bootstrap
	if err := db.Limit(2).Find(&rows).Error; err != nil {
		return nil, nil, err
	}
	// A crash can leave only the metadata table, before the first insert.
	if len(rows) == 0 && len(tables) == 1 {
		return tables, nil, nil
	}
	if len(rows) != 1 || rows[0].ID != 1 || rows[0].Fingerprint != fingerprint(expected) {
		return nil, nil, errors.New("invalid Grasp installation metadata")
	}
	previous := rows[0].Complete && len(s.previousProductID) == 64 && rows[0].ProductID == s.previousProductID
	if rows[0].ProductID != s.productID && !previous {
		return nil, nil, errors.New("installed plugin contract differs from this product")
	}
	if rows[0].Complete && len(tables) != len(blocks) {
		return nil, nil, errors.New("incomplete Grasp database structure")
	}
	return tables, &rows[0], nil
}

func fingerprint(contract string) string {
	return fmt.Sprintf("%x", sha256.Sum256([]byte(contract)))
}

func (s *Schema) currentSchemaReady(db *gorm.DB) (bool, error) {
	expected, err := s.expectedSchema(db)
	if err != nil {
		return false, err
	}
	_, state, err := s.inspectSchema(db, expected)
	return state != nil && state.Complete, err
}

func (s *Schema) initializeSchema(db *gorm.DB, pending bool) error {
	expected, err := s.expectedSchema(db)
	if err != nil {
		return err
	}
	tables, state, err := s.inspectSchema(db, expected)
	if err != nil || state != nil && state.Complete {
		return err
	}
	if state == nil {
		state = &bootstrap{ID: 1, ProductID: s.productID, Fingerprint: fingerprint(expected)}
		if len(tables) == 0 {
			if err := db.Migrator().CreateTable(state); err != nil {
				return err
			}
		}
		if err := db.Create(state).Error; err != nil {
			return err
		}
	}
	if err := s.createMissingTables(db, tables); err != nil {
		return err
	}
	installed, err := readSchemaSnapshot(db)
	if err != nil {
		return err
	}
	if installed.String() != expected {
		return errors.New("new Grasp database does not match the current schema")
	}
	if err := s.seedInstallation(db); err != nil {
		return err
	}
	if pending {
		return nil
	}
	return markComplete(db, state)
}

func (s *Schema) installationState(tx *gorm.DB, pending string) (*bootstrap, error) {
	expected, err := s.expectedSchema(tx)
	if err != nil {
		return nil, err
	}
	tables, state, err := s.inspectSchema(tx, expected)
	if err != nil {
		return nil, err
	}
	if state == nil || len(tables) != len(s.tables)+1 {
		return nil, errors.New("incomplete Grasp database structure")
	}
	if _, err := s.installationID(tx, pending); err != nil {
		return nil, err
	}
	return state, nil
}

func markComplete(tx *gorm.DB, state *bootstrap) error {
	result := tx.Model(state).UpdateColumn("complete", true)
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected != 1 {
		return errors.New("could not complete Grasp installation")
	}
	return nil
}

func (s *Schema) createMissingTables(db *gorm.DB, existing snapshot) error {
	for _, model := range s.tables {
		stmt := &gorm.Statement{DB: db}
		if err := stmt.Parse(model); err != nil {
			return err
		}
		if _, ok := existing[stmt.Table]; !ok {
			if err := db.Migrator().CreateTable(model); err != nil {
				return fmt.Errorf("create Grasp table %q: %w", stmt.Table, err)
			}
		}
	}
	return nil
}
