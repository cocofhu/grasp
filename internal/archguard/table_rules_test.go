package archguard

import (
	"go/ast"
	"go/constant"
	"go/types"
	"regexp"
	"strings"
)

// sqlTables looks only at the SQL argument of a known database operation.
// Binding values, similarly named methods on other types and dynamic SQL do
// not establish a table dependency. Go resolves named and folded constants.
func sqlTables(info *types.Info, fn *types.Func, args []ast.Expr) []string {
	if fn == nil || fn.Pkg() == nil || len(args) == 0 {
		return nil
	}
	params := fn.Signature().Params()
	index := 0
	switch fn.Pkg().Path() {
	case "gorm.io/gorm":
		switch fn.Name() {
		case "Table", "Joins", "InnerJoins", "Raw", "Expr", "Select", "Where", "Not", "Or", "Having", "Group", "Order":
		case "Exec":
			// The generic GORM API takes a context before the SQL string.
			if params.Len() > 0 && typeID(params.At(0).Type()) == "context.Context" {
				index = 1
			}
		case "First", "Last", "Take", "Find", "Delete", "FirstOrInit", "FirstOrCreate":
			index = 1
		default:
			return nil
		}
	case "database/sql":
		switch fn.Name() {
		case "Query", "QueryRow", "Prepare", "Exec":
		case "QueryContext", "QueryRowContext", "PrepareContext", "ExecContext":
			index = 1
		default:
			return nil
		}
		// Methods on prepared statements only accept bindings.
		if params.Len() <= index || params.At(index).Type() != types.Typ[types.String] {
			return nil
		}
	default:
		return nil
	}
	if len(args) <= index {
		return nil
	}
	value := info.Types[args[index]].Value
	if value == nil || value.Kind() != constant.String {
		return nil
	}
	query := constant.StringVal(value)
	if fn.Name() == "Table" {
		query = "FROM " + query
	}
	return referencedTables(query)
}

// Recognize static table targets in SQL fragments, including nested selects.
// Preserve placeholders and parentheses so a derived table's alias cannot
// be mistaken for a direct read of the table with that name.
var sqlToken = regexp.MustCompile(
	`(?s)--[^\r\n]*|/\*.*?\*/` + // comments
		`|'(?:''|[^'])*'` + // quoted text
		`|"(?:""|[^"])*"|\x60[^\x60]*\x60|\[[^\]]*\]` + // quoted identifiers
		`|[\w$]+|\S`,
)

func referencedTables(query string) []string {
	tokens := sqlToken.FindAllString(query, -1)
	words := tokens[:0]
	for _, token := range tokens {
		if !strings.HasPrefix(token, "--") && !strings.HasPrefix(token, "/*") {
			words = append(words, token)
		}
	}
	var names []string
	for i := 0; i+1 < len(words); i++ {
		switch strings.ToUpper(words[i]) {
		case "FROM", "JOIN", "INTO", "UPDATE":
			i++
			for i+2 < len(words) && words[i+1] == "." {
				i += 2
			}
			if name := words[i]; name != "?" && name != "(" {
				names = append(names, strings.ToLower(strings.Trim(name, "\"`[]")))
			}
		}
	}
	return names
}
