package stats

import (
	"context"
	"errors"
	"sort"
	"strings"
	"time"

	"github.com/cocofhu/grasp/plugins/usage/api"
	"github.com/cocofhu/grasp/plugins/usage/api/pricing"
	"github.com/cocofhu/grasp/plugins/usage/api/statstime"
)

const (
	globalTokenStatsTopModels = 10

	// tokenStatsMaxHourSpan caps hour-granularity trends (bucket count guard).
	tokenStatsMaxHourSpan = 14 * 24 * time.Hour
)

// ErrInvalidTokenStatsRange is returned for malformed from/to query values.
var ErrInvalidTokenStatsRange = errors.New("invalid token-stats range")

// GlobalTokenStatsQuery filters token aggregation.
type GlobalTokenStatsQuery struct {
	Window           TokenStatsWindow // ignored when From is set
	From             string           // optional local date YYYY-MM-DD (inclusive)
	To               string           // optional local date YYYY-MM-DD (inclusive)
	Granularity      TokenStatsBucket // optional override
	Timezone         string
	UTCOffsetMinutes *int
	Source           GlobalTokenStatsSource
	Status           string // ok|failed|cancelled
	Phase            string // chat
	ModelKey         string
	SessionID        string
	Now              time.Time
}

// GlobalTokenStatsKPI is overview counters for the analytics page.
type GlobalTokenStatsKPI struct {
	Total             int64    `json:"total"`
	PrevTotal         *int64   `json:"prevTotal,omitempty"`
	DeltaPct          *float64 `json:"deltaPct,omitempty"`
	InputTokens       int64    `json:"inputTokens"`
	OutputTokens      int64    `json:"outputTokens"`
	CacheReadTokens   int64    `json:"cacheReadTokens"`
	CacheWriteTokens  int64    `json:"cacheWriteTokens"`
	ConversationTotal int64    `json:"conversationTotal"`
	FailedTotal       int64    `json:"failedTotal"`
	ThreadCount       int      `json:"threadCount"`
	ModelCount        int      `json:"modelCount"`
	EventCount        int      `json:"eventCount"`
	// CacheHitRate is cacheRead / (input + cacheRead + cacheWrite), 0..1.
	CacheHitRate  float64  `json:"cacheHitRate"`
	Cost          float64  `json:"cost"`
	PrevCost      *float64 `json:"prevCost,omitempty"`
	CostDeltaPct  *float64 `json:"costDeltaPct,omitempty"`
	UnpricedTotal int64    `json:"unpricedTotal"`
}

// GlobalTokenStatsNamedBucket is a generic name→total slice (phase, status…).
type GlobalTokenStatsNamedBucket struct {
	Key              string  `json:"key,omitempty"`
	Name             string  `json:"name"`
	Total            int64   `json:"total"`
	InputTokens      int64   `json:"inputTokens,omitempty"`
	OutputTokens     int64   `json:"outputTokens,omitempty"`
	CacheReadTokens  int64   `json:"cacheReadTokens,omitempty"`
	CacheWriteTokens int64   `json:"cacheWriteTokens,omitempty"`
	Cost             float64 `json:"cost,omitempty"`
	Count            int     `json:"count,omitempty"`
	Other            bool    `json:"other,omitempty"`
}

// GlobalTokenStatsTreeNode is one node of the source and session tree.
type GlobalTokenStatsTreeNode struct {
	Key      string                     `json:"key"`
	Name     string                     `json:"name"`
	Kind     string                     `json:"kind"` // conversation|session
	Value    int64                      `json:"value"`
	Cost     float64                    `json:"cost,omitempty"`
	Children []GlobalTokenStatsTreeNode `json:"children,omitempty"`
}

// GlobalTokenStatsSeries is a multi-line trend group (Top models).
type GlobalTokenStatsSeries struct {
	Key   string                  `json:"key"`
	Name  string                  `json:"name"`
	Trend []TokenStatsTrendBucket `json:"trend"`
}

// GlobalTokenStatsFilterOption is a dropdown option for model filters.
type GlobalTokenStatsFilterOption struct {
	Key  string `json:"key"`
	Name string `json:"name"`
}

// GlobalTokenStatsFilterOptions lists available filter values in the window.
type GlobalTokenStatsFilterOptions struct {
	Models []GlobalTokenStatsFilterOption `json:"models"`
}

