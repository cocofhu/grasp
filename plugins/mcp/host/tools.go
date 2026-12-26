package mcp

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"

	toolapi "github.com/cocofhu/grasp/plugins/agent/api/tool"
)

// runTool enforces session grants before dispatching the built-in tool.
func (h *Host) runTool(ctx context.Context, sessionID, token, name string, args map[string]any) (string, bool) {
	tool, ok := h.tools.Lookup(toolapi.ToolName(name))
	if !ok {
		return "unknown tool: " + name, true
	}
	scope := h.resolveScope(sessionID)
	if scope.check(token) != "" || !h.sessionToolAllowed(sessionID, name) {
		return h.toolDeniedMsg(sessionID, name), true
	}
	if err := ctx.Err(); err != nil {
		return err.Error(), true
	}
	return tool.Call(ctx, toolapi.Invocation{SessionID: sessionID, Token: token, Restricted: scope.restricted, Arguments: args})
}

// sessionToolAllowed gates a tool by the active Agent's capabilities.
func (h *Host) sessionToolAllowed(sessionID, tool string) bool {
	return toolAllowed(h.ActiveCaps(sessionID), tool)
}

// UseNumber has already checked JSON syntax. Shift the decimal point only
// when the result is an exact integer. Never round through float64 or
// allocate a buffer proportional to an untrusted exponent.
func exactJSONInt(n json.Number) (int, error) {
	raw := n.String()
	if !strings.ContainsAny(raw, ".eE") {
		return strconv.Atoi(raw)
	}

	mantissa, exponent := raw, "0"
	if i := strings.IndexAny(raw, "eE"); i >= 0 {
		mantissa, exponent = raw[:i], raw[i+1:]
	}
	unsigned, negative := strings.CutPrefix(mantissa, "-")
	whole, fraction, _ := strings.Cut(unsigned, ".")
	digits := strings.TrimLeft(whole+fraction, "0")
	if digits == "" {
		return 0, nil
	}

	// At the minimum exponent the last nonzero digit is in the units
	// position. Bound further shifts by the width of a signed integer.
	significant := strings.TrimRight(digits, "0")
	minExponent := len(fraction) - (len(digits) - len(significant))
	const maxDigits = len("9223372036854775807")
	exp, err := strconv.Atoi(exponent)
	if err != nil || exp < minExponent || exp > minExponent+maxDigits-len(significant) {
		return 0, strconv.ErrRange
	}
	digits = significant + strings.Repeat("0", exp-minExponent)
	if negative {
		digits = "-" + digits
	}
	return strconv.Atoi(digits)
}

// Only an omitted argument selects the default. The wire decoder uses
// json.Number so a fractional value cannot be rounded into a valid limit.
func historyLimit(args map[string]any) (int, bool) {
	value, present := args[string(historyArgLimit)]
	if !present {
		return 20, true
	}
	var limit int
	switch n := value.(type) {
	case json.Number:
		i, err := exactJSONInt(n)
		if err != nil {
			return 0, false
		}
		limit = i
	case float64:
		if n < 1 || n > 50 || float64(int(n)) != n {
			return 0, false
		}
		limit = int(n)
	case int:
		limit = n
	default:
		return 0, false
	}
	return limit, limit >= 1 && limit <= 50
}

func asString(v any) string {
	if v == nil {
		return ""
	}
	if s, ok := v.(string); ok {
		return s
	}
	return fmt.Sprint(v)
}

func mustJSON(v any) []byte {
	b, _ := json.Marshal(v)
	return b
}
