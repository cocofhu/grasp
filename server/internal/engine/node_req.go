package engine

import (
	"regexp"
	"strings"

	"github.com/cocofhu/grasp/internal/models"
)

var varsRefRE = regexp.MustCompile(`\{\{\s*vars\.(\w+)\s*\}\}`)

// collectPromptVarImages scans templates for {{vars.xxx}} refs and merges the
// referenced variables' images in first-seen order (deduped by var name).
func collectPromptVarImages(c *execCtx, templates ...string) []models.PromptImage {
	seen := map[string]bool{}
	var out []models.PromptImage
	for _, tmpl := range templates {
		if tmpl == "" {
			continue
		}
		for _, m := range varsRefRE.FindAllStringSubmatch(tmpl, -1) {
			name := m[1]
			if seen[name] {
				continue
			}
			seen[name] = true
			if v, ok := c.vars[name]; ok {
				out = append(out, models.ExtractImages(v)...)
			}
		}
	}
	return out
}

// interpolate resolves {{vars.x}} / {{nodes.x.outputs.y}} references in a
// template string. Unknown refs render empty.
func (e *Engine) interpolate(c *execCtx, tmpl string) string {
	if tmpl == "" {
		return ""
	}
	return interpolateWith(e.evalContext(c), tmpl)
}

// interpolateWith expands every {{expr}} of tmpl against ec.
func interpolateWith(ec EvalContext, tmpl string) string {
	if tmpl == "" {
		return ""
	}
	out := tmpl
	for {
		i := strings.Index(out, "{{")
		if i < 0 {
			break
		}
		j := strings.Index(out[i:], "}}")
		if j < 0 {
			break
		}
		expr := strings.TrimSpace(out[i+2 : i+j])
		repl := ""

		if !strings.HasPrefix(expr, "#") && !strings.HasPrefix(expr, "/") {
			if v, err := evalExpr(expr, ec); err == nil && v != nil {
				repl = models.VarDisplayText(v)
			}
		}
		out = out[:i] + repl + out[i+j+2:]
	}
	return out
}