// GlobalTokenStatsRange echoes the resolved current window (local time).
type GlobalTokenStatsRange struct {
	Start *time.Time `json:"start,omitempty"`
	End   time.Time  `json:"end"`
}

// GlobalTokenStatsResult is GET /api/stats/token payload.
type GlobalTokenStatsResult struct {
	Accounting     api.AccountingStatus          `json:"accounting"`
	Window         TokenStatsWindow              `json:"window"`
	BucketWidth    TokenStatsBucket              `json:"bucketWidth"`
	Timezone       string                        `json:"timezone"`
	Range          GlobalTokenStatsRange         `json:"range"`
	Currency       string                        `json:"currency"`
	Empty          bool                          `json:"empty"`
	KPI            GlobalTokenStatsKPI           `json:"kpi"`
	Trend          []TokenStatsTrendBucket       `json:"trend"`
	PrevTrend      []TokenStatsTrendBucket       `json:"prevTrend"`
	Composition    TokenStatsComposition         `json:"composition"`
	ModelRanking   []TokenStatsModel             `json:"modelRanking"`
	Sources        []GlobalTokenStatsNamedBucket `json:"sources"`
	Statuses       []GlobalTokenStatsNamedBucket `json:"statuses"`
	Phases         []GlobalTokenStatsNamedBucket `json:"phases"`
	WeekHour       [][]int64                     `json:"weekHour"`
	Tree           []GlobalTokenStatsTreeNode    `json:"tree"`
	ModelTrends    []GlobalTokenStatsSeries      `json:"modelTrends"`
	UnpricedModels []string                      `json:"unpricedModels"`
	FilterOptions  GlobalTokenStatsFilterOptions `json:"filterOptions"`
}

type windowSlice struct {
	start    time.Time
	end      time.Time
	hasStart bool
}

// GlobalTokenStats aggregates ledger usage with optional filters.
func (s *Service) GlobalTokenStats(ctx context.Context, q GlobalTokenStatsQuery) (GlobalTokenStatsResult, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	ctx, cancel := context.WithTimeout(ctx, tokenStatsTimeout)
	defer cancel()

	loc, tzLabel, err := statstime.Location(q.Timezone, q.UTCOffsetMinutes)
	if err != nil {
		return GlobalTokenStatsResult{}, err
	}
	now := q.Now
	if now.IsZero() {
		now = time.Now().UTC()
	}
	nowLocal := now.In(loc)

	plan, err := resolveGlobalWindow(q, nowLocal)
	if err != nil {
		return GlobalTokenStatsResult{}, err
	}
	window, bucketWidth, curWin, prevWin := plan.window, plan.bucketWidth, plan.cur, plan.prev

	prices := pricing.Load(s.Pricing)
	var since *time.Time
	if prevWin.hasStart {
		t := prevWin.start
		since = &t
	} else if curWin.hasStart {
		t := curWin.start
		since = &t
	}
	rows, err := s.loadLedgerTokenUsageRows(ctx, q, since, prices)
	if err != nil {
		return GlobalTokenStatsResult{}, err
	}

	modelSeen := map[string]struct{}{}
	unpriced := map[string]struct{}{}
	for _, row := range rows {
		if err := ctx.Err(); err != nil {
			return GlobalTokenStatsResult{}, ErrTokenStatsTimeout
		}
		modelSeen[row.ModelKey] = struct{}{}
		if !row.priced {
			unpriced[row.ModelKey] = struct{}{}
		}
	}
	filterOptions := buildFilterOptions(modelSeen)
	accounting, err := s.accounting(ctx, q, curWin)
	if err != nil {
		return GlobalTokenStatsResult{}, err
	}

	rangeOut := GlobalTokenStatsRange{End: curWin.end}
	if curWin.hasStart {
		st := curWin.start
		rangeOut.Start = &st
	}
	base := GlobalTokenStatsResult{
		Accounting:     accounting,
		Window:         window,
		BucketWidth:    bucketWidth,
		Timezone:       tzLabel,
		Range:          rangeOut,
		Currency:       prices.Currency,
		Empty:          true,
		Trend:          []TokenStatsTrendBucket{},
		PrevTrend:      []TokenStatsTrendBucket{},
		ModelRanking:   []TokenStatsModel{},
		Sources:        []GlobalTokenStatsNamedBucket{},
		Statuses:       []GlobalTokenStatsNamedBucket{},
		Phases:         []GlobalTokenStatsNamedBucket{},
		WeekHour:       emptyWeekHour(),
		Tree:           []GlobalTokenStatsTreeNode{},
		ModelTrends:    []GlobalTokenStatsSeries{},
		UnpricedModels: []string{},
		FilterOptions:  filterOptions,
	}
	if len(rows) == 0 {
		return base, nil
	}

	return summarizeTokenWindows(base, plan, rows, nowLocal, unpriced), nil
}

