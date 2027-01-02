package databasetest

import (
	"testing"

	"github.com/jackc/pgx/v5"
	"gorm.io/gorm"
)

// Trigger installs a row trigger in the test's private schema. The event
// and PL/pgSQL body are SQL fragments defined by the test. Call the returned
// function to restore normal writes before retrying an operation.
func Trigger(t testing.TB, db *gorm.DB, name, event, table, body string) func() {
	t.Helper()
	fn := pgx.Identifier{name}.Sanitize()
	relation := pgx.Identifier{table}.Sanitize()
	exec := func(sql string) {
		t.Helper()
		if err := db.Exec(sql).Error; err != nil {
			t.Fatal(err)
		}
	}
	exec("CREATE FUNCTION " + fn + "() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN " + body + "; END; $$")
	exec("CREATE TRIGGER " + fn + " " + event + " ON " + relation + " FOR EACH ROW EXECUTE FUNCTION " + fn + "()")
	return func() {
		t.Helper()
		exec("DROP TRIGGER " + fn + " ON " + relation)
		exec("DROP FUNCTION " + fn + "()")
	}
}
