package database

import (
	"cmp"
	"database/sql"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"gorm.io/gorm"

	config "github.com/cocofhu/grasp/plugins/storage/settings"
	"github.com/cocofhu/grasp/plugins/storage/sqlutil"
)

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

// A snapshot has one canonical block per table. The checked-in catalogs
// are the same contracts used for bootstrap, deployment checks and tests.
type snapshot map[string]string

func (s snapshot) String() string {
	var blocks []string
	for _, table := range s {
		blocks = append(blocks, table)
	}
	slices.Sort(blocks)
	return strings.Join(blocks, "\n")
}

func readSchemaSnapshot(db *gorm.DB) (snapshot, error) {
	var catalog schemaCatalog
	switch db.Name() {
	case sqlutil.SQLiteDialect:
		catalog = sqliteSchemaCatalog
	case string(config.DatabaseDriverMySQL):
		catalog = mysqlSchemaCatalog
	case string(config.DatabaseDriverPostgres):
		catalog = postgresSchemaCatalog
	default:
		return nil, fmt.Errorf("unsupported database driver %q", db.Name())
	}

	var tables []string
	var fields []schemaColumn
	var keys []schemaPrimaryKey
	var parts []schemaIndexPart
	for _, query := range []struct {
		sql  string
		rows any
	}{
		{catalog.tables, &tables},
		{catalog.columns, &fields},
		{catalog.primaryKeys, &keys},
		{catalog.indexes, &parts},
	} {
		if err := db.Raw(query.sql).Scan(query.rows).Error; err != nil {
			return nil, fmt.Errorf("inspect database schema: %w", err)
		}
	}

	columns := make(map[string][]schemaColumn, len(tables))
	for _, column := range fields {
		columns[column.TableName] = append(columns[column.TableName], column)
	}
	primaryKeys := make(map[string][]schemaPrimaryKey, len(tables))
	for _, part := range keys {
		primaryKeys[part.TableName] = append(primaryKeys[part.TableName], part)
	}
	indexes := make(map[string][]schemaIndexPart, len(tables))
	for _, part := range parts {
		indexes[part.TableName] = append(indexes[part.TableName], part)
	}

	result := make(snapshot, len(tables))
	for _, table := range tables {
		var snapshot strings.Builder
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
		result[table] = snapshot.String()
	}
	return result, nil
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

var sqliteSchemaCatalog = schemaCatalog{
	tables: `
		SELECT name
		FROM sqlite_master
		WHERE type IN ('table','view') AND name NOT GLOB 'sqlite_*'`,
	columns: `
		SELECT t.name AS table_name, col.name, col.type AS data_type,
		       col."notnull" = 0 AS nullable, col.dflt_value AS default_value
		FROM sqlite_master AS t
		JOIN pragma_table_xinfo(t.name) AS col
		WHERE t.type = 'table' AND t.name NOT GLOB 'sqlite_*'`,
	primaryKeys: `
		SELECT t.name AS table_name, col.name, col.pk AS key_position
		FROM sqlite_master AS t
		JOIN pragma_table_xinfo(t.name) AS col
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
		WHERE TABLE_SCHEMA = DATABASE()`,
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
		WHERE table_schema = current_schema()`,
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
