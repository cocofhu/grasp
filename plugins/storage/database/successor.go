package database

import (
	"slices"
	"strings"

	"gorm.io/gorm"

	config "github.com/cocofhu/grasp/plugins/storage/settings"
)

// Linked only into a compatibility build of the predecessor. The release
// builder pins product:fingerprint for both ends. No runtime setting can
// enable this path in a normal server, or expand its set of accepted schemas.
var postgresTransition string

func (s *Schema) schemaReady(db *gorm.DB) (bool, error) {
	ready, err := s.currentSchemaReady(db)
	if err != nil && postgresTransition != "" && s.acceptsSuccessor(db, postgresTransition) {
		return true, nil
	}
	return ready, err
}

// This read-only exception applies to completed installations only. The
// caller still checks the tenant, namespace and storage binding as usual.
// Keep this file self-contained so it can be built with the previous release.
func (s *Schema) acceptsSuccessor(db *gorm.DB, transition string) bool {
	if db.Name() != string(config.DatabaseDriverPostgres) {
		return false
	}
	expected, err := s.expectedSchema(db)
	if err != nil {
		return false
	}
	var rows []bootstrap
	if err := db.Limit(2).Find(&rows).Error; err != nil || len(rows) != 1 {
		return false
	}
	state := rows[0]
	if !state.Complete || state.ID != 1 || len(state.ProductID) != 64 ||
		transition != s.productID+":"+fingerprint(expected)+":"+state.ProductID+":"+state.Fingerprint {
		return false
	}
	actual, err := readSchemaSnapshot(db)
	if err != nil || fingerprint(actual.String()) != state.Fingerprint {
		return false
	}
	return strictSuperset(expected, actual)
}

// Compare complete canonical blocks, including columns, keys and indexes.
func strictSuperset(expected string, actual snapshot) bool {
	before := strings.Split(strings.TrimSuffix(expected, "\n"), "\n\n")
	if len(actual) <= len(before) {
		return false
	}
	after := strings.Split(strings.TrimSuffix(actual.String(), "\n"), "\n\n")
	for _, block := range before {
		if !slices.Contains(after, block) {
			return false
		}
	}
	return true
}
