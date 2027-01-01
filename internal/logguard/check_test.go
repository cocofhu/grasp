// Package logguard verifies production logging without starting either service.
package logguard

import (
	"fmt"
	"go/ast"
	"go/format"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
)

const (
	session = "plugins/agent-loop/execution/session/"
	gateway = "sandbox-gateway/gateway/internal/"
)

// Every listed call is a boundary, including ones which delegate the actual
// logger to another package. Checking only Msg would miss a deleted caller.
var required = map[string]int{
	"plugins/http/router/router.go#Router:errorLogger":                             1,
	"plugins/projects/workspaces/spaces.go#prepare:recordSnapshot":                 1,
	"plugins/http/router/router.go#platform:errorLogger":                           1,
	"plugins/http/router/request_log.go#requestLogger:logCompletion":               1,
	"plugins/http/handlers/conversation.go#StartConversationTurn:QueueTurnContext": 1,
	session + "creation_log.go#Create:record":                                      1,
	session + "creation_log.go#reserveSession:record":                              1,
	session + "create.go#resolveSessionLocation:rejectCreate":                      2,
	session + "create.go#manualWorkspace:rejectCreate":                             1,
	session + "create.go#sideWorkspace:rejectCreate":                               1,
	session + "create.go#existingSession:rejectCreate":                             1,
	session + "queue.go#QueueTurnContext:recordAdmission":                          1,
	session + "turn_worker.go#execute:recordExecution":                             2,
	session + "turn_worker.go#observeTurn:recordExecution":                         1,
	session + "turn_worker.go#commitResult:recordDelivery":                         1,
	session + "turn_dispatch.go#prepareDispatch:recordExecution":                   1,
	session + "turn_delivery.go#deliverReceipt:recordDelivery":                     1,
	"plugins/projects/workspaces/snapshot.go#prepareSnapshot:recordSnapshot":       3,
	"plugins/sandbox/gateway/services.go#openService:recordDial":                   1,
	"plugins/sandbox/gateway/turn.go#DialTurn:recordDial":                          1,
	gateway + "api/router.go#NewControlRouter:requestLogger":                       1,
	gateway + "service/forward.go#ServeStream:serve":                               1,
	gateway + "service/forward.go#ServeForward:serve":                              1,
	gateway + "service/recovery.go#StartPrepared:recordProvider":                   1,
	gateway + "service/recovery.go#dispatchCreate:recordProvider":                  1,
}

type audit struct {
	calls             map[string]int
	reports           []string
	sites, operations []string
}

