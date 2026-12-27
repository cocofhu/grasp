package handoff

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"unicode/utf8"

	toolapi "github.com/cocofhu/grasp/plugins/agent/api/tool"
	conversationapi "github.com/cocofhu/grasp/plugins/conversation/records/api"
)

const (
	queryProperty = "query"
	afterProperty = "after"
	limitProperty = "limit"
)

type targetQuery struct {
	query, after string
	limit        int
}

type target struct {
	SessionID string `json:"sessionId"`
	Title     string `json:"title"`
	Available bool   `json:"available"`
}

type targetPage struct {
	Targets   []target `json:"targets"`
	NextAfter string   `json:"nextAfter,omitempty"`
}

func parseTargetQuery(args map[string]any) (targetQuery, bool) {
	q := targetQuery{limit: 20}
	for name, raw := range args {
		switch name {
		case queryProperty, afterProperty:
			value, ok := raw.(string)
			if !ok || strings.ContainsRune(value, 0) || utf8.RuneCountInString(value) > 128 {
				return q, false
			}
			if name == afterProperty {
				if len(value) > 64 || strings.TrimSpace(value) != value {
					return q, false
				}
				q.after = value
			} else {
				q.query = strings.ToLower(strings.TrimSpace(value))
			}
		case limitProperty:
			number, ok := raw.(json.Number)
			if !ok {
				return q, false
			}
			n, err := toolapi.ExactJSONInt(number)
			if err != nil || n < 1 || n > 50 {
				return q, false
			}
			q.limit = n
		default:
			return q, false
		}
	}
	return q, true
}

// Candidates reads one bounded batch of canonical session IDs in the
// source's installation, project and account. The cursor grants no access.
type Candidates func(context.Context, *conversationapi.Session, string, int) ([]conversationapi.Session, error)

// ListTargets filters before counting results, including the lookahead.
// A removed cursor is still an ordering boundary, never a lookup by ID.
func ListTargets(ctx context.Context, source *conversationapi.Session, args map[string]any, read Candidates, available func(*conversationapi.Session) bool) (string, error) {
	q, ok := parseTargetQuery(args)
	if !ok {
		return "", errors.New("invalid handoff target query")
	}
	page := targetPage{Targets: make([]target, 0, q.limit)}
	const batch = 64
	for {
		rows, err := read(ctx, source, q.after, batch)
		if err != nil {
			return "", errors.New("handoff targets unavailable")
		}
		for i := range rows {
			row := &rows[i]
			// Some database collations compare account names case-insensitively.
			if row.UserID != source.UserID || row.ProjectID != source.ProjectID || !q.matches(row) || !available(row) {
				continue
			}
			if len(page.Targets) == q.limit {
				page.NextAfter = page.Targets[q.limit-1].SessionID
				break
			}
			page.Targets = append(page.Targets, target{SessionID: row.ID, Title: row.Title, Available: true})
		}
		if len(rows) < batch || page.NextAfter != "" {
			break
		}
		q.after = rows[len(rows)-1].ID
	}
	out, err := json.Marshal(page)
	return string(out), err
}

func (q targetQuery) matches(row *conversationapi.Session) bool {
	return q.query == "" || strings.Contains(strings.ToLower(row.Title), q.query) || strings.Contains(strings.ToLower(row.ID), q.query)
}
