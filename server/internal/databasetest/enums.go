package databasetest

// postgresURLScheme identifies PostgreSQL URI aliases accepted for integration tests.
//
//grasp:enum
type postgresURLScheme string

const (
	postgresSchemeShort postgresURLScheme = "postgres"
	postgresSchemeLong  postgresURLScheme = "postgresql"
)
