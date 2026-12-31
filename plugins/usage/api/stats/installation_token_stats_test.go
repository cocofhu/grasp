package stats

import (
	"fmt"
	"testing"
	"time"

	"github.com/cocofhu/grasp/plugins/usage/api/tokens"
)

func assertRankConservesTotals(t *testing.T, totals map[string]*tokenModelAgg, rank []TokenStatsModel) {
	t.Helper()
	var want, got int64
	for _, agg := range totals {
		if agg != nil {
			want += agg.total
		}
	}
	for _, row := range rank {
		got += row.Total
		if row.Other && row.Unknown {
			t.Fatalf("other must not be marked unknown: %+v", row)
		}
	}
	if got != want {
		t.Fatalf("ranking total=%d, input total=%d", got, want)
	}
}

// TestBuildModelStatsDemoScenes locks Demo s2/s3/s4: unknown competes by total,
// keeps its identity in the top ten and otherwise contributes to other.
func TestBuildModelStatsDemoScenes(t *testing.T) {
	t.Parallel()

	t.Run("s2_unknown_qualifies_with_other", checkRankedUnknownModel)

	t.Run("s3_unknown_below_top10_folded_into_other", checkFoldedUnknownModel)

	t.Run("s4_at_most_ten_no_other", checkSmallModelRanking)
}

func checkRankedUnknownModel(t *testing.T) {
	totals := map[string]*tokenModelAgg{}
	for i := range 12 {
		totals[fmt.Sprintf("m%02d", i)] = &tokenModelAgg{total: int64(100 - i), source: string(tokens.TokenUsageSourceUpstream)}
	}
	// Unknown + filled bridge totals high enough to enter Top10 independently.
	totals[tokens.TokenUsageModelUnknown] = &tokenModelAgg{total: 95, source: string(tokens.TokenUsageSourceUnknown)}
	totals["bridge-m"] = &tokenModelAgg{total: 94, filled: true, source: string(tokens.TokenUsageSourceBridge)}

	rank := buildModelStats(totals)
	if len(rank) != 11 { // Top10 + other
		t.Fatalf("rank len=%d want 11", len(rank))
	}
	checkTopTenFlags(t, rank)
	assertRankConservesTotals(t, totals, rank)
}

func checkFoldedUnknownModel(t *testing.T) {
	totals := map[string]*tokenModelAgg{}
	for i := range 12 {
		totals[fmt.Sprintf("m%02d", i)] = &tokenModelAgg{
			total:  int64(120 - i*10), // 120,110,...,10
			source: string(tokens.TokenUsageSourceUpstream),
		}
	}
	unkTotal := int64(5)
	totals[tokens.TokenUsageModelUnknown] = &tokenModelAgg{total: unkTotal, source: string(tokens.TokenUsageSourceUnknown)}

	rank := buildModelStats(totals)
	var hasUnk bool
	var other *TokenStatsModel
	for i := range rank {
		r := &rank[i]
		if r.Unknown {
			hasUnk = true
		}
		if r.Other {
			other = r
		}
	}
	if hasUnk {
		t.Fatal("unknown below Top10 must not appear as its own row")
	}
	if other == nil {
		t.Fatal("expected other remainder")
	}
	if other.Unknown {
		t.Fatal("other.Unknown must be false")
	}
	if other.Name != "other" {
		t.Fatalf("other name=%q", other.Name)
	}
	// other = m10(20)+m11(10)+unk(5)=35
	if other.Total != 35 {
		t.Fatalf("other.Total=%d want 35 (must include unknown %d)", other.Total, unkTotal)
	}
	assertRankConservesTotals(t, totals, rank)
}

