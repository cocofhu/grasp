package database_test

import (
	"cmp"
	"database/sql"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/cocofhu/grasp/internal/config"
	"github.com/cocofhu/grasp/internal/database"
	"github.com/cocofhu/grasp/internal/databasetest"
	"gorm.io/gorm"
)

var updateSchemaSnapshot = flag.Bool("update", false, "update the database schema snapshots")

func TestSchemaSnapshot(t *testing.T) {
	for _, fixture := range []struct {
		driver  config.DatabaseDriver
		dsn     func(*testing.T) string
		queries schemaCatalog
	}{
		{config.DatabaseDriverSQLite, nil, sqliteSchemaCatalog},
		{config.DatabaseDriverMySQL, databasetest.MySQLDSN, mysqlSchemaCatalog},
		{config.DatabaseDriverPostgres, databasetest.PostgresDSN, postgresSchemaCatalog},
	} {
		t.Run(string(fixture.driver), func(t *testing.T) {
			root := t.TempDir()
			cfg := config.DatabaseConfig{Driver: fixture.driver}
			if fixture.dsn != nil {
				cfg.DSN = fixture.dsn(t)
			} else {
				cfg.Path = filepath.Join(root, "schema.db")
			}
			db, err := databasetest.OpenWithFiles(cfg, filepath.Join(root, "payloads"))
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() {
				if err := database.Close(db); err != nil {
					t.Error(err)
				}
			})

			snapshot := readSchemaSnapshot(t, db, fixture.queries)
			golden := filepath.Join("testdata", "schema", string(fixture.driver)+".golden")
			if *updateSchemaSnapshot {
				if err := os.WriteFile(golden, []byte(snapshot), 0o644); err != nil {
					t.Fatal(err)
				}
				return
			}
			want, err := os.ReadFile(golden)
			if err != nil {
				t.Fatal(err)
			}
			if string(want) != snapshot {
				t.Errorf("%s differs from a freshly initialized database\n%s", golden, schemaSnapshotDiff(string(want), snapshot))
			}
		})
	}
}

type schemaColumn struct {
	TableName    string
	Name         string
	DataType     string
	Nullable     bool
	DefaultValue sql.NullString
}

type schemaPrimaryKey struct {
	TableName   string
	Name        string
	KeyPosition int
}

type schemaIndexPart struct {
	TableName   string
	Name        string
	IsUnique    bool
	KeyPosition int
	KeyPart     string
	Predicate   string
}

type schemaCatalog struct {
	tables      string
	columns     string
	primaryKeys string
	indexes     string
}

func readSchemaSnapshot(t *testing.T, db *gorm.DB, catalog schemaCatalog) string {
	t.Helper()
	db = db.WithContext(t.Context())
	tables := schemaRows[string](t, db, catalog.tables)
	if len(tables) == 0 {
		t.Fatal("fresh schema contains no tables")
	}
	slices.Sort(tables)

	columns := make(map[string][]schemaColumn, len(tables))
	for _, column := range schemaRows[schemaColumn](t, db, catalog.columns) {
		columns[column.TableName] = append(columns[column.TableName], column)
	}
	primaryKeys := make(map[string][]schemaPrimaryKey, len(tables))
	for _, part := range schemaRows[schemaPrimaryKey](t, db, catalog.primaryKeys) {
		primaryKeys[part.TableName] = append(primaryKeys[part.TableName], part)
	}
	indexes := make(map[string][]schemaIndexPart, len(tables))
	for _, part := range schemaRows[schemaIndexPart](t, db, catalog.indexes) {
		indexes[part.TableName] = append(indexes[part.TableName], part)
	}

	var snapshot strings.Builder
	for i, table := range tables {
		if i > 0 {
			snapshot.WriteByte('\n')
		}
		fmt.Fprintf(&snapshot, "table %q\n", table)

		tableColumns := columns[table]
		slices.SortFunc(tableColumns, func(a, b schemaColumn) int { return strings.Compare(a.Name, b.Name) })
		for _, column := range tableColumns {
			value := "none"
			if column.DefaultValue.Valid {
				value = strconv.Quote(column.DefaultValue.String)
			}
			fmt.Fprintf(&snapshot, "  column %q type=%q nullable=%t default=%s\n", column.Name, column.DataType, column.Nullable, value)
		}

		key := primaryKeys[table]
		slices.SortFunc(key, func(a, b schemaPrimaryKey) int { return cmp.Compare(a.KeyPosition, b.KeyPosition) })
		if len(key) > 0 {
			parts := make([]string, 0, len(key))
			for _, part := range key {
				parts = append(parts, strconv.Quote(part.Name))
			}
			fmt.Fprintf(&snapshot, "  primary key (%s)\n", strings.Join(parts, ", "))
		}

		writeSchemaIndexes(&snapshot, indexes[table])
	}
	t.Logf("%d tables", len(tables))
	return snapshot.String()
}