func summarizeTokenWindows(base GlobalTokenStatsResult, plan globalWindowPlan, filtered []pricedEvent, nowLocal time.Time, unpriced map[string]struct{}) GlobalTokenStatsResult {
	loc := nowLocal.Location()
	window, bucketWidth, curWin, prevWin := plan.window, plan.bucketWidth, plan.cur, plan.prev
	curRows := filterRowsByWindow(filtered, curWin, loc)
	prevRows := filterRowsByWindow(filtered, prevWin, loc)

	trendEnd := nowLocal
	if window == TokenStatsWindowCustom {
		trendEnd = curWin.end
	}
	if len(curRows) == 0 {
		base.Trend = bucketsFromAgg(nil, trendEnd, curWin, bucketWidth)
		return base
	}

	curAgg := aggregateGlobalRows(curRows, loc, bucketWidth)
	prevAgg := aggregateGlobalRows(prevRows, loc, bucketWidth)

	kpi := buildGlobalKPI(curAgg, prevAgg)
	trend := bucketsFromAgg(curAgg.buckets, trendEnd, curWin, bucketWidth)
	prevNow := plan.prevEnd
	prevTrend := bucketsFromAgg(prevAgg.buckets, prevNow, prevWin, bucketWidth)

	modelRank, modelTrends := buildGlobalModelStats(curAgg)
	unpricedList := make([]string, 0, len(unpriced))
	for k := range unpriced {
		if _, ok := curAgg.models[k]; ok {
			unpricedList = append(unpricedList, k)
		}
	}
	sort.Strings(unpricedList)

	out := base
	out.Empty = false
	out.KPI = kpi
	out.Trend = trend
	out.PrevTrend = prevTrend
	out.Composition = curAgg.composition
	out.ModelRanking = modelRank
	out.Sources = namedBucketsFromAgg(curAgg.sources)
	out.Statuses = namedBucketsFromAgg(curAgg.statuses)
	out.Phases = namedBucketsFromAgg(curAgg.phases)
	out.WeekHour = curAgg.weekHour
	out.Tree = buildTokenTree(curAgg)
	out.ModelTrends = modelTrends
	out.UnpricedModels = unpricedList
	return out
}

type globalWindowPlan struct {
	window      TokenStatsWindow
	bucketWidth TokenStatsBucket
	cur, prev   windowSlice
	prevEnd     time.Time
}