func checkSmallModelRanking(t *testing.T) {
	totals := map[string]*tokenModelAgg{
		"m00":                         {total: 50, source: string(tokens.TokenUsageSourceUpstream)},
		"m01":                         {total: 40, source: string(tokens.TokenUsageSourceUpstream)},
		"m02":                         {total: 30, source: string(tokens.TokenUsageSourceUpstream)},
		tokens.TokenUsageModelUnknown: {total: 20, source: string(tokens.TokenUsageSourceUnknown)},
	}
	rank := buildModelStats(totals)
	if len(rank) != 4 {
		t.Fatalf("rank=%d want 4", len(rank))
	}
	var hasOther, hasUnk bool
	for _, r := range rank {
		if r.Other {
			hasOther = true
		}
		if r.Unknown {
			hasUnk = true
			if r.Name != "" {
				t.Fatalf("unknown name=%q", r.Name)
			}
		}
	}
	if hasOther {
		t.Fatal("≤10 buckets must not emit other")
	}
	if !hasUnk {
		t.Fatal("unknown must appear under __unknown__ when ≤10")
	}
	assertRankConservesTotals(t, totals, rank)
}

func checkTopTenFlags(t *testing.T, rank []TokenStatsModel) {
	t.Helper()
	var unkIdx = -1
	var hasOther, hasFilled bool
	for i, r := range rank {
		if r.Other {
			hasOther = true
			if r.Unknown {
				t.Fatal("other must not be marked unknown")
			}
			if r.Name != "other" {
				t.Fatalf("other name=%q", r.Name)
			}
		}
		if r.Unknown {
			if unkIdx >= 0 {
				t.Fatal("duplicate unknown row")
			}
			unkIdx = i
			if r.Name != "" {
				t.Fatalf("unknown renamed: %q", r.Name)
			}
			if r.Other {
				t.Fatal("unknown row must not be other")
			}
		}
		if r.Filled {
			hasFilled = true
		}
	}
	if !hasOther {
		t.Fatal("expected other for >10 models")
	}
	if unkIdx < 0 {
		t.Fatal("unknown must appear in ranking independently")
	}
	if unkIdx >= 10 {
		t.Fatalf("unknown must not be forced as extra 11th row, idx=%d", unkIdx)
	}
	if !hasFilled {
		t.Fatal("filled bridge bucket must surface in ranking")
	}
}

func TestBuildModelStatsOrdersTiesByKey(t *testing.T) {
	totals := map[string]*tokenModelAgg{"z": {total: 5}, "a": {total: 5}, "unused": nil}
	rank := buildModelStats(totals)
	if len(rank) != 2 || rank[0].ModelKey != "a" || rank[1].ModelKey != "z" {
		t.Fatalf("tied ranking: %+v", rank)
	}
	assertRankConservesTotals(t, totals, rank)
}

func TestParseTokenStatsWindow(t *testing.T) {
	spec, err := parseTokenStatsWindow(TokenStatsWindow24h)
	if err != nil {
		t.Fatal(err)
	}
	if spec.duration != 24*time.Hour || spec.bucketWidth != TokenStatsBucketHour || spec.days != 0 {
		t.Fatalf("24h spec=%+v", spec)
	}
	spec, err = parseTokenStatsWindow(TokenStatsWindow7d)
	if err != nil {
		t.Fatal(err)
	}
	if spec.days != 7 || spec.bucketWidth != TokenStatsBucketDay || spec.duration != 0 {
		t.Fatalf("7d spec=%+v", spec)
	}
	spec, err = parseTokenStatsWindow("")
	if err != ErrInvalidTokenStatsWindow {
		t.Fatalf("empty window err=%v spec=%+v", err, spec)
	}
	for _, bad := range []string{"1d", "1y", "today"} {
		if _, err := parseTokenStatsWindow(TokenStatsWindow(bad)); err != ErrInvalidTokenStatsWindow {
			t.Fatalf("%s err=%v", bad, err)
		}
	}
}

