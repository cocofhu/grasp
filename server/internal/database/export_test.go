package database

import "gorm.io/gorm"

// Expose database internals to the integration tests, which import the
// production schema. Schema owners can then use database.Handle.
var (
	BackupSQLiteForTest    = backupSQLite
	CloseGormForTest       = closeGorm
	ConnectForTest         = connect
	EnsureWorkspaceForTest = ensureWorkspace
	SchemaReadyForTest     = schemaReady
	WithSchemaLockForTest  = withSchemaLock
)

type SchemaBaselineForTest = schemaBaseline

func (s *Schema) InitializeSchemaForTest(db *gorm.DB, freshDirs []string) error {
	return s.initializeSchema(db, freshDirs)
}