// resolveGlobalWindow turns preset / custom range + granularity into slices.
func resolveGlobalWindow(q GlobalTokenStatsQuery, nowLocal time.Time) (globalWindowPlan, error) {
	from := strings.TrimSpace(q.From)
	to := strings.TrimSpace(q.To)
	gran := TokenStatsBucket(strings.TrimSpace(string(q.Granularity)))
	if gran != tokenStatsBucketUnset && gran != TokenStatsBucketHour && gran != TokenStatsBucketDay && gran != TokenStatsBucketWeek {
		return globalWindowPlan{}, ErrInvalidTokenStatsWindow
	}
	loc := nowLocal.Location()

	if from != "" || to != "" {
		if from == "" {
			return globalWindowPlan{}, ErrInvalidTokenStatsRange
		}
		start, err := time.ParseInLocation("2006-01-02", from, loc)
		if err != nil {
			return globalWindowPlan{}, ErrInvalidTokenStatsRange
		}
		end := nowLocal
		if to != "" {
			tday, err := time.ParseInLocation("2006-01-02", to, loc)
			if err != nil {
				return globalWindowPlan{}, ErrInvalidTokenStatsRange
			}
			if e := tday.AddDate(0, 0, 1).Add(-time.Nanosecond); e.Before(end) {
				end = e
			}
		}
		if !start.Before(end) {
			return globalWindowPlan{}, ErrInvalidTokenStatsRange
		}
		span := end.Sub(start)
		bw := TokenStatsBucketDay
		switch {
		case span <= 2*24*time.Hour:
			bw = TokenStatsBucketHour
		case span > 120*24*time.Hour:
			bw = TokenStatsBucketWeek
		}
		bw = applyGranularity(bw, gran, span, true)
		cur := windowSlice{start: start, end: end, hasStart: true}
		prevEnd := start.Add(-time.Nanosecond)
		prev := windowSlice{start: start.Add(-span - time.Nanosecond), end: prevEnd, hasStart: true}
		return globalWindowPlan{window: TokenStatsWindowCustom, bucketWidth: bw, cur: cur, prev: prev, prevEnd: prevEnd}, nil
	}

	window := TokenStatsWindow(strings.TrimSpace(string(q.Window)))
	if window == tokenStatsWindowUnset {
		window = TokenStatsWindowAll
	}
	spec, err := parseTokenStatsWindow(window)
	if err != nil {
		return globalWindowPlan{}, err
	}
	cur := buildWindowSlice(nowLocal, spec)
	prev := buildPrevWindowSlice(cur, spec)
	span := time.Duration(0)
	if cur.hasStart {
		span = cur.end.Sub(cur.start)
	}
	bw := applyGranularity(spec.bucketWidth, gran, span, cur.hasStart)
	prevEnd := nowLocal
	if spec.duration > 0 {
		prevEnd = nowLocal.Add(-spec.duration)
	} else if spec.days > 0 {
		prevEnd = nowLocal.AddDate(0, 0, -spec.days)
	}
	return globalWindowPlan{window: window, bucketWidth: bw, cur: cur, prev: prev, prevEnd: prevEnd}, nil
}

// applyGranularity honours an explicit granularity unless it would explode the
// bucket count (hour over an unbounded or > 14 day span falls back).
func applyGranularity(def, gran TokenStatsBucket, span time.Duration, bounded bool) TokenStatsBucket {
	if gran == tokenStatsBucketUnset {
		return def
	}
	if gran == TokenStatsBucketHour && (!bounded || span > tokenStatsMaxHourSpan) {
		return def
	}
	return gran
}

func buildWindowSlice(nowLocal time.Time, spec tokenStatsWindowSpec) windowSlice {
	if spec.duration > 0 {
		return windowSlice{start: nowLocal.Add(-spec.duration), end: nowLocal, hasStart: true}
	}
	if spec.days <= 0 {
		return windowSlice{end: nowLocal, hasStart: false}
	}
	// Inclusive local-day window: today and the previous (days-1) local days.
	startDay := statstime.StartOfDay(nowLocal).AddDate(0, 0, -(spec.days - 1))
	return windowSlice{start: startDay, end: nowLocal, hasStart: true}
}

func buildPrevWindowSlice(cur windowSlice, spec tokenStatsWindowSpec) windowSlice {
	if !cur.hasStart {
		return windowSlice{hasStart: false}
	}
	if spec.duration > 0 {
		prevEnd := cur.start.Add(-time.Nanosecond)
		prevStart := cur.start.Add(-spec.duration)
		return windowSlice{start: prevStart, end: prevEnd, hasStart: true}
	}
	if spec.days <= 0 {
		return windowSlice{hasStart: false}
	}
	prevEnd := cur.start.Add(-time.Nanosecond)
	prevStart := statstime.StartOfDay(prevEnd).AddDate(0, 0, -(spec.days - 1))
	return windowSlice{start: prevStart, end: prevEnd, hasStart: true}
}

func filterRowsByWindow(rows []pricedEvent, win windowSlice, loc *time.Location) []pricedEvent {
	if !win.hasStart {
		return rows
	}
	out := make([]pricedEvent, 0, len(rows))
	for _, row := range rows {
		local := row.CreatedAt.In(loc)
		if local.Before(win.start) || local.After(win.end) {
			continue
		}
		out = append(out, row)
	}
	return out
}

type tokenBucketAgg struct {
	input, output, cacheRead, cacheWrite int64
	conversation, failed                 int64
	cost                                 float64
}

