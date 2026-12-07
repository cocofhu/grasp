package models

import (
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/cocofhu/grasp/internal/apperr"
	"github.com/cocofhu/grasp/internal/lang"
	"github.com/cocofhu/grasp/internal/prompts"
)

// LiveNodeSupported reports whether a node accepts Live source edits on its
// running preview: interactive Agents (clarify dialogue or post-run review)
// that may register a preview. Review Agents only accept them while parked in
// review.
func LiveNodeSupported(caps *AgentCapabilities) bool {
	return caps.Interactive() && caps.CanPreview()
}

// PreviewCapableNode reports whether a node can host a direct preview with the
// embed drawer and page control.
func PreviewCapableNode(caps *AgentCapabilities) bool {
	return caps.CanPreview()
}

// LiveVariantsEnabled is shared by the API, engine and runtime.
func LiveVariantsEnabled(caps *AgentCapabilities) bool {
	return LiveNodeSupported(caps)
}

// LiveMarkerAttr is the wrapper attribute every Live preview writes into
// source. It must never reach a commit.
const LiveMarkerAttr = "data-grasp-live"

// Live limits. Clients are not trusted to clip.
const (
	LiveMinVariants  = 2
	LiveMaxVariants  = 4
	LiveMaxTotal     = 8
	livePromptMax    = 2000
	liveErrorMax     = 2000
	liveNoteMax      = 300
	liveMaxNotes     = 10
	liveMaxParams    = 12
	liveMaxClasses   = 12
	liveMaxStyleKeys = 16
	liveMaxMarks     = 8
	liveMaxPoints    = 80
	liveMaxTargets   = 4
)

// LiveActions are the design actions the page offers. freeform means the
// user's own words drive the brief.
var LiveActions = map[LiveAction]prompts.Key{
	LiveActionFreeform:  prompts.LiveActionFreeform,
	LiveActionBolder:    prompts.LiveActionBolder,
	LiveActionQuieter:   prompts.LiveActionQuieter,
	LiveActionPolish:    prompts.LiveActionPolish,
	LiveActionTypeset:   prompts.LiveActionTypeset,
	LiveActionColorize:  prompts.LiveActionColorize,
	LiveActionLayout:    prompts.LiveActionLayout,
	LiveActionDistill:   prompts.LiveActionDistill,
	LiveActionAdapt:     prompts.LiveActionAdapt,
	LiveActionAnimate:   prompts.LiveActionAnimate,
	LiveActionDelight:   prompts.LiveActionDelight,
	LiveActionOverdrive: prompts.LiveActionOverdrive,
}

var liveSIDPattern = regexp.MustCompile(`^[A-Za-z0-9_-]{6,64}$`)

// ValidLiveSID reports whether sid is a well-formed Live session id.
func ValidLiveSID(sid string) bool { return liveSIDPattern.MatchString(sid) }

// LiveVariant is one variant the agent reported.
type LiveVariant struct {
	N     int    `json:"n"`
	Label string `json:"label,omitempty"`
}

// LiveSession is the durable record of one Live variant session: who asked,
// on which node, and where it stands. The page rebuilds its UI from source
// markers; this row drives the chat card, dedupe and the confirm gate.
type LiveSession struct {
	ID       string          `gorm:"primaryKey;size:64" json:"sid"`
	RunID    string          `gorm:"index:idx_live_run_node;size:64;not null" json:"runId"`
	NodeID   string          `gorm:"index:idx_live_run_node;size:128;not null" json:"nodeId"`
	Owner    string          `gorm:"size:128" json:"-"`
	Mode     LiveSessionMode `gorm:"size:16" json:"mode"` // replace | insert | steer
	Action   LiveAction      `gorm:"size:32" json:"action,omitempty"`
	Prompt   string          `json:"prompt,omitempty"`
	Count    int             `json:"count,omitempty"`
	Selector string          `json:"selector,omitempty"`
	Summary  string          `json:"summary,omitempty"` // tag + visible text
	URL      string          `json:"url,omitempty"`
	State    LiveState       `gorm:"size:16;index" json:"state"`
	File     string          `json:"file,omitempty"`
	Variants []LiveVariant   `gorm:"serializer:json" json:"variants,omitempty"`
	Selected int             `json:"selected,omitempty"`
	// FinalParams is the immutable parameter snapshot used for adoption.
	FinalParams map[string]any `gorm:"serializer:json" json:"-"`
	RetryAccept bool           `json:"retryAccept,omitempty"`
	// MountAutoReported caps page-detected mount_failed at one per attempt:
	// every open preview tab and reload would otherwise report again after
	// each agent "ready", looping without the person doing anything.
	MountAutoReported bool      `json:"mountAutoReported,omitempty"`
	Error             string    `json:"error,omitempty"`
	CreatedAt         time.Time `json:"createdAt"`
	UpdatedAt         time.Time `json:"updatedAt"`
}