func schemaRows[T any](t *testing.T, db *gorm.DB, query string) []T {
	t.Helper()
	var rows []T
	if err := db.Raw(query).Scan(&rows).Error; err != nil {
		t.Fatalf("read schema catalog: %v\n%s", err, query)
	}
	return rows
}

func writeSchemaIndexes(snapshot *strings.Builder, parts []schemaIndexPart) {
	slices.SortFunc(parts, func(a, b schemaIndexPart) int {
		return cmp.Or(strings.Compare(a.Name, b.Name), cmp.Compare(a.KeyPosition, b.KeyPosition))
	})
	for len(parts) > 0 {
		index := parts[0]
		columns := []string{strconv.Quote(index.KeyPart)}
		parts = parts[1:]
		for len(parts) > 0 && parts[0].Name == index.Name {
			columns = append(columns, strconv.Quote(parts[0].KeyPart))
			parts = parts[1:]
		}
		fmt.Fprintf(snapshot, "  index %q (%s) unique=%t", index.Name, strings.Join(columns, ", "), index.IsUnique)
		if index.Predicate != "" {
			fmt.Fprintf(snapshot, " predicate=%q", index.Predicate)
		}
		snapshot.WriteByte('\n')
	}
}

func schemaSnapshotDiff(want, got string) string {
	oldLines, newLines := strings.Split(want, "\n"), strings.Split(got, "\n")
	start := 0
	for start < len(oldLines) && start < len(newLines) && oldLines[start] == newLines[start] {
		start++
	}
	oldEnd, newEnd := len(oldLines), len(newLines)
	for oldEnd > start && newEnd > start && oldLines[oldEnd-1] == newLines[newEnd-1] {
		oldEnd--
		newEnd--
	}
	var diff strings.Builder
	fmt.Fprintf(&diff, "--- golden\n+++ fresh schema\n@@ line %d @@\n", start+1)
	for _, line := range oldLines[max(0, start-3):start] {
		fmt.Fprintf(&diff, " %s\n", line)
	}
	for _, line := range oldLines[start:oldEnd] {
		fmt.Fprintf(&diff, "-%s\n", line)
	}
	for _, line := range newLines[start:newEnd] {
		fmt.Fprintf(&diff, "+%s\n", line)
	}
	return diff.String()
}

var sqliteSchemaCatalog = schemaCatalog{
	tables: `
		SELECT name
		FROM sqlite_master
		WHERE type = 'table' AND name NOT GLOB 'sqlite_*'`,
	columns: `
		SELECT t.name AS table_name, col.name, col.type AS data_type,
		       col."notnull" = 0 AS nullable, col.dflt_value AS default_value
		FROM sqlite_master AS t
		JOIN pragma_table_info(t.name) AS col
		WHERE t.type = 'table' AND t.name NOT GLOB 'sqlite_*'`,
	primaryKeys: `
		SELECT t.name AS table_name, col.name, col.pk AS key_position
		FROM sqlite_master AS t
		JOIN pragma_table_info(t.name) AS col
		WHERE t.type = 'table' AND t.name NOT GLOB 'sqlite_*' AND col.pk > 0`,
	indexes: `
		SELECT t.name AS table_name, idx.name, idx."unique" AS is_unique, col.seqno AS key_position,
		       COALESCE(col.name, ddl.sql) AS key_part,
		       CASE WHEN idx.partial THEN ddl.sql ELSE '' END AS predicate
		FROM sqlite_master AS t
		JOIN pragma_index_list(t.name) AS idx
		JOIN pragma_index_info(idx.name) AS col
		LEFT JOIN sqlite_master AS ddl ON ddl.type = 'index' AND ddl.name = idx.name
		WHERE t.type = 'table' AND t.name NOT GLOB 'sqlite_*'`,
}