type globalAgg struct {
	buckets         map[string]*tokenBucketAgg
	composition     TokenStatsComposition
	conversationTot int64
	failedTot       int64
	cost            float64
	unpricedTot     int64
	events          int
	models          map[string]*tokenModelAgg
	modelCost       map[string]float64
	sources         map[string]*namedAgg
	statuses        map[string]*namedAgg
	phases          map[string]*namedAgg
	modelBuckets    map[string]map[string]*tokenBucketAgg
	sessionSet      map[string]struct{}
	weekHour        [][]int64
	tree            *treeAgg
}

type namedAgg struct {
	total                                int64
	input, output, cacheRead, cacheWrite int64
	cost                                 float64
	count                                int
}

func (n *namedAgg) add(u api.Event, cost float64) {
	n.total += u.Total()
	n.input += u.InputTokens
	n.output += u.OutputTokens
	n.cacheRead += u.CacheReadTokens
	n.cacheWrite += u.CacheWriteTokens
	n.cost += cost
	n.count++
}

type treeAgg struct {
	name     string
	total    int64
	cost     float64
	children map[string]*treeAgg
	kind     string
}

func (t *treeAgg) child(key, name, kind string) *treeAgg {
	if t.children == nil {
		t.children = map[string]*treeAgg{}
	}
	c := t.children[key]
	if c == nil {
		c = &treeAgg{name: name, kind: kind}
		t.children[key] = c
	}
	if c.name == "" {
		c.name = name
	}
	return c
}

func emptyWeekHour() [][]int64 {
	out := make([][]int64, 7)
	for i := range out {
		out[i] = make([]int64, 24)
	}
	return out
}

// isoWeekday maps Go weekday onto Monday=0 … Sunday=6.
func isoWeekday(t time.Time) int {
	return (int(t.Weekday()) + 6) % 7
}

func aggregateGlobalRows(rows []pricedEvent, loc *time.Location, bucketWidth TokenStatsBucket) *globalAgg {
	agg := &globalAgg{
		buckets:      map[string]*tokenBucketAgg{},
		models:       map[string]*tokenModelAgg{},
		modelCost:    map[string]float64{},
		sources:      map[string]*namedAgg{},
		statuses:     map[string]*namedAgg{},
		phases:       map[string]*namedAgg{},
		modelBuckets: map[string]map[string]*tokenBucketAgg{},
		sessionSet:   map[string]struct{}{},
		weekHour:     emptyWeekHour(),
		tree:         &treeAgg{},
	}
	for _, row := range rows {
		local := row.CreatedAt.In(loc)
		total := row.Total()
		agg.events++
		key := bucketKey(local, bucketWidth)
		b := agg.buckets[key]
		if b == nil {
			b = &tokenBucketAgg{}
			agg.buckets[key] = b
		}
		addUsageToBucket(b, row.Event)
		b.cost += row.cost
		if isFailedStatus(row.Status) {
			b.failed += total
			agg.failedTot += total
		}
		agg.weekHour[isoWeekday(local)][local.Hour()] += total

		agg.composition.InputTokens += row.InputTokens
		agg.composition.OutputTokens += row.OutputTokens
		agg.composition.CacheReadTokens += row.CacheReadTokens
		agg.composition.CacheWriteTokens += row.CacheWriteTokens
		agg.composition.Total += total
		agg.cost += row.cost
		if !row.priced {
			agg.unpricedTot += total
		}

		agg.conversationTot += total
		if row.SessionID != "" {
			agg.sessionSet[row.SessionID] = struct{}{}
		}

		namedAddTo(agg.sources, string(row.Source), row)
		namedAddTo(agg.statuses, string(row.Status), row)
		namedAddTo(agg.phases, orDefault(string(row.Phase), string(api.PhaseChat)), row)

		addTreeRow(agg.tree, row)

		agg.addModelUsage(row, key)
	}
	return agg
}