// Open reports whether the session still has (or will have) preview markers
// in source.
func (s *LiveSession) Open() bool { return LiveStateOpen(s.State) }

// LiveStateOpen reports whether state is non-terminal.
func LiveStateOpen(state LiveState) bool {
	switch state {
	case LiveStateAccepted, LiveStateDiscarded, LiveStateDone:
		return false
	} //exhaustive:ignore The predicate singles out states that close a live session.
	return true
}

// LiveElement describes the picked element (or insert anchor).
type LiveElement struct {
	Selector  string            `json:"selector"`
	TagName   string            `json:"tagName,omitempty"`
	ID        string            `json:"id,omitempty"`
	Classes   []string          `json:"classes,omitempty"`
	Text      string            `json:"text,omitempty"`
	OuterHTML string            `json:"outerHTML,omitempty"`
	Styles    map[string]string `json:"styles,omitempty"`
}

// LivePoint uses normalized coordinates relative to the selected element.
type LivePoint struct {
	X float64 `json:"x"`
	Y float64 `json:"y"`
}

func (p *LivePoint) UnmarshalJSON(data []byte) error {
	var v struct {
		X *float64 `json:"x"`
		Y *float64 `json:"y"`
	}
	if err := json.Unmarshal(data, &v); err != nil {
		return err
	}
	if v.X == nil || v.Y == nil {
		return prompts.NewError(prompts.LiveMarkPointRequired, nil)
	}
	p.X, p.Y = *v.X, *v.Y
	return nil
}

type LiveMarkTarget struct {
	Selector string `json:"selector"`
	Text     string `json:"text,omitempty"`
}

// LiveMark represents a user's drawn region or pinned note. Its target text
// comes from the preview DOM and is only evidence for locating source.
type LiveMark struct {
	Kind    LiveMarkKind     `json:"kind"`
	Points  []LivePoint      `json:"points"`
	Text    string           `json:"text,omitempty"`
	Targets []LiveMarkTarget `json:"targets,omitempty"`
}

// LiveEvent is one Live request from the page or the drawer card.
type LiveEvent struct {
	Op       LiveOp         `json:"op"`
	SID      string         `json:"sid"`
	Scope    LiveScope      `json:"scope,omitempty"` // page: chat generation without a picked element
	Action   LiveAction     `json:"action,omitempty"`
	Prompt   string         `json:"prompt,omitempty"`
	Count    int            `json:"count,omitempty"`
	Element  *LiveElement   `json:"element,omitempty"`
	URL      string         `json:"url,omitempty"`
	Position LivePosition   `json:"position,omitempty"` // insert: before | after
	Variant  int            `json:"variant,omitempty"`  // accept / refine target
	Params   map[string]any `json:"params,omitempty"`   // accept: final knob values
	Notes    []string       `json:"notes,omitempty"`    // annotations on the element
	Marks    []LiveMark     `json:"marks,omitempty"`
	Error    string         `json:"error,omitempty"`   // mount_failed
	Auto     bool           `json:"auto,omitempty"`    // mount_failed detected by the page, not sent by the person
	Replace  bool           `json:"replace,omitempty"` // page generate: discard idle open candidate sets first
	Retry    bool           `json:"-"`                 // server-derived acceptance recovery
}

// LiveCtx rides on a plain chat message while a session is open so "this"
// resolves to the variant the person is looking at.
type LiveCtx struct {
	SID     string         `json:"sid"`
	Current int            `json:"current"`
	Params  map[string]any `json:"params,omitempty"`
}

// LiveRef is stored on the human ReactMessage a Live request produced, so the
// chat can render a Live card for it.
type LiveRef struct {
	SID     string `json:"sid"`
	Op      LiveOp `json:"op"`
	Variant int    `json:"variant,omitempty"`
	// Prompt is what the user typed for this request, shown on the card.
	Prompt string `json:"prompt,omitempty"`
	// Generated marks a message whose text came from LiveEventText; the chat
	// shows the card instead of that text.
	Generated bool `json:"generated,omitempty"`
}