func TestBusinessLogPolicy(t *testing.T) {
	a := audit{calls: make(map[string]int)}
	root := filepath.Join("..", "..")
	for _, tree := range []string{"cmd/grasp", "kernel", "plugins", "sandbox-gateway/link", "sandbox-gateway/gateway"} {
		err := filepath.WalkDir(filepath.Join(root, tree), func(path string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if d.IsDir() && slices.Contains([]string{"vendor", "node_modules", "testdata", ".git"}, d.Name()) {
				return filepath.SkipDir
			}
			if d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
				return nil
			}
			data, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			name, err := filepath.Rel(root, path)
			if err != nil {
				return err
			}
			return a.scan(filepath.ToSlash(name), data)
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	for _, r := range a.reports {
		t.Error(r)
	}
	for key, want := range required {
		if n := a.calls[key]; n != want {
			t.Errorf("%s: expected %d logging calls, found %d", key, want, n)
		}
	}
	for event, tests := range businessEvents {
		if len(tests) == 0 || !slices.ContainsFunc(a.sites, func(site string) bool { return strings.Contains(site, `Str("event", "`+event+`")`) }) {
			t.Errorf("business event %q must have a production site and contract tests", event)
		}
	}
	compare(t, "sites", a.sites)
	compare(t, "operations", a.operations)
}

// Rows include multiplicity. Moving or removing a diagnostic cannot cancel out
// a missing event in a different operation with the same message.
func compare(t *testing.T, name string, rows []string) {
	t.Helper()
	slices.Sort(rows)
	file := "testdata/" + name + ".tsv"
	data, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	diff := make(map[string]int)
	for line := range strings.SplitSeq(strings.TrimSuffix(string(data), "\n"), "\n") {
		diff[line]--
	}
	for _, line := range rows {
		diff[line]++
	}
	for row, delta := range diff {
		if delta > 0 {
			t.Errorf("unregistered %s (review logging policy and add a contract test): %s", name, row)
		}
		if delta < 0 {
			t.Errorf("missing %s (restore the event or retire its contract): %s", name, row)
		}
	}
}

func source(n ast.Node) string {
	var s strings.Builder
	if err := format.Node(&s, token.NewFileSet(), n); err != nil {
		panic(err)
	}
	return strings.ReplaceAll(strings.ReplaceAll(s.String(), "\n", " "), "\t", " ")
}

func literal(e ast.Expr) string {
	if b, ok := e.(*ast.BasicLit); ok && b.Kind == token.STRING {
		v, _ := strconv.Unquote(b.Value)
		return v
	}
	return ""
}

type scope struct {
	path, fn, receiver, logger string
}

func (s scope) creation() bool {
	return s.path == session+"create.go" || strings.HasPrefix(s.path, session) && s.receiver == "creationAttempt" && s.fn != "rejectCreate"
}

func (s scope) request() bool {
	switch {
	case strings.HasPrefix(s.path, "plugins/http/handlers/"), strings.HasPrefix(s.path, "plugins/identity/accounts/httpapi/"),
		strings.HasPrefix(s.path, gateway+"api/"), s.path == gateway+"service/forward.go", s.path == "plugins/projects/workspaces/snapshot.go":
		return true
	case strings.HasPrefix(s.path, session):
		return s.creation() || strings.HasSuffix(s.path, "_log.go") || s.fn == "QueueTurnContext" || s.fn == "retryTurnStore"
	}
	return false
}

func (s scope) businessMethod(fn *ast.FuncDecl) bool {
	if !fn.Name.IsExported() || !(strings.HasSuffix(s.receiver, "Service") || s.receiver == "GatewayClient") {
		return false
	}
	if fn.Type.Results == nil {
		return true
	}
	for _, result := range fn.Type.Results.List {
		if source(result.Type) == "error" {
			return true
		}
	}
	return false
}

func (a *audit) scan(path string, data []byte) error {
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, path, data, parser.SkipObjectResolution)
	if err != nil {
		return err
	}
	logger := "log"
	for _, imp := range file.Imports {
		if literal(imp.Path) == "github.com/rs/zerolog/log" && imp.Name != nil {
			logger = imp.Name.Name
		}
	}
	for _, decl := range file.Decls {
		s := scope{path: path, fn: "<init>", logger: logger}
		if fn, ok := decl.(*ast.FuncDecl); ok {
			s.fn = fn.Name.Name
			if fn.Recv != nil {
				s.receiver = strings.TrimPrefix(source(fn.Recv.List[0].Type), "*")
			}
			if s.businessMethod(fn) {
				a.operations = append(a.operations, path+"\t"+s.receiver+"."+s.fn)
			}
		}
		a.inspect(s, decl, fset)
	}
	return nil
}

func (a *audit) inspect(s scope, decl ast.Decl, fset *token.FileSet) {
	// The nested-repository response already has its own registered code.
	// Only exempt that status argument, never the message or its parameters.
	var specific token.Pos
	var covered token.Pos
	ast.Inspect(decl, func(n ast.Node) bool {
		if n == nil {
			return true
		}
		report := func(msg string) { a.reports = append(a.reports, fmt.Sprintf("%s: %s", fset.Position(n.Pos()), msg)) }
		if s.creation() && n.Pos() != specific && conflict(n) {
			report("creation conflict without rejectCreate(reason, ...)")
		}
		c, ok := n.(*ast.CallExpr)
		if !ok {
			return true
		}
		method, receiver := callee(c)
		if method == "conversationErrParams" && len(c.Args) == 5 && source(c.Args[1]) == "projectscodes.WorkspaceNestedRepository" &&
			source(c.Args[0]) == "http.StatusConflict" {
			specific = c.Args[0].(*ast.SelectorExpr).Sel.Pos()
		}
		key := s.path + "#" + s.fn + ":" + method
		if required[key] > 0 {
			a.calls[key]++
		}
		if issue := s.issue(c, method, receiver); issue != "" {
			report(issue)
		}
		// A split event often sets fields in statements before ev.Msg(...).
		// Keep these separate sites under review as well.
		if c.Pos() >= covered && s.site(c, method, key, receiver) {
			a.sites = append(a.sites, s.path+"#"+s.fn+"\t"+source(c))
			covered = c.End()
		}
		return true
	})
}

func callee(c *ast.CallExpr) (string, string) {
	switch fun := c.Fun.(type) {
	case *ast.Ident:
		return fun.Name, ""
	case *ast.SelectorExpr:
		if id, ok := fun.X.(*ast.Ident); ok {
			return fun.Sel.Name, id.Name
		}
		return fun.Sel.Name, ""
	}
	return "", ""
}

func conflict(n ast.Node) bool {
	switch v := n.(type) {
	case *ast.Ident:
		return v.Name == "StatusConflict" || v.Name == "RequestConflict"
	case *ast.BasicLit:
		return v.Kind == token.INT && v.Value == "409"
	}
	return false
}

func (s scope) site(c *ast.CallExpr, method, key, receiver string) bool {
	switch method {
	case "Msg", "SaveErr", "WarnErr", "rejectCreate":
		return true
	case "Str", "Strs":
		return len(c.Args) == 2
	case "persist":
		return strings.HasPrefix(s.path, gateway+"service/")
	case "Error":
		return receiver == "slog"
	}
	return strings.HasPrefix(method, "record") && required[key] > 0
}

func (s scope) issue(c *ast.CallExpr, method, receiver string) string {
	if method == "rejectCreate" && (len(c.Args) != 2 || !slices.Contains(strings.Fields("workspaceNotReady sourceProjectMismatch parentUnavailable snapshotUnavailable creationKeyConflict"), source(c.Args[0]))) {
		return "missing registered creation reason"
	}
	if receiver == s.logger && s.request() {
		if slices.Contains(strings.Fields("Debug Info Warn Error Trace With WithLevel Err Fatal Panic Log"), method) {
			return "request log must use log.Ctx with the request context"
		}
		if method == "Ctx" && len(c.Args) == 1 && strings.HasPrefix(source(c.Args[0]), "context.") {
			return "detached request logger"
		}
	}
	if receiver == "gin" && (method == "Recovery" || method == "Default" || method == "Logger") {
		return "use the redacted HTTP middleware"
	}
	if (receiver == s.logger || receiver == "fmt" && !strings.HasPrefix(s.path, "cmd/grasp/")) && strings.HasPrefix(method, "Print") {
		return "use structured logging"
	}
	if receiver == "slog" && s.path != "kernel/i18n/catalog.go" {
		return "use the application logger"
	}
	if _, selector := c.Fun.(*ast.SelectorExpr); selector {
		return checkCall(s.path, s.fn, c, method)
	}
	return ""
}