func (agg *globalAgg) addModelUsage(row pricedEvent, key string) {
	model := agg.models[row.ModelKey]
	if model == nil {
		model = &tokenModelAgg{}
		agg.models[row.ModelKey] = model
		agg.modelBuckets[row.ModelKey] = map[string]*tokenBucketAgg{}
	}
	model.total += row.Total()
	model.filled = model.filled || row.ModelFilled
	if row.ModelSource != api.ModelSourceUnset {
		model.source = string(row.ModelSource)
	}
	agg.modelCost[row.ModelKey] += row.cost
	buckets := agg.modelBuckets[row.ModelKey]
	if buckets[key] == nil {
		buckets[key] = &tokenBucketAgg{}
	}
	addUsageToBucket(buckets[key], row.Event)
}

func orDefault(v, def string) string {
	if strings.TrimSpace(v) == "" {
		return def
	}
	return v
}

func isFailedStatus(s api.Status) bool {
	return s == api.StatusFailed || s == api.StatusCancelled
}

func namedAddTo(m map[string]*namedAgg, key string, row pricedEvent) {
	n := m[key]
	if n == nil {
		n = &namedAgg{}
		m[key] = n
	}
	n.add(row.Event, row.cost)
}

func addTreeRow(p *treeAgg, row pricedEvent) {
	total := row.Total()
	mid := p.child("_conversation", "Conversation", "conversation")
	mid.total += total
	mid.cost += row.cost
	if row.SessionID != "" {
		session := mid.child(row.SessionID, row.SessionID, "session")
		session.total += total
		session.cost += row.cost
	}
}

func buildTokenTree(cur *globalAgg) []GlobalTokenStatsTreeNode {
	var walk func(key string, t *treeAgg) GlobalTokenStatsTreeNode
	walk = func(key string, t *treeAgg) GlobalTokenStatsTreeNode {
		n := GlobalTokenStatsTreeNode{Key: key, Name: t.name, Kind: t.kind, Value: t.total, Cost: t.cost}
		for ck, c := range t.children {
			n.Children = append(n.Children, walk(ck, c))
		}
		sort.Slice(n.Children, func(i, j int) bool {
			if n.Children[i].Value != n.Children[j].Value {
				return n.Children[i].Value > n.Children[j].Value
			}
			return n.Children[i].Key < n.Children[j].Key
		})
		return n
	}
	root := walk("", cur.tree)
	if root.Children == nil {
		return []GlobalTokenStatsTreeNode{}
	}
	return root.Children
}

func namedBucketsFromAgg(m map[string]*namedAgg) []GlobalTokenStatsNamedBucket {
	out := make([]GlobalTokenStatsNamedBucket, 0, len(m))
	for k, a := range m {
		out = append(out, GlobalTokenStatsNamedBucket{
			Key: k, Name: k, Total: a.total,
			InputTokens: a.input, OutputTokens: a.output,
			CacheReadTokens: a.cacheRead, CacheWriteTokens: a.cacheWrite,
			Cost: a.cost, Count: a.count,
		})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Total != out[j].Total {
			return out[i].Total > out[j].Total
		}
		return out[i].Key < out[j].Key
	})
	return out
}

func addUsageToBucket(b *tokenBucketAgg, u api.Event) {
	b.input += u.InputTokens
	b.output += u.OutputTokens
	b.cacheRead += u.CacheReadTokens
	b.cacheWrite += u.CacheWriteTokens
	tot := u.Total()
	b.conversation += tot
}

func bucketsFromAgg(buckets map[string]*tokenBucketAgg, nowLocal time.Time, win windowSlice, bucketWidth TokenStatsBucket) []TokenStatsTrendBucket {
	present := map[string]struct{}{}
	for k := range buckets {
		present[k] = struct{}{}
	}
	var start time.Time
	hasStart := win.hasStart
	if hasStart {
		start = win.start
	}
	keys := fillBucketKeys(nowLocal, start, hasStart, bucketWidth, present)
	out := make([]TokenStatsTrendBucket, 0, len(keys))
	for _, k := range keys {
		b := buckets[k]
		if b == nil {
			out = append(out, TokenStatsTrendBucket{Bucket: k})
			continue
		}
		out = append(out, TokenStatsTrendBucket{
			Bucket:            k,
			Total:             b.input + b.output + b.cacheRead + b.cacheWrite,
			ConversationTotal: b.conversation,
			FailedTotal:       b.failed,
			InputTokens:       b.input,
			OutputTokens:      b.output,
			CacheReadTokens:   b.cacheRead,
			CacheWriteTokens:  b.cacheWrite,
			Cost:              b.cost,
		})
	}
	return out
}

