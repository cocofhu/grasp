package dbtest

import (
	"os"
	"testing"

	"github.com/jackc/pgx/v5"
)

func TestPostgresIsolatesRunnerConnectionsAndCleansUp(t *testing.T) {
	parent, conn := Postgres(t)
	ctx := t.Context()
	if _, err := conn.Exec(ctx, "CREATE TABLE fixture (id int)"); err != nil {
		t.Fatal(err)
	}
	var schema string
	t.Run("second runner", func(t *testing.T) {
		cfg, setup := Postgres(t)
		ctx := t.Context()
		if err := setup.QueryRow(ctx, "SELECT current_schema()").Scan(&schema); err != nil {
			t.Fatal(err)
		}
		runner, err := pgx.Connect(ctx, cfg.DSN)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = runner.Close(ctx) }()
		var current string
		var isolated bool
		if err := runner.QueryRow(ctx, "SELECT current_schema(), to_regclass('fixture') IS NULL").Scan(&current, &isolated); err != nil {
			t.Fatal(err)
		}
		if current != schema || !isolated {
			t.Fatal("runner connection escaped its private schema")
		}
	})
	var dropped bool
	if err := conn.QueryRow(ctx, "SELECT to_regnamespace($1) IS NULL", schema).Scan(&dropped); err != nil {
		t.Fatal(err)
	}
	if !dropped || os.Getenv("SBGW_DB_DSN") != parent.DSN {
		t.Fatal("nested fixture left a schema or changed the original runner DSN")
	}
}
