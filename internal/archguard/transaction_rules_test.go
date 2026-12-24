package archguard

import (
	"fmt"
	"go/ast"
	"go/constant"
	"go/token"
	"go/types"
	"maps"
	"slices"
	"strings"

	"golang.org/x/tools/go/cfg"
)

const (
	gormDBType           = "gorm.io/gorm.DB"
	databasePackage      = "github.com/cocofhu/grasp/plugins/storage/database"
	databaseHandle       = databasePackage + ".Handle"
	transactionRule rule = "transactions"
	storeFieldRule  rule = "storage fields"
)

func gormDBPointer(typ types.Type) bool {
	if typ == nil {
		return false
	}
	ptr, ok := typ.Underlying().(*types.Pointer)
	if !ok {
		return false
	}
	named, ok := types.Unalias(ptr.Elem()).(*types.Named)
	return ok && typeID(named) == gormDBType
}

func gormDBMethod(fn *types.Func) bool {
	if fn == nil || fn.Pkg() == nil || fn.Pkg().Path() != "gorm.io/gorm" {
		return false
	}
	receiver := fn.Signature().Recv()
	return receiver != nil && gormDBPointer(receiver.Type())
}

// callSite uses declaration identity and separates a method expression's
// explicit receiver from its arguments.
func callSite(info *types.Info, call *ast.CallExpr) (fn *types.Func, receiver ast.Expr, args []ast.Expr) {
	callee := ast.Unparen(call.Fun)
	for {
		switch instance := callee.(type) {
		case *ast.IndexExpr:
			callee = ast.Unparen(instance.X)
		case *ast.IndexListExpr:
			callee = ast.Unparen(instance.X)
		default:
			goto resolved
		}
	}
resolved:
	args = call.Args
	switch callee := callee.(type) {
	case *ast.Ident:
		fn, _ = info.Uses[callee].(*types.Func)
	case *ast.SelectorExpr:
		fn, _ = info.Uses[callee.Sel].(*types.Func)
		if choice := info.Selections[callee]; choice != nil {
			switch choice.Kind() {
			case types.MethodVal:
				receiver = callee.X
			case types.MethodExpr:
				receiver, args = args[0], args[1:]
			}
		}
	}
	return fn, receiver, args
}

func databaseWithTx(fn *types.Func) bool {
	return fn != nil && fn.Pkg() != nil && fn.Pkg().Path() == databasePackage && fn.Name() == "WithTx" && fn.Signature().Recv() == nil
}

func databaseHandleFor(fn *types.Func) bool {
	return fn != nil && fn.Pkg() != nil && fn.Pkg().Path() == databasePackage && fn.Name() == "For" &&
		fn.Signature().Recv() != nil && typeID(fn.Signature().Recv().Type()) == databaseHandle
}

type transactionValue uint8

const (
	transactionDB transactionValue = 1 << iota
	transactionContext
)

type transactionValues map[types.Object]transactionValue

func (values transactionValues) merge(incoming transactionValues) bool {
	changed := false
	for variable, value := range incoming {
		if union := values[variable] | value; union != values[variable] {
			values[variable] = union
			changed = true
		}
	}
	return changed
}

func (values transactionValues) expression(info *types.Info, expr ast.Expr) transactionValue {
	switch expr := ast.Unparen(expr).(type) {
	case *ast.Ident:
		return values[info.ObjectOf(expr)]
	case *ast.CallExpr:
		fn, receiver, args := callSite(info, expr)
		if databaseWithTx(fn) && values.expression(info, args[1])&transactionDB != 0 {
			return transactionContext
		}
		if databaseHandleFor(fn) && values.expression(info, args[0])&transactionContext != 0 {
			return transactionDB
		}
		if gormDBMethod(fn) && gormDBPointer(info.TypeOf(expr)) && values.expression(info, receiver)&transactionDB != 0 {
			return transactionDB
		}
	}
	return 0
}

func (values transactionValues) assign(info *types.Info, names []*ast.Ident, expressions []ast.Expr) {
	assigned := make(transactionValues)
	for index, name := range names {
		if name == nil || name.Name == "_" {
			continue
		}
		var value transactionValue
		if len(names) == len(expressions) {
			value = values.expression(info, expressions[index])
		}
		assigned[info.ObjectOf(name)] = value
	}
	for variable, value := range assigned {
		if value == 0 {
			delete(values, variable)
		} else {
			values[variable] = value
		}
	}
}

func (values transactionValues) update(info *types.Info, node ast.Node) {
	switch node := node.(type) {
	case *ast.AssignStmt:
		names := make([]*ast.Ident, len(node.Lhs))
		for index, lhs := range node.Lhs {
			names[index], _ = lhs.(*ast.Ident)
		}
		values.assign(info, names, node.Rhs)
	case *ast.ValueSpec:
		values.assign(info, node.Names, node.Values)
	}
}

type transactionScan struct {
	root     string
	fileSet  *token.FileSet
	info     *types.Info
	from     string
	owners   ownership
	byType   map[string]string
	bySQL    map[string]string
	involved map[string]bool
}

func (s transactionScan) addTable(table string) {
	if owner := s.owners.tables[table]; owner != "" {
		s.involved[owner] = true
	}
}

func transactionLiteral(args []ast.Expr) *ast.FuncLit {
	if len(args) == 0 {
		return nil
	}
	literal, _ := ast.Unparen(args[0]).(*ast.FuncLit)
	return literal
}