const liveRefPromptMax = 200

// NewLiveRef is the chat reference for a Live event on session sid.
func NewLiveRef(ev LiveEvent, sid string) *LiveRef {
	ref := &LiveRef{SID: sid, Op: ev.Op, Variant: ev.Variant}
	if ev.Op == LiveOpGenerate && ev.Scope == LiveScopePage {
		return ref // The message text is the user's own brief.
	}
	ref.Prompt = clipRunes(strings.TrimSpace(ev.Prompt), liveRefPromptMax)
	ref.Generated = true
	return ref
}

// Normalize clips free text and validates the event shape. It does not look
// at session state (see NextLiveState).
func (ev *LiveEvent) Normalize(l lang.Tag) error {
	ev.Op = LiveOp(strings.TrimSpace(string(ev.Op)))
	ev.SID = strings.TrimSpace(ev.SID)
	ev.Scope = LiveScope(strings.TrimSpace(string(ev.Scope)))
	if !ValidLiveSID(ev.SID) {
		return prompts.NewError(prompts.LiveSidInvalid, nil)
	}
	if ev.Scope != LiveScopeUnset && (ev.Scope != LiveScopePage || ev.Op != LiveOpGenerate) {
		return prompts.NewError(prompts.LivePageScopeGenerateOnly, nil)
	}
	if ev.Scope != LiveScopePage {
		ev.Replace = false
	}
	if ev.Scope == LiveScopePage && len([]rune(strings.TrimSpace(ev.Prompt))) > livePromptMax {
		return prompts.NewError(prompts.LivePagePromptTooLong, prompts.Args{"Max": livePromptMax})
	}
	ev.Prompt = clipRunes(strings.TrimSpace(ev.Prompt), livePromptMax)
	ev.Error = clipRunes(strings.TrimSpace(ev.Error), liveErrorMax)
	ev.URL = clipRunes(strings.TrimSpace(ev.URL), 2048)
	notes := ev.Notes[:0]
	for _, n := range ev.Notes {
		if n = clipRunes(strings.TrimSpace(n), liveNoteMax); n != "" && len(notes) < liveMaxNotes {
			notes = append(notes, n)
		}
	}
	ev.Notes = notes
	params, err := NormalizeLiveParams(ev.Params)
	if err != nil {
		return err
	}
	ev.Params = params
	marks, err := NormalizeLiveMarks(ev.Marks)
	if err != nil {
		return err
	}
	ev.Marks = marks
	if len(marks) > 0 && ev.Op != LiveOpGenerate && ev.Op != LiveOpInsert && ev.Op != LiveOpRefine {
		return prompts.NewError(prompts.LiveMarksOpsOnly, nil)
	}
	if ev.Element != nil {
		ev.Element.normalize()
	}
	switch ev.Op {
	case LiveOpGenerate, LiveOpInsert:
		if ev.Scope == LiveScopePage && ev.Prompt == "" {
			return prompts.NewError(prompts.LivePagePromptRequired, nil)
		}
		if (ev.Scope != LiveScopePage || ev.Element != nil) && (ev.Element == nil || ev.Element.Selector == "") {
			return prompts.NewError(prompts.LiveElementRequired, nil)
		}
		if ev.Action == LiveActionUnset {
			ev.Action = LiveActionFreeform
		}
		if _, ok := LiveActions[ev.Action]; !ok {
			return prompts.NewError(prompts.LiveActionUnknown, prompts.Args{"Action": ev.Action})
		}
		if ev.Action == LiveActionFreeform && ev.Prompt == "" && len(ev.Notes) == 0 && !liveMarksHaveText(marks) {
			return prompts.NewError(prompts.LiveEffectRequired, nil)
		}
		if ev.Count == 0 {
			ev.Count = 3
		}
		if ev.Count < LiveMinVariants || ev.Count > LiveMaxVariants {
			return prompts.NewError(prompts.LiveVariantCountRange, prompts.Args{"Min": LiveMinVariants, "Max": LiveMaxVariants})
		}
		if ev.Op == LiveOpInsert && ev.Position != LivePositionBefore && ev.Position != LivePositionAfter {
			return prompts.NewError(prompts.LivePositionInvalid, nil)
		}
	case LiveOpSteer:
		if ev.Prompt == "" {
			return prompts.NewError(prompts.LiveAdjustmentRequired, nil)
		}
	case LiveOpRefine:
		if ev.Prompt == "" && !liveMarksHaveText(marks) {
			return prompts.NewError(prompts.LiveChangeRequired, nil)
		}
		if ev.Count < 0 || ev.Count > LiveMaxVariants {
			return prompts.NewError(prompts.LiveExtraVariantRange, prompts.Args{"Max": LiveMaxVariants})
		}
		if ev.Count == 0 && ev.Variant < 1 {
			return prompts.NewError(prompts.LiveRefineVariantRequired, nil)
		}
	case LiveOpAccept:
		if ev.Variant < 1 {
			return prompts.NewError(prompts.LiveAcceptVariantRequired, nil)
		}
	case LiveOpDiscard:
	case LiveOpMountFailed:
		if ev.Error == "" {
			ev.Error = prompts.Text(l, prompts.LiveMountFailedDefault, nil)
		}
	default:
		return prompts.NewError(prompts.LiveOpUnknown, prompts.Args{"Op": ev.Op})
	}
	return nil
}

