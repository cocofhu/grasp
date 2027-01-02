package database

import "gorm.io/gorm"

// Expose database internals to the integration tests, which import the
// production schema. Schema owners can then use database.Handle.
var (
	CloseGormForTest = closeGorm
	ConnectForTest   = connect
)

func (s *Schema) FreshSnapshotForTest(db *gorm.DB) (string, error) {
	if err := s.migrate(db); err != nil {
		return "", err
	}
	result, err := readSchemaSnapshot(db)
	return result.String(), err
}
