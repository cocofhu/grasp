package logguard

import (
	_ "embed"
	"encoding/json"
	"go/ast"
	"slices"
	"strings"
	"testing"
)

// Positive vocabulary for text. A new string field must have an explicit
// meaning. Free-form blobs and rendering an error as a message are prohibited.
var textFields = strings.Fields(`
action archive backend channel component config_path connection container credential_ref db_driver db_host db_name
default_image default_pool driver error_code error_kind error_type event from gate_file guest hop host_key id image
interval journal listen method mode name namespace on_expiry op_id operation operation_id outcome path previous_ref
profiles public_host reason ref report_id repository request_id reservation_ref sandbox_id sandbox_ref session_ref
signal space spaceId sqlstate stack stage state status step stop strategy svc sweep target target_ref task
to turn turn_id type version`)

// Both the source checker and the CI test runner consume this catalog.
//
//go:embed testdata/events.json
var catalog []byte

var businessEvents = func() map[string][]string {
	var events map[string][]string
	if err := json.Unmarshal(catalog, &events); err != nil {
		panic(err)
	}
	return events
}()

func checkCall(path, fn string, c *ast.CallExpr, method string) string {
	switch method {
	case "Msg", "SaveErr", "WarnErr", "persist":
		return messageIssue(path, fn, c, method)
	case "Str", "Strs":
		return textIssue(path, c)
	default:
		return payloadIssue(c, method)
	}
}

func messageIssue(path, fn string, c *ast.CallExpr, method string) string {
	switch method {
	case "Msg":
		if path == gateway+"logging/logging.go" && fn == "sideEffect" && len(c.Args) == 1 && source(c.Args[0]) == "msg" {
			return ""
		}
		if len(c.Args) != 1 || literal(c.Args[0]) == "" {
			return "message must be a fixed string"
		}
	case "SaveErr", "WarnErr":
		if len(c.Args) < 2 || literal(c.Args[1]) == "" && !(path == gateway+"service/service.go" && fn == "persist" && source(c.Args[1]) == "msg") {
			return "side effect log must have a fixed message"
		}
	case "persist":
		if strings.HasPrefix(path, gateway+"service/") && len(c.Args) == 3 && literal(c.Args[2]) == "" {
			return "persistence message must be a fixed string"
		}
	}
	return ""
}

func payloadIssue(c *ast.CallExpr, method string) string {
	switch method {
	case "Msgf", "MsgFunc", "RawJSON", "RawCBOR", "Stringer", "StrsFunc":
		return "unsafe logging method " + method
	case "Interface", "Any", "Bytes", "Dict", "Object", "Array", "Hex", "AnErr", "Errs", "Stringers":
		if len(c.Args) >= 2 {
			return "unreviewed logging payload via " + method
		}
	case "Fields":
		if source(c.Fun) != "strings.Fields" && source(c.Fun) != "bytes.Fields" {
			return "unreviewed logging payload via Fields"
		}
	case "EmbedObject", "Stack", "Send":
		if method != "Send" || len(c.Args) == 0 {
			return "unsafe logging method " + method
		}
	case "Func":
		if len(c.Args) > 0 {
			return "unreviewed logging payload via Func"
		}
	}
	return ""
}

func textIssue(path string, c *ast.CallExpr) string {
	// JSON accessors can also be named Str.
	if len(c.Args) == 0 {
		return ""
	}
	if len(c.Args) != 2 {
		return "unsupported text log field"
	}
	key := literal(c.Args[0])
	if !slices.Contains(textFields, key) {
		return "unapproved or dynamic log field " + source(c.Args[0])
	}
	val := source(c.Args[1])
	if path == "cmd/grasp/main.go" && key == "signal" && val == "context.Cause(process).Error()" {
		return ""
	}
	if key == "event" && len(businessEvents[literal(c.Args[1])]) == 0 {
		return "unregistered business event"
	}
	if key == "request_id" && (path != "plugins/http/router/request_log.go" && path != gateway+"api/request_log.go" || val != "id") {
		return "request_id belongs to the trusted HTTP middleware"
	}
	if strings.HasSuffix(key, "_ref") && !strings.HasPrefix(val, "apperr.DiagnosticRef(") {
		return "unsafe diagnostic reference"
	}
	return valueIssue(key, val, literal(c.Args[1]) != "")
}

func valueIssue(key, val string, constant bool) string {
	if !strings.HasSuffix(key, "_ref") && !constant {
		for _, private := range []string{"password", "apikey", "api_key", "secret", "cookie", "token", "authorization", "payload", "prompt", "clientmessageid"} {
			if strings.Contains(strings.ToLower(val), private) {
				return "sensitive value in field " + key
			}
		}
	}
	for _, bad := range []string{".Error()", ".URL", ".RequestURI", ".Header", ".Cookie(", ".Body", ".Param(", ".Query(", ".PostForm(", "ReadAll(", "os.Getenv("} {
		if strings.Contains(val, bad) {
			return "untrusted input in log field " + key
		}
	}
	return ""
}

func TestRejectUnsafeLogs(t *testing.T) {
	cases := []struct{ snippet, want string }{
		{`log.Ctx(ctx).Warn().Str("token",token).Msg("failure")`, "unapproved"},
		{`log.Ctx(ctx).Warn().Str(key,value).Msg("failure")`, "dynamic"},
		{`log.Ctx(ctx).Warn().Str("reason",err.Error()).Msg("failure")`, "untrusted"},
		{`log.Ctx(ctx).Info().Str("path",c.Request.URL.Path).Msg("request")`, "untrusted"},
		{`log.Ctx(ctx).Info().Str("session_ref",id).Msg("lookup")`, "unsafe diagnostic"},
		{`log.Ctx(ctx).Info().Str("request_id",id).Msg("lookup")`, "trusted HTTP"},
		{`log.Ctx(ctx).Info().Str("event","new.event").Msg("lookup")`, "unregistered"},
		{`log.Ctx(ctx).Info().Interface("payload",payload).Msg("failed")`, "payload"},
		{`log.Ctx(ctx).Error().Msg(err.Error())`, "fixed string"},
		{`log.Ctx(ctx).Error().Msgf("%s",body)`, "unsafe logging"},
		{`log.Warn().Msg("missing context")`, "log.Ctx"},
		{`log.Ctx(context.Background()).Warn().Msg("missing context")`, "detached"},
		{`log.Ctx(ctx).Info().Bytes(key,payload).Msg("leak")`, "payload"},
		{`log.Ctx(ctx).Info().Str("name",user.Password).Msg("leak")`, "sensitive"},
		{`fmt.Println(secret)`, "structured"},
		{`return apperr.New(http.StatusConflict,apperr.RequestConflict,"conflict",nil)`, "without rejectCreate"},
		{`return a.rejectCreate(unknown,"conflict")`, "registered creation"},
	}
	for _, tc := range cases {
		a := audit{}
		if err := a.scan(session+"create.go", []byte("package session\nfunc missing(){"+tc.snippet+"}")); err != nil {
			t.Fatal(err)
		}
		if len(a.reports) == 0 || !strings.Contains(a.reports[0], ":2:") || !strings.Contains(a.reports[0], tc.want) {
			t.Errorf("%s: expected %q, got %v", tc.snippet, tc.want, a.reports)
		}
	}
}