func (s transactionScan) visitCall(call *ast.CallExpr, values transactionValues) {
	fn, receiver, args := callSite(s.info, call)
	if fn == nil {
		return
	}
	if gormDBMethod(fn) {
		for _, arg := range args {
			s.addTable(s.byType[typeID(s.info.TypeOf(arg))])
		}
		if fn.Name() == "Table" && len(args) != 0 {
			if value := s.info.Types[args[0]].Value; value != nil && value.Kind() == constant.String {
				s.addTable(s.bySQL[constant.StringVal(value)])
			}
		}
		// GORM transactions started on this handle use savepoints within it.
		if fn.Name() == "Transaction" && values.expression(s.info, receiver)&transactionDB != 0 {
			if literal := transactionLiteral(args); literal != nil {
				s.scan(literal, maps.Clone(values))
			}
		}
		return
	}
	if databaseWithTx(fn) || databaseHandleFor(fn) {
		return
	}
	owner := s.owners.files[within(s.root, s.fileSet.Position(fn.Pos()).Filename)]
	if owner != "" && owner != s.from {
		for _, arg := range args {
			if values.expression(s.info, arg) != 0 {
				s.involved[owner] = true
				return
			}
		}
	}
}

// scan follows transaction values across local assignments and branch joins.
// Calls elsewhere contribute their declaring module when passed those values.
func (s transactionScan) scan(lit *ast.FuncLit, initial transactionValues) {
	if params := lit.Type.Params.List; len(params) > 0 && gormDBPointer(s.info.TypeOf(params[0].Type)) && len(params[0].Names) > 0 {
		initial[s.info.Defs[params[0].Names[0]]] = transactionDB
	}
	graph := cfg.New(lit.Body, func(*ast.CallExpr) bool { return true })
	entry := graph.Blocks[0]
	inputs := map[*cfg.Block]transactionValues{entry: initial}
	pending := []*cfg.Block{entry}
	for len(pending) > 0 {
		block := pending[0]
		pending = pending[1:]
		values := maps.Clone(inputs[block])
		for _, statement := range block.Nodes {
			ast.Inspect(statement, func(node ast.Node) bool {
				switch node := node.(type) {
				case *ast.FuncLit:
					return false
				case *ast.CallExpr:
					s.visitCall(node, values)
				case *ast.CompositeLit:
					s.addTable(s.byType[typeID(s.info.TypeOf(node))])
				}
				return true
			})
			values.update(s.info, statement)
		}
		for _, successor := range block.Succs {
			if previous, ok := inputs[successor]; !ok {
				inputs[successor] = maps.Clone(values)
				pending = append(pending, successor)
			} else if previous.merge(values) {
				pending = append(pending, successor)
			}
		}
	}
}

func (m manifest) transactionFindings(filename string, file *ast.File, scan transactionScan) []finding {
	var findings []finding
	for _, decl := range file.Decls {
		var scope ast.Node
		var key string
		switch decl := decl.(type) {
		case *ast.FuncDecl:
			if decl.Body == nil {
				continue
			}
			scope = decl.Body
			key = filename + "#" + declarationName(scan.info.Defs[decl.Name].(*types.Func))
		case *ast.GenDecl:
			if decl.Tok != token.VAR {
				continue
			}
			scope = decl
		default:
			continue
		}
		if key != "" && m.Modules[scan.from].Layer == "app" && slices.Contains(m.UnitsOfWork, key) {
			continue
		}
		ast.Inspect(scope, func(node ast.Node) bool {
			call, ok := node.(*ast.CallExpr)
			if !ok {
				return true
			}
			target, _, args := callSite(scan.info, call)
			if !gormDBMethod(target) || target.Name() != "Transaction" {
				return true
			}
			if lit := transactionLiteral(args); lit != nil {
				scan.involved = make(map[string]bool)
				scan.scan(lit, make(transactionValues))
				if len(scan.involved) > 1 {
					findings = append(findings, finding{
						rule: transactionRule, key: key,
						location: fmt.Sprintf("%s:%d", filename, scan.fileSet.Position(call.Pos()).Line),
						detail: fmt.Sprintf("transaction involves %s; use a registered app-layer unit of work",
							strings.Join(slices.Sorted(maps.Keys(scan.involved)), ", ")),
					})
				}
			}
			return true
		})
	}
	return findings
}

func internalStorageFile(filename string) bool {
	parts := strings.Split(filename, "/")
	return len(parts) >= 4 && (parts[0] == "plugins" || parts[0] == "internal") &&
		slices.Contains(parts[2:len(parts)-1], "internal")
}

func storageFieldFindings(filename string, file *ast.File, files *token.FileSet, info *types.Info) []finding {
	if !internalStorageFile(filename) {
		return nil
	}
	names := make(map[*ast.StructType]string)
	var findings []finding
	ast.Inspect(file, func(node ast.Node) bool {
		switch node := node.(type) {
		case *ast.TypeSpec:
			if structure, ok := node.Type.(*ast.StructType); ok {
				names[structure] = node.Name.Name
			}
		case *ast.StructType:
			name := names[node]
			if name == "" {
				name = fmt.Sprintf("struct@%d", files.Position(node.Pos()).Line)
			}
			fields := info.TypeOf(node).(*types.Struct)
			for i := range fields.NumFields() {
				field := fields.Field(i)
				if gormDBPointer(field.Type()) {
					member := name + "." + field.Name()
					findings = append(findings, finding{
						rule: storeFieldRule, key: filename + "#" + member,
						location: fmt.Sprintf("%s:%d", filename, files.Position(field.Pos()).Line),
						detail:   fmt.Sprintf("%s holds *gorm.DB; use database.Handle", member),
					})
				}
			}
		}
		return true
	})
	return findings
}
