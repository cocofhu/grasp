package database

import (
	"embed"
	"encoding/json"
	"fmt"
	"slices"

	"gorm.io/gorm"
)

//go:embed testdata/schema/*.json
var contracts embed.FS

// The gateway owns only two tables. Keep the table definitions and index
// definitions in the snapshot, excluding database names and row counters.
type catalog map[string][]string

func readCatalog(db *gorm.DB) (catalog, error) {
	var query string
	switch db.Name() {
	case "sqlite":
		query = `SELECT tbl_name AS table_name, sql AS definition
			FROM sqlite_master WHERE name NOT GLOB 'sqlite_*' AND sql IS NOT NULL`
	case "mysql":
		query = `SELECT TABLE_NAME AS table_name, TABLE_TYPE AS definition
			FROM information_schema.TABLES WHERE TABLE_SCHEMA = DATABASE()
			UNION ALL
			SELECT TABLE_NAME, CONCAT_WS(' ', 'column', COLUMN_NAME, COLUMN_TYPE, IS_NULLABLE,
				COALESCE(COLUMN_DEFAULT, '<null>'), EXTRA)
			FROM information_schema.COLUMNS WHERE TABLE_SCHEMA = DATABASE()
			UNION ALL
			SELECT TABLE_NAME, CONCAT_WS(' ', 'index', INDEX_NAME, NON_UNIQUE, SEQ_IN_INDEX,
				COLUMN_NAME, EXPRESSION, SUB_PART, COLLATION)
			FROM information_schema.STATISTICS WHERE TABLE_SCHEMA = DATABASE()`
	case "postgres":
		query = `SELECT table_name, table_type AS definition
			FROM information_schema.tables WHERE table_schema = current_schema()
			UNION ALL
			SELECT table_name, concat_ws(' ', 'column', column_name, data_type, character_maximum_length,
				is_nullable, coalesce(column_default, '<null>'))
			FROM information_schema.columns WHERE table_schema = current_schema()
			UNION ALL
			SELECT tablename, replace(indexdef, ' ON ' || quote_ident(schemaname) || '.', ' ON ')
			FROM pg_indexes WHERE schemaname = current_schema()`
	default:
		return nil, fmt.Errorf("unsupported database driver %q", db.Name())
	}
	var rows []struct{ TableName, Definition string }
	if err := db.Raw(query).Scan(&rows).Error; err != nil {
		return nil, fmt.Errorf("inspect gateway schema: %w", err)
	}
	tables := make(catalog)
	for _, row := range rows {
		tables[row.TableName] = append(tables[row.TableName], row.Definition)
	}
	for _, definitions := range tables {
		slices.Sort(definitions)
	}
	return tables, nil
}

func checkCatalog(db *gorm.DB) (catalog, error) {
	actual, err := readCatalog(db)
	if err != nil {
		return nil, err
	}
	if len(actual) > 0 && actual[bootstrap{}.TableName()] == nil {
		for name := range actual {
			return nil, fmt.Errorf("an empty sandbox-gateway database is required, found %q", name)
		}
	}
	data, err := contracts.ReadFile("testdata/schema/" + db.Name() + ".json")
	if err != nil {
		return nil, err
	}
	var expected catalog
	if err := json.Unmarshal(data, &expected); err != nil {
		return nil, err
	}
	for name, definition := range actual {
		if !slices.Equal(definition, expected[name]) {
			return nil, fmt.Errorf("unexpected gateway database structure for %q", name)
		}
	}
	return actual, nil
}