func TestBuildWindowSlice24h(t *testing.T) {
	loc, err := time.LoadLocation("Asia/Shanghai")
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 7, 25, 20, 30, 0, 0, loc)
	spec := tokenStatsWindowSpec{duration: 24 * time.Hour, bucketWidth: TokenStatsBucketHour}
	cur := buildWindowSlice(now, spec)
	wantStart := time.Date(2026, 7, 24, 20, 30, 0, 0, loc)
	if !cur.hasStart || !cur.start.Equal(wantStart) || !cur.end.Equal(now) {
		t.Fatalf("24h cur=%+v want start=%v end=%v", cur, wantStart, now)
	}
	prev := buildPrevWindowSlice(cur, spec)
	wantPrevStart := time.Date(2026, 7, 23, 20, 30, 0, 0, loc)
	wantPrevEnd := wantStart.Add(-time.Nanosecond)
	if !prev.hasStart || !prev.start.Equal(wantPrevStart) || !prev.end.Equal(wantPrevEnd) {
		t.Fatalf("24h prev=%+v want start=%v end=%v", prev, wantPrevStart, wantPrevEnd)
	}

	spec7 := tokenStatsWindowSpec{days: 7, bucketWidth: TokenStatsBucketDay}
	cur7 := buildWindowSlice(now, spec7)
	want7Start := time.Date(2026, 7, 19, 0, 0, 0, 0, loc)
	if !cur7.start.Equal(want7Start) {
		t.Fatalf("7d calendar start=%v want %v", cur7.start, want7Start)
	}
}

func TestFillBucketKeysHourCrossMidnight(t *testing.T) {
	loc, err := time.LoadLocation("Asia/Shanghai")
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 7, 25, 2, 15, 0, 0, loc)
	start := now.Add(-24 * time.Hour)
	keys := fillBucketKeys(now, start, true, TokenStatsBucketHour, nil)
	if len(keys) != 25 {
		t.Fatalf("len=%d want 25", len(keys))
	}
	if keys[0] != "2026-07-24T02" {
		t.Fatalf("first=%s want 2026-07-24T02", keys[0])
	}
	if keys[len(keys)-1] != "2026-07-25T02" {
		t.Fatalf("last=%s want 2026-07-25T02", keys[len(keys)-1])
	}
	seen := map[string]struct{}{}
	var has24, has25 bool
	for _, k := range keys {
		if _, ok := seen[k]; ok {
			t.Fatalf("duplicate hour key %s", k)
		}
		seen[k] = struct{}{}
		if len(k) >= 10 && k[:10] == "2026-07-24" {
			has24 = true
		}
		if len(k) >= 10 && k[:10] == "2026-07-25" {
			has25 = true
		}
	}
	if !has24 || !has25 {
		t.Fatalf("expected cross-midnight hour keys, got %v", keys)
	}
	if _, ok := seen["2026-07-24T23"]; !ok {
		t.Fatal("missing 2026-07-24T23 (zero-fill hour across midnight)")
	}
}

func TestHourTrendFallBackCountsRepeatedHourOnce(t *testing.T) {
	loc, err := time.LoadLocation("America/New_York")
	if err != nil {
		t.Fatal(err)
	}
	// 01:00-02:00 happens twice on 2026-11-01, so both events share one bucket.
	buckets := map[string]*tokenBucketAgg{}
	for at, input := range map[time.Time]int64{
		time.Date(2026, 11, 1, 5, 30, 0, 0, time.UTC): 10,
		time.Date(2026, 11, 1, 6, 30, 0, 0, time.UTC): 20,
	} {
		key := bucketKey(at.In(loc), TokenStatsBucketHour)
		if buckets[key] == nil {
			buckets[key] = &tokenBucketAgg{}
		}
		buckets[key].input += input
	}
	now := time.Date(2026, 11, 1, 23, 30, 0, 0, loc)
	win := windowSlice{hasStart: true, start: time.Date(2026, 11, 1, 0, 0, 0, 0, loc)}

	trend := bucketsFromAgg(buckets, now, win, TokenStatsBucketHour)

	var sum int64
	seen := map[string]bool{}
	for _, b := range trend {
		if seen[b.Bucket] {
			t.Errorf("duplicate hour bucket %s", b.Bucket)
		}
		seen[b.Bucket] = true
		sum += b.Total
	}
	if sum != 30 {
		t.Errorf("trend sum=%d want 30", sum)
	}
	if len(trend) != 24 {
		t.Errorf("len=%d want 24", len(trend))
	}
}
