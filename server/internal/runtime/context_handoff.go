package runtime

import (
	"context"
	"errors"
	"strings"

	"github.com/cocofhu/grasp/internal/handoff"
	"github.com/cocofhu/grasp/internal/lang"
	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/prompts"
	sandbox "github.com/cocofhu/grasp/internal/sandboxgw"
)

// renderHandoff is the dialogue a native session gets when it has not seen
// it: a fresh sandbox, a dropped resume id, or a compacted context.
func renderHandoff(l lang.Tag, history []models.ReactMessage) string {
	return handoff.Render(reactHandoffEntries(l, history), handoff.Options{
		Notes:    []string{prompts.Text(l, prompts.RuntimeHandoffProductsNote, nil)},
		Language: l,
	})
}

// reactHandoffEntries flattens persisted rows into handoff entries. A steer
// the human sent mid-turn becomes a user entry before the reply it shaped.
// Tool calls keep their names only; their output was never persisted.
func reactHandoffEntries(l lang.Tag, history []models.ReactMessage) []handoff.Entry {
	var out []handoff.Entry
	for _, m := range history {
		if isClarifyFailedOpenMessage(m) {
			continue
		}
		if m.Role != models.ReactMessageRoleHuman {
			for _, s := range models.SteerTexts(m.Parts) {
				out = append(out, handoff.Entry{Role: handoff.User, Text: s, Details: []string{prompts.Text(l, prompts.RuntimeHandoffSteer, nil)}})
			}
		}
		e := handoff.Entry{Role: handoff.Agent, Text: m.Text}
		if m.Role == models.ReactMessageRoleHuman {
			e.Role = handoff.User
		}
		for _, q := range m.Questions {
			e.Details = append(e.Details, prompts.Text(l, prompts.RuntimeHandoffQuestion, prompts.Args{"Text": strings.TrimSpace(q.Prompt)}))
			for _, o := range q.Options {
				e.Details = append(e.Details, "  - "+strings.TrimSpace(o.Label))
			}
		}
		for _, f := range m.Forms {
			if title := strings.TrimSpace(f.Title); title != "" {
				e.Details = append(e.Details, prompts.Text(l, prompts.RuntimeHandoffForm, prompts.Args{"Text": title}))
			}
			for _, field := range f.Fields {
				line := "  - " + strings.TrimSpace(field.Label)
				if v := strings.TrimSpace(field.Value); v != "" {
					line += ": " + v
				}
				e.Details = append(e.Details, line)
			}
		}
		if m.Role == models.ReactMessageRoleHuman {
			for _, im := range m.Images {
				name := strings.TrimSpace(im.Name)
				if name == "" {
					name = prompts.Text(l, prompts.RuntimeHandoffUnnamedAttachment, nil)
				}
				e.Details = append(e.Details, prompts.Text(l, prompts.RuntimeHandoffAttachment, prompts.Args{"Name": name}))
			}
			for _, a := range m.Annotations {
				label, note := strings.TrimSpace(a.Label), strings.TrimSpace(a.Note)
				switch {
				case label != "" && note != "":
					e.Details = append(e.Details, prompts.Text(l, prompts.RuntimeHandoffAnnotation, prompts.Args{"Label": label, "Note": note}))
				case label != "" || note != "":
					e.Details = append(e.Details, prompts.Text(l, prompts.RuntimeHandoffAnnotationPart, prompts.Args{"Text": label + note}))
				}
			}
		}
		if tools := handoffToolNames(m); len(tools) > 0 {
			e.Details = append(e.Details, prompts.Text(l, prompts.RuntimeHandoffTools, prompts.Args{"Tools": strings.Join(tools, prompts.Text(l, prompts.CommonClauseSeparator, nil))}))
		}
		out = append(out, e)
	}
	return out
}

const maxHandoffTools = 20

func handoffToolNames(m models.ReactMessage) []string {
	var out []string
	for _, p := range m.Parts {
		if p.Kind != models.AcpPartTool || len(out) >= maxHandoffTools {
			continue
		}
		line := strings.TrimSpace(strings.TrimSpace(p.Title) + " " + strings.TrimSpace(p.Summary))
		if line != "" {
			out = append(out, line)
		}
	}
	if len(out) > 0 {
		return out
	}
	for _, t := range m.Tools {
		if title := strings.TrimSpace(t.Title); title != "" && len(out) < maxHandoffTools {
			out = append(out, title)
		}
	}
	return out
}

// handOff sends a prompt carrying the dialogue and tracks its delivery. Until
// the turn completes cleanly the native session may or may not hold the
// history, so the node stays marked and handoffUnconfirmed steers the next
// recovery to a fresh native session instead of replaying it twice.
func (c *acpProvider) handOff(ctx context.Context, acp *sandbox.ACPClient, req NodeReq, prompt string, images []models.PromptImage) (*sandbox.ChatResult, error) {
	key := reactKey(req)
	c.mu.Lock()
	if c.handoffs == nil {
		c.handoffs = map[string]bool{}
	}
	c.handoffs[key] = true
	c.mu.Unlock()
	res, err := c.streamChat(ctx, acp, req, prompt, images)
	c.carryChatUsage(key, res)
	if err != nil {
		return res, err
	}
	if fail := chatFailure(res); fail != "" {
		return res, errors.New(fail)
	}
	if res != nil && res.Interrupted {
		return res, errHandoffInterrupted
	}
	c.forgetHandoff(key)
	return res, nil
}

// errHandoffInterrupted: the agent stopped while taking in the dialogue, so
// the recovery has not restored the context and must be retried.
var errHandoffInterrupted = prompts.NewError(prompts.RuntimeHandoffInterrupted, nil)

func (c *acpProvider) handoffUnconfirmed(key string) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.handoffs[key]
}

func (c *acpProvider) forgetHandoff(key string) {
	c.mu.Lock()
	delete(c.handoffs, key)
	c.mu.Unlock()
}