func (el *LiveElement) normalize() {
	el.Selector = clipRunes(strings.TrimSpace(el.Selector), 1024)
	el.TagName = strings.ToLower(clipRunes(strings.TrimSpace(el.TagName), 32))
	el.ID = clipRunes(strings.TrimSpace(el.ID), 128)
	el.Text = clipRunes(strings.Join(strings.Fields(el.Text), " "), annotationTextMaxRunes)
	el.OuterHTML = clipRunes(strings.Join(strings.Fields(el.OuterHTML), " "), annotationHTMLMaxRunes)
	cls := el.Classes[:0]
	for _, c := range el.Classes {
		if c = strings.TrimSpace(c); c != "" && len(cls) < liveMaxClasses {
			cls = append(cls, clipRunes(c, 64))
		}
	}
	el.Classes = cls
	if len(el.Styles) > liveMaxStyleKeys {
		keys := make([]string, 0, len(el.Styles))
		for k := range el.Styles {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		trimmed := make(map[string]string, liveMaxStyleKeys)
		for _, k := range keys[:liveMaxStyleKeys] {
			trimmed[k] = el.Styles[k]
		}
		el.Styles = trimmed
	}
	for k, v := range el.Styles {
		el.Styles[k] = clipRunes(v, 120)
	}
}

// ErrLiveDuplicate means the request repeats one already in flight (for
// example a second accept after a refresh). Callers treat it as success.
var ErrLiveDuplicate = apperr.New(http.StatusConflict, apperr.LiveDuplicate, "this Live operation is already being handled", nil)

// NextLiveState returns the state a session moves to when op arrives.
// cur is "" for a new session. ErrLiveDuplicate is returned for a repeat of
// the transition already under way.
func NextLiveState(cur LiveState, op LiveOp) (LiveState, error) {
	switch op {
	case LiveOpGenerate, LiveOpInsert:
		if cur == LiveStateUnset {
			return LiveStateGenerating, nil
		}
		if cur == LiveStateGenerating {
			return LiveStateUnset, ErrLiveDuplicate
		}
		return LiveStateUnset, prompts.NewError(prompts.LiveSessionStarted, nil)
	case LiveOpSteer:
		if cur == LiveStateUnset || cur == LiveStateFailed {
			return LiveStateGenerating, nil
		}
		return LiveStateUnset, ErrLiveDuplicate
	} //exhaustive:ignore The initial operations are handled before checking the current session state.
	switch cur {
	case LiveStateUnset:
		return LiveStateUnset, prompts.NewError(prompts.LiveSessionMissing, nil)
	case LiveStateAccepted, LiveStateDiscarded, LiveStateDone:
		if (op == LiveOpAccept && cur == LiveStateAccepted) || (op == LiveOpDiscard && cur == LiveStateDiscarded) {
			return LiveStateUnset, ErrLiveDuplicate
		}
		return LiveStateUnset, prompts.NewError(prompts.LiveSessionEnded, nil)
	case LiveStateAccepting:
		if op == LiveOpAccept {
			return LiveStateUnset, ErrLiveDuplicate
		}
		return LiveStateUnset, prompts.NewError(prompts.LiveAcceptingWait, nil)
	case LiveStateDiscarding:
		if op == LiveOpDiscard {
			return LiveStateUnset, ErrLiveDuplicate
		}
		return LiveStateUnset, prompts.NewError(prompts.LiveDiscardingWait, nil)
	} //exhaustive:ignore These states return before the remaining operation-specific transitions.
	switch op {
	case LiveOpDiscard:
		return LiveStateDiscarding, nil
	case LiveOpMountFailed:
		return LiveStateRefining, nil
	case LiveOpAccept:
		if cur != LiveStateReady && cur != LiveStateFailed {
			return LiveStateUnset, prompts.NewError(prompts.LiveVariantsNotReady, nil)
		}
		return LiveStateAccepting, nil
	case LiveOpRefine:
		if cur == LiveStateGenerating || cur == LiveStateRefining {
			return LiveStateUnset, prompts.NewError(prompts.LiveVariantsGenerating, nil)
		}
		return LiveStateRefining, nil
	} //exhaustive:ignore Initial operations have already returned above.
	return LiveStateUnset, prompts.NewError(prompts.LiveOpUnknown, prompts.Args{"Op": op})
}

// LiveReportStates are the states the agent may report through live_update,
// keyed by the session state they are valid from.
var liveReportFrom = map[LiveState][]LiveState{
	LiveStateRefining:  {LiveStateReady, LiveStateFailed, LiveStateRefining},
	LiveStateAccepting: {LiveStateReady, LiveStateRefining, LiveStateAccepting, LiveStateFailed},
	LiveStateReady:     {LiveStateGenerating, LiveStateRefining, LiveStateReady, LiveStateFailed},
	LiveStateFailed:    {LiveStateGenerating, LiveStateRefining, LiveStateReady, LiveStateAccepting, LiveStateDiscarding},
	LiveStateAccepted:  {LiveStateAccepting},
	LiveStateDiscarded: {LiveStateDiscarding, LiveStateFailed, LiveStateReady, LiveStateGenerating, LiveStateRefining},
	LiveStateDone:      {LiveStateGenerating},
}

// CheckLiveReport validates an agent-reported state against the current one.
func CheckLiveReport(cur, next LiveState) error {
	from, ok := liveReportFrom[next]
	if !ok {
		return prompts.NewError(prompts.LiveReportStateInvalid, prompts.Args{"State": next})
	}
	for _, s := range from {
		if s == cur {
			return nil
		}
	}
	return prompts.NewError(prompts.LiveReportStateTransition, prompts.Args{"Current": cur, "Next": next})
}

// LiveActionLabel returns the display name of action.
func LiveActionLabel(l lang.Tag, action LiveAction) string {
	if key, ok := LiveActions[action]; ok {
		return prompts.Text(l, key, nil)
	}
	return string(action)
}

// LiveSummary is a short human description of a picked element.
func LiveSummary(l lang.Tag, el *LiveElement) string {
	if el == nil {
		return ""
	}
	tag := el.TagName
	if tag == "" {
		tag = prompts.Text(l, prompts.LiveElement, nil)
	}
	if el.Text == "" {
		return tag
	}
	return prompts.Text(l, prompts.LiveSummary, prompts.Args{"Tag": tag, "Text": clipRunes(el.Text, 40)})
}

// LiveEventText is the human bubble text shown in the chat for ev.
func LiveEventText(l lang.Tag, ev LiveEvent, sess *LiveSession) string {
	target := ""
	if ev.Element != nil {
		target = LiveSummary(l, ev.Element)
	} else if sess != nil {
		target = sess.Summary
	}
	withPrompt := func(s string) string {
		if ev.Prompt != "" {
			return s + ":" + clipRunes(ev.Prompt, 80)
		}
		return s
	}
	switch ev.Op {
	case LiveOpGenerate:
		if ev.Scope == LiveScopePage {
			return ev.Prompt // Preserve the chat brief; the Live card supplies its status.
		}
		return withPrompt(prompts.Text(l, prompts.LiveEventGenerate, prompts.Args{"Action": LiveActionLabel(l, ev.Action), "Count": ev.Count, "Target": target}))
	case LiveOpInsert:
		pos := prompts.Text(l, prompts.LiveAfter, nil)
		if ev.Position == LivePositionBefore {
			pos = prompts.Text(l, prompts.LiveBefore, nil)
		}
		return withPrompt(prompts.Text(l, prompts.LiveEventInsert, prompts.Args{"Target": target, "Position": pos, "Count": ev.Count}))
	case LiveOpSteer:
		return prompts.Text(l, prompts.LiveEventSteer, prompts.Args{"Prompt": clipRunes(ev.Prompt, 120)})
	case LiveOpRefine:
		if ev.Count > 0 {
			return withPrompt(prompts.Text(l, prompts.LiveEventMore, prompts.Args{"Count": ev.Count}))
		}
		return withPrompt(prompts.Text(l, prompts.LiveEventRefine, prompts.Args{"N": ev.Variant}))
	case LiveOpAccept:
		return prompts.Text(l, prompts.LiveEventAccept, prompts.Args{"N": ev.Variant})
	case LiveOpDiscard:
		return prompts.Text(l, prompts.LiveEventDiscard, nil)
	case LiveOpMountFailed:
		return prompts.Text(l, prompts.LiveEventMountFailed, nil)
	}
	return "Live"
}

// RenderLiveEvent renders ev into the prompt block the live-variants skill
// expects. sess is the session after the transition.
func RenderLiveEvent(l lang.Tag, ev LiveEvent, sess *LiveSession) string {
	var b strings.Builder
	b.WriteString(prompts.Text(l, prompts.LiveRequestHeader, nil))
	fmt.Fprintf(&b, "- sid: `%s`\n- op: %s\n", ev.SID, ev.Op)
	switch ev.Op {
	case LiveOpGenerate, LiveOpInsert:
		fmt.Fprintf(&b, "- action: %s(%s)\n- count: %d\n", ev.Action, LiveActionLabel(l, ev.Action), ev.Count)
		if ev.Scope == LiveScopePage {
			b.WriteString(prompts.Text(l, prompts.LivePageScope, nil))
		}
		if ev.Op == LiveOpInsert {
			b.WriteString(prompts.Text(l, prompts.LivePositionLine, prompts.Args{"Position": ev.Position}))
		}
		if ev.URL != "" {
			b.WriteString(prompts.Text(l, prompts.LivePageLine, prompts.Args{"URL": ev.URL}))
		}
		writeLiveElement(l, &b, ev.Element, ev.Op == LiveOpInsert)
	case LiveOpSteer:
		if ev.URL != "" {
			b.WriteString(prompts.Text(l, prompts.LivePageLine, prompts.Args{"URL": ev.URL}))
		}
	case LiveOpRefine:
		if ev.Count > 0 {
			b.WriteString(prompts.Text(l, prompts.LiveExtraVariantsLine, prompts.Args{"Count": ev.Count}))
		} else {
			b.WriteString(prompts.Text(l, prompts.LiveTargetVariantLine, prompts.Args{"N": ev.Variant}))
		}
		writeLiveSessionRef(l, &b, sess)
	case LiveOpAccept:
		b.WriteString(prompts.Text(l, prompts.LiveAcceptVariantLine, prompts.Args{"N": ev.Variant}))
		if ev.Retry {
			b.WriteString(prompts.Text(l, prompts.LiveAcceptRetry, nil))
		}
		writeLiveParams(l, &b, ev.Params)
		writeLiveSessionRef(l, &b, sess)
	case LiveOpDiscard:
		writeLiveSessionRef(l, &b, sess)
	case LiveOpMountFailed:
		b.WriteString(prompts.Text(l, prompts.LiveErrorLine, prompts.Args{"Error": ev.Error}))
		writeLiveSessionRef(l, &b, sess)
	}
	if ev.Prompt != "" {
		b.WriteString(prompts.Text(l, prompts.LivePromptLine, prompts.Args{"Prompt": ev.Prompt}))
	}
	if len(ev.Notes) > 0 {
		b.WriteString(prompts.Text(l, prompts.LiveNotesHeader, nil))
		for _, n := range ev.Notes {
			fmt.Fprintf(&b, "  - %s\n", n)
		}
	}
	writeLiveMarks(l, &b, ev.Marks)
	b.WriteString(prompts.Text(l, prompts.LiveRequestFooter, prompts.Args{"Op": ev.Op, "SID": ev.SID}))
	return b.String()
}

func liveMarksHaveText(marks []LiveMark) bool {
	for _, mark := range marks {
		if mark.Text != "" {
			return true
		}
	}
	return false
}

// NormalizeLiveMarks rejects invalid geometry and copies bounded annotation
// data before it reaches an agent prompt.
func NormalizeLiveMarks(marks []LiveMark) ([]LiveMark, error) {
	if len(marks) > liveMaxMarks {
		return nil, prompts.NewError(prompts.LiveMarksTooMany, nil)
	}
	if len(marks) == 0 {
		return nil, nil
	}
	out := make([]LiveMark, 0, len(marks))
	for _, mark := range marks {
		if mark.Kind != LiveMarkKindDraw && mark.Kind != LiveMarkKindNote {
			return nil, prompts.NewError(prompts.LiveMarkKindUnknown, nil)
		}
		n := len(mark.Points)
		if n > liveMaxPoints || (mark.Kind == LiveMarkKindNote && n != 1) || (mark.Kind == LiveMarkKindDraw && n < 2) {
			return nil, prompts.NewError(prompts.LiveMarkPointsInvalid, nil)
		}
		if len(mark.Targets) > liveMaxTargets {
			return nil, prompts.NewError(prompts.LiveMarkTargetsTooMany, nil)
		}
		cp := LiveMark{Kind: mark.Kind, Text: liveMarkTextLimit(strings.TrimSpace(mark.Text), liveNoteMax), Points: append([]LivePoint(nil), mark.Points...)}
		for _, p := range cp.Points {
			if math.IsNaN(p.X) || math.IsNaN(p.Y) || math.IsInf(p.X, 0) || math.IsInf(p.Y, 0) || p.X < 0 || p.X > 1 || p.Y < 0 || p.Y > 1 {
				return nil, prompts.NewError(prompts.LiveMarkPointRange, nil)
			}
		}
		for _, target := range mark.Targets {
			selector := liveMarkTextLimit(strings.TrimSpace(target.Selector), 1024)
			if selector == "" {
				return nil, prompts.NewError(prompts.LiveMarkTargetSelector, nil)
			}
			cp.Targets = append(cp.Targets, LiveMarkTarget{Selector: selector, Text: liveMarkTextLimit(strings.Join(strings.Fields(target.Text), " "), 120)})
		}
		out = append(out, cp)
	}
	return out, nil
}

func liveMarkTextLimit(s string, max int) string {
	r := []rune(s)
	if len(r) > max {
		return string(r[:max])
	}
	return s
}

func writeLiveMarks(l lang.Tag, b *strings.Builder, marks []LiveMark) {
	if len(marks) == 0 {
		return
	}
	b.WriteString(prompts.Text(l, prompts.LiveMarksHeader, nil))
	for i, mark := range marks {
		kind := prompts.Text(l, prompts.LiveMarkDraw, nil)
		if mark.Kind == LiveMarkKindNote {
			kind = prompts.Text(l, prompts.LiveMarkNote, nil)
		}
		b.WriteString(prompts.Text(l, prompts.LiveMarkLine, prompts.Args{"N": i + 1, "Kind": kind}))
		for j, p := range mark.Points {
			if j > 0 {
				b.WriteString(" →")
			}
			fmt.Fprintf(b, " (%.1f%%, %.1f%%)", p.X*100, p.Y*100)
		}
		b.WriteString("\n")
		if mark.Text != "" {
			b.WriteString(prompts.Text(l, prompts.LiveMarkText, prompts.Args{"Text": mark.Text}))
		}
		for _, target := range mark.Targets {
			b.WriteString(prompts.Text(l, prompts.LiveMarkTarget, prompts.Args{"Selector": target.Selector}))
			if target.Text != "" {
				b.WriteString(prompts.Text(l, prompts.LiveMarkTargetText, prompts.Args{"Text": target.Text}))
			}
			b.WriteString("\n")
		}
	}
}

func writeLiveElement(l lang.Tag, b *strings.Builder, el *LiveElement, anchor bool) {
	if el == nil {
		return
	}
	title := prompts.Text(l, prompts.LiveSelectedElement, nil)
	if anchor {
		title = prompts.Text(l, prompts.LiveAnchorElement, nil)
	}
	fmt.Fprintf(b, "- %s: `%s`\n", title, el.Selector)
	if el.TagName != "" {
		b.WriteString(prompts.Text(l, prompts.LiveElementTag, prompts.Args{"Tag": el.TagName}))
	}
	if el.ID != "" {
		fmt.Fprintf(b, "  id: %s\n", el.ID)
	}
	if len(el.Classes) > 0 {
		fmt.Fprintf(b, "  class: %s\n", strings.Join(el.Classes, " "))
	}
	if el.Text != "" {
		b.WriteString(prompts.Text(l, prompts.LiveElementText, prompts.Args{"Text": el.Text}))
	}
	if len(el.Styles) > 0 {
		keys := make([]string, 0, len(el.Styles))
		for k := range el.Styles {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		parts := make([]string, 0, len(keys))
		for _, k := range keys {
			parts = append(parts, k+": "+el.Styles[k])
		}
		b.WriteString(prompts.Text(l, prompts.LiveElementStyles, prompts.Args{"Styles": strings.Join(parts, "; ")}))
	}
	if el.OuterHTML != "" {
		fmt.Fprintf(b, "  HTML: %s\n", el.OuterHTML)
	}
}

func writeLiveSessionRef(l lang.Tag, b *strings.Builder, sess *LiveSession) {
	if sess == nil {
		return
	}
	if sess.File != "" {
		b.WriteString(prompts.Text(l, prompts.LiveSessionFile, prompts.Args{"File": sess.File}))
	}
	if sess.Selector != "" {
		b.WriteString(prompts.Text(l, prompts.LiveSessionSelector, prompts.Args{"Selector": sess.Selector}))
	}
	if len(sess.Variants) > 0 {
		parts := make([]string, 0, len(sess.Variants))
		for _, v := range sess.Variants {
			if v.Label != "" {
				parts = append(parts, fmt.Sprintf("%d=%s", v.N, v.Label))
			} else {
				parts = append(parts, fmt.Sprint(v.N))
			}
		}
		b.WriteString(prompts.Text(l, prompts.LiveSessionVariants, prompts.Args{"Variants": strings.Join(parts, ", ")}))
	}
}

// RenderLiveCtx renders the "currently looking at" hint for a plain message.
func RenderLiveCtx(l lang.Tag, ctx LiveCtx, sess *LiveSession) string {
	if sess == nil || ctx.Current < 1 {
		return ""
	}
	label := ""
	for _, v := range sess.Variants {
		if v.N == ctx.Current && v.Label != "" {
			label = "(" + v.Label + ")"
		}
	}
	var b strings.Builder
	b.WriteString(prompts.Text(l, prompts.LiveContext, prompts.Args{"SID": sess.ID, "N": ctx.Current, "Label": label}))
	writeLiveParams(l, &b, ctx.Params)
	return b.String()
}

func writeLiveParams(l lang.Tag, b *strings.Builder, params map[string]any) {
	if len(params) == 0 {
		return
	}
	keys := make([]string, 0, len(params))
	for k := range params {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	b.WriteString(prompts.Text(l, prompts.LiveParamsHeader, nil))
	for i, k := range keys {
		if i > 0 {
			b.WriteString(",")
		}
		fmt.Fprintf(b, " %s=%v", k, params[k])
	}
	b.WriteString("\n")
}

// NormalizeLiveParams copies a bounded scalar snapshot, so later client-side
// tuning cannot change an already queued Chat adoption request.
func NormalizeLiveParams(params map[string]any) (map[string]any, error) {
	if len(params) > liveMaxParams {
		return nil, prompts.NewError(prompts.LiveParamsTooMany, nil)
	}
	if len(params) == 0 {
		return nil, nil
	}
	out := make(map[string]any, len(params))
	for k, v := range params {
		if len(k) == 0 || len(k) > 64 {
			return nil, prompts.NewError(prompts.LiveParamNameInvalid, nil)
		}
		switch n := v.(type) {
		case string:
			if len([]rune(n)) > 120 {
				return nil, prompts.NewError(prompts.LiveParamValueTooLong, nil)
			}
		case float64:
			if math.IsNaN(n) || math.IsInf(n, 0) {
				return nil, prompts.NewError(prompts.LiveParamNumberInvalid, nil)
			}
		case int, bool:
		default:
			return nil, prompts.NewError(prompts.LiveParamValueType, nil)
		}
		out[k] = v
	}
	return out, nil
}

// NormalizeLiveVariants validates agent-reported variants.
func NormalizeLiveVariants(vs []LiveVariant) ([]LiveVariant, error) {
	if len(vs) > LiveMaxTotal {
		return nil, prompts.NewError(prompts.LiveVariantsTooMany, prompts.Args{"Max": LiveMaxTotal})
	}
	seen := map[int]bool{}
	out := make([]LiveVariant, 0, len(vs))
	for _, v := range vs {
		if v.N < 1 || v.N > LiveMaxTotal {
			return nil, prompts.NewError(prompts.LiveVariantNumberInvalid, prompts.Args{"N": v.N})
		}
		if seen[v.N] {
			return nil, prompts.NewError(prompts.LiveVariantNumberDuplicate, prompts.Args{"N": v.N})
		}
		seen[v.N] = true
		out = append(out, LiveVariant{N: v.N, Label: clipRunes(strings.TrimSpace(v.Label), 16)})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].N < out[j].N })
	return out, nil
}