var mysqlSchemaCatalog = schemaCatalog{
	tables: `
		SELECT TABLE_NAME AS name
		FROM information_schema.TABLES
		WHERE TABLE_SCHEMA = DATABASE() AND TABLE_TYPE = 'BASE TABLE'`,
	columns: `
		SELECT TABLE_NAME AS table_name, COLUMN_NAME AS name, COLUMN_TYPE AS data_type,
		       IS_NULLABLE = 'YES' AS nullable, COLUMN_DEFAULT AS default_value
		FROM information_schema.COLUMNS
		WHERE TABLE_SCHEMA = DATABASE()`,
	primaryKeys: `
		SELECT TABLE_NAME AS table_name, COLUMN_NAME AS name, ORDINAL_POSITION AS key_position
		FROM information_schema.KEY_COLUMN_USAGE
		WHERE TABLE_SCHEMA = DATABASE() AND CONSTRAINT_NAME = 'PRIMARY'`,
	indexes: `
		SELECT TABLE_NAME AS table_name, INDEX_NAME AS name, NON_UNIQUE = 0 AS is_unique,
		       SEQ_IN_INDEX AS key_position,
		       CONCAT(COALESCE(COLUMN_NAME, EXPRESSION),
		              IF(SUB_PART IS NULL, '', CONCAT('(', SUB_PART, ')')),
		              IF(COLLATION = 'D', ' DESC', '')) AS key_part
		FROM information_schema.STATISTICS
		WHERE TABLE_SCHEMA = DATABASE()`,
}

var postgresSchemaCatalog = schemaCatalog{
	tables: `
		SELECT table_name AS name
		FROM information_schema.tables
		WHERE table_schema = current_schema() AND table_type = 'BASE TABLE'`,
	columns: `
		SELECT col.table_name, col.column_name AS name, format_type(attr.atttypid, attr.atttypmod) AS data_type,
		       col.is_nullable = 'YES' AS nullable, col.column_default AS default_value
		FROM information_schema.columns AS col
		JOIN pg_namespace AS ns ON ns.nspname = col.table_schema
		JOIN pg_class AS tbl ON tbl.relnamespace = ns.oid AND tbl.relname = col.table_name
		JOIN pg_attribute AS attr ON attr.attrelid = tbl.oid AND attr.attname = col.column_name
		WHERE col.table_schema = current_schema()`,
	primaryKeys: `
		SELECT col.table_name, col.column_name AS name, col.ordinal_position AS key_position
		FROM information_schema.table_constraints AS pk
		JOIN information_schema.key_column_usage AS col
		  ON col.constraint_schema = pk.constraint_schema AND col.constraint_name = pk.constraint_name
		 AND col.table_schema = pk.table_schema AND col.table_name = pk.table_name
		WHERE pk.table_schema = current_schema() AND pk.constraint_type = 'PRIMARY KEY'`,
	indexes: `
		SELECT defs.tablename AS table_name, defs.indexname AS name, idx.indisunique AS is_unique,
		       part.ordinal AS key_position,
		       CASE WHEN part.ordinal > idx.indnkeyatts THEN 'INCLUDE ' ELSE '' END
		           || pg_get_indexdef(idx.indexrelid, part.ordinal, false) AS key_part,
		       COALESCE(pg_get_expr(idx.indpred, idx.indrelid), '') AS predicate
		FROM pg_indexes AS defs
		JOIN pg_namespace AS ns ON ns.nspname = defs.schemaname
		JOIN pg_class AS rel ON rel.relnamespace = ns.oid AND rel.relname = defs.indexname
		JOIN pg_index AS idx ON idx.indexrelid = rel.oid
		CROSS JOIN LATERAL generate_series(1, idx.indnatts::integer) AS part(ordinal)
		WHERE defs.schemaname = current_schema()`,
}
