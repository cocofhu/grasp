package sandbox

import (
	"encoding/json"
	"strings"
	"time"

	"github.com/cocofhu/grasp/internal/models"
)

// frame is one bridge frame, decoded once for every reader. Live event frames
// arrive wrapped ({op:"event", opId, data:{type,...}}); the bridge event log
// keeps only the data, so a frame with a type and no data is that bare event
// (a diagnostic still carries its own op:"raw").
type frame struct {
	Op     bridgeOp        `json:"op"`
	Type   bridgeEventType `json:"type"`
	OpID   string          `json:"opId"`
	Status cancelAckStatus `json:"status"`
	Busy   *bool           `json:"busy"`
	Data   json.RawMessage `json:"data"`
	ev     frameEvent
}

// frameEvent is the payload of an event frame.
type frameEvent struct {
	Type         bridgeEventType `json:"type"`
	OpID         string          `json:"opId"`
	ReportedAt   time.Time       `json:"reportedAt"`
	Update       json.RawMessage `json:"update"`
	Usage        json.RawMessage `json:"usage"`
	UsagePartial bool            `json:"usagePartial"`
	Text         string          `json:"text"`
	StopReason   string          `json:"stopReason"`
	SessionReset bool            `json:"sessionReset"`
}

// decodeFrame decodes raw; malformed input is the zero frame, which no reader
// acts on.
func decodeFrame(raw json.RawMessage) frame {
	var f frame
	if json.Unmarshal(raw, &f) != nil {
		return frame{}
	}
	if f.Op == bridgeOpUnset || (f.Type != bridgeEventUnset && len(f.Data) == 0) {
		f.Op, f.Data = bridgeOpEvent, raw
	}
	if f.Op == bridgeOpEvent {
		_ = json.Unmarshal(f.Data, &f.ev)
	}
	return f
}

// apply folds an event frame into the turn and reports whether it ended the
// turn (prompt_done). usageModel attributes usage reported without a model.
func (r *ChatResult) apply(f frame, usageModel string) bool {
	if f.Op != bridgeOpEvent {
		return false
	}
	ev := f.ev
	if r == nil {
		return ev.Type == bridgeEventPromptDone
	}
	switch ev.Type {
	case bridgeEventTurnSegment:
		r.sealSegment()
	case bridgeEventPromptDone:
		if r.doneSeen {
			return true
		}
		// Per-turn usage only — never session CumulativeUsage (cross-node reuse
		// would otherwise bleed prior nodes into this turn).
		r.doneSeen = true
		r.SessionReset = ev.SessionReset
		r.UsagePartial = ev.UsagePartial
		r.EndedAt = ev.ReportedAt
		if u, byModel := parsePromptDoneUsage(ev.Usage, usageModel); u != nil {
			r.Usage = models.AddTokenUsage(r.Usage, u)
			r.UsageByModel = models.AddTokenUsageByModel(r.UsageByModel, byModel)
		}
		r.StopReason = ACPStopReason(strings.ToLower(strings.TrimSpace(ev.StopReason)))
		switch r.StopReason {
		case acpStopFailed, ACPStopRefusal:
			r.Failed = true
		case stopReasonTimeout, acpStopCancelled:
			r.Interrupted = true
		} //exhaustive:ignore Only failure and interruption reasons set these flags.
		return true
	case bridgeEventErrorText:
		// oneshot provider surfaces model/CLI failures as raw error_text frames
		// before prompt_done{stopReason:failed}. Capture the body so React can
		// show it instead of an empty agent bubble.
		r.appendErrorText(ev.Text)
	case bridgeEventUserSteer:
		r.addSteer(f.Data)
	case bridgeEventSessionUpdate:
		if len(ev.Update) > 0 {
			kind, flat := normalizeSessionUpdate(ev.Update)
			dispatchSessionUpdate(kind, flat, r)
		}
	} //exhaustive:ignore Only frames carrying turn updates mutate the accumulated result.
	return false
}
