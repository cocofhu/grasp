package workflowchat

import (
	"context"
	"sort"
	"time"

	"github.com/cocofhu/grasp/internal/models"
	soloapi "github.com/cocofhu/grasp/internal/solo/api"
)

type messageSource interface {
	Transcript(id, user string) ([]soloapi.Message, error)
}

// LLMEvents orders visits for the detail view. Historical executions already
// have their own ACP log. Session runs keep the conversation in Solo instead.
func LLMEvents(ctx context.Context, run models.Run, states []models.StateRun, read TranscriptReader, source messageSource) error {
	sort.SliceStable(states, func(i, j int) bool {
		a, b := states[i].StartedAt, states[j].StartedAt
		if a == nil || b == nil || a.Equal(*b) {
			return states[i].ID < states[j].ID
		}
		return a.Before(*b)
	})
	if run.ExecutionVersion != models.RunExecutionSession || run.SessionID == "" || run.SessionFlow == nil ||
		run.SessionFlow.Owner == "" || read == nil || source == nil {
		return nil
	}
	scopes, err := read(ctx, run.ID, run.SessionID)
	if err != nil {
		return err
	}
	rows, err := source.Transcript(run.SessionID, run.SessionFlow.Owner)
	if err != nil {
		return err
	}
	projectMessages(run, states, transcript(run, scopes).Turns, rows)
	return nil
}

// Pair by delivery before emitting prompt/reply events. A queued input can
// precede the previous reply in the session. Never replay raw ACP frames or
// private workflow instructions into this member-readable view.
func projectMessages(run models.Run, states []models.StateRun, turns map[string]Turn, rows []soloapi.Message) {
	visits := make(map[uint]*models.StateRun, len(states))
	for i := range states {
		if states[i].RunID == run.ID {
			visits[states[i].ID] = &states[i]
		}
	}
	type pair struct{ prompt, reply *soloapi.Message }
	pairs := make(map[string]*pair)
	var order []string
	for i := range rows {
		row := &rows[i]
		role := models.SoloMessageRole(row.Role)
		id := row.TurnID
		if role == models.SoloMessageRoleUser {
			id = row.ID
		} else if role != models.SoloMessageRoleAssistant {
			continue
		}
		scope, ok := turns[id]
		state := visits[scope.VisitID]
		if !ok || id == "" || row.SessionID != run.SessionID || state == nil || state.NodeID != scope.NodeID {
			continue
		}
		if pairs[id] == nil {
			order = append(order, id)
			pairs[id] = &pair{}
		}
		if role == models.SoloMessageRoleUser {
			pairs[id].prompt = row
		} else {
			pairs[id].reply = row
		}
	}
	for _, id := range order {
		scope, pair := turns[id], pairs[id]
		state := visits[scope.VisitID]
		if row := pair.prompt; row != nil && !scope.Control {
			state.Events = append(state.Events, models.AcpEvent{Kind: models.AcpKindPrompt, Text: row.Content, At: row.CreatedAt.UTC().Format(time.RFC3339Nano)})
		}
		if row := pair.reply; row != nil {
			appendReply(state, row)
		}
	}
}

func appendReply(state *models.StateRun, row *soloapi.Message) {
	at := row.CreatedAt.UTC().Format(time.RFC3339Nano)
	end := models.AcpEvent{Kind: models.AcpKindTurnEnd, At: at, Usage: (*models.TokenUsage)(row.Usage)}
	if models.SoloMessageStatus(row.Status) == models.SoloMessageStatusFailed {
		end.Status = models.ToolCallStatusFailed
		end.Text = row.Error
	}
	state.Events = append(state.Events, models.AcpEvent{Kind: models.AcpKindMessage, Text: row.Content, At: at}, end)
}
