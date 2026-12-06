package config

// OptionType reports the value syntax of a configuration option.
//
//grasp:enum
type OptionType string

const (
	optionURL          OptionType = "URL"
	optionIPCIDRList   OptionType = "IP/CIDR list"
	optionOriginList   OptionType = "origin list"
	optionKeyValueList OptionType = "key-value list"
	optionHostPort     OptionType = "host:port"
	optionInteger      OptionType = "integer"
	optionInt          OptionType = "int"
	optionString       OptionType = "string"
	optionEnum         OptionType = "enum"
	optionPath         OptionType = "path"
	optionImage        OptionType = "image"
	optionBoolean      OptionType = "boolean"
	optionDuration     OptionType = "duration"
)

// DatabaseDriver selects the GORM database dialect.
//
//grasp:enum
type DatabaseDriver string

const (
	DatabaseDriverUnset    DatabaseDriver = ""
	DatabaseDriverSQLite   DatabaseDriver = "sqlite"
	DatabaseDriverMySQL    DatabaseDriver = "mysql"
	DatabaseDriverPostgres DatabaseDriver = "postgres"
)