func buildGlobalKPI(cur, prev *globalAgg) GlobalTokenStatsKPI {
	kpi := GlobalTokenStatsKPI{
		Total:             cur.composition.Total,
		InputTokens:       cur.composition.InputTokens,
		OutputTokens:      cur.composition.OutputTokens,
		CacheReadTokens:   cur.composition.CacheReadTokens,
		CacheWriteTokens:  cur.composition.CacheWriteTokens,
		ConversationTotal: cur.conversationTot,
		FailedTotal:       cur.failedTot,
		ThreadCount:       len(cur.sessionSet),
		ModelCount:        len(cur.models),
		EventCount:        cur.events,
		Cost:              cur.cost,
		UnpricedTotal:     cur.unpricedTot,
	}
	if denom := cur.composition.InputTokens + cur.composition.CacheReadTokens + cur.composition.CacheWriteTokens; denom > 0 {
		kpi.CacheHitRate = float64(cur.composition.CacheReadTokens) / float64(denom)
	}
	if prev != nil && prev.composition.Total > 0 {
		pt := prev.composition.Total
		kpi.PrevTotal = &pt
		delta := (float64(cur.composition.Total-prev.composition.Total) / float64(prev.composition.Total)) * 100
		kpi.DeltaPct = &delta
	}
	if prev != nil && prev.cost > 0 {
		pc := prev.cost
		kpi.PrevCost = &pc
		delta := (cur.cost - prev.cost) / prev.cost * 100
		kpi.CostDeltaPct = &delta
	}
	return kpi
}

func trendFromBuckets(buckets map[string]*tokenBucketAgg) []TokenStatsTrendBucket {
	if len(buckets) == 0 {
		return []TokenStatsTrendBucket{}
	}
	keys := make([]string, 0, len(buckets))
	for k := range buckets {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	out := make([]TokenStatsTrendBucket, 0, len(keys))
	for _, k := range keys {
		b := buckets[k]
		out = append(out, TokenStatsTrendBucket{
			Bucket:            k,
			Total:             b.input + b.output + b.cacheRead + b.cacheWrite,
			ConversationTotal: b.conversation,
			Cost:              b.cost,
		})
	}
	return out
}

func buildGlobalModelStats(cur *globalAgg) ([]TokenStatsModel, []GlobalTokenStatsSeries) {
	_, ranking := buildModelStats(cur.models, "")
	topKeys := make(map[string]struct{}, len(ranking))
	for i := range ranking {
		row := &ranking[i]
		if row.Other {
			continue
		}
		topKeys[row.ModelKey] = struct{}{}
		addModelBucketParts(row, cur.modelBuckets[row.ModelKey])
		row.Cost = cur.modelCost[row.ModelKey]
	}
	for i := range ranking {
		if !ranking[i].Other {
			continue
		}
		for key, buckets := range cur.modelBuckets {
			if _, ok := topKeys[key]; ok {
				continue
			}
			addModelBucketParts(&ranking[i], buckets)
			ranking[i].Cost += cur.modelCost[key]
		}
	}
	series := make([]GlobalTokenStatsSeries, 0, len(ranking))
	for _, m := range ranking {
		if m.Other {
			continue
		}
		series = append(series, GlobalTokenStatsSeries{
			Key: m.ModelKey, Name: m.Name,
			Trend: trendFromBuckets(cur.modelBuckets[m.ModelKey]),
		})
	}
	return ranking, series
}

func addModelBucketParts(row *TokenStatsModel, buckets map[string]*tokenBucketAgg) {
	for _, bucket := range buckets {
		if bucket == nil {
			continue
		}
		row.InputTokens += bucket.input
		row.OutputTokens += bucket.output
		row.CacheReadTokens += bucket.cacheRead
		row.CacheWriteTokens += bucket.cacheWrite
	}
}

func buildFilterOptions(models map[string]struct{}) GlobalTokenStatsFilterOptions {
	options := make([]GlobalTokenStatsFilterOption, 0, len(models))
	for key := range models {
		options = append(options, GlobalTokenStatsFilterOption{Key: key, Name: key})
	}
	sort.Slice(options, func(i, j int) bool { return options[i].Key < options[j].Key })
	return GlobalTokenStatsFilterOptions{Models: options}
}
