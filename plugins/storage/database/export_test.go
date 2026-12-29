package database

import "gorm.io/gorm"

// Expose database internals to the integration tests, which import the
// production schema. Schema owners can then use database.Handle.
var (
	CloseGormForTest      = closeGorm
	ConnectForTest        = connect
	SchemaReadyForTest    = (*Schema).schemaReady
	WithSchemaLockForTest = withSchemaLock
)

type BootstrapForTest = bootstrap

func (s *Schema) InitializeSchemaForTest(db *gorm.DB) error {
	return s.initializeSchema(db, false)
}

func (s *Schema) FreshSnapshotForTest(db *gorm.DB) (string, error) {
	if err := db.Migrator().CreateTable(&bootstrap{}); err != nil {
		return "", err
	}
	if err := s.createMissingTables(db, nil); err != nil {
		return "", err
	}
	result, err := readSchemaSnapshot(db)
	return result.String(), err
}

func (s *Schema) StartBootstrapForTest(db *gorm.DB) error {
	contract, err := s.expectedSchema(db)
	if err != nil {
		return err
	}
	if err := db.Migrator().CreateTable(&bootstrap{}); err != nil {
		return err
	}
	return db.Create(&bootstrap{ID: 1, ProductID: s.productID, Fingerprint: fingerprint(contract)}).Error
}

func (s *Schema) ExpectedFingerprintForTest(db *gorm.DB) (string, error) {
	expected, err := s.expectedSchema(db)
	return fingerprint(expected), err
}

func (s *Schema) AcceptsSuccessorForTest(db *gorm.DB, transition string) bool {
	return s.acceptsSuccessor(db, transition)
}
