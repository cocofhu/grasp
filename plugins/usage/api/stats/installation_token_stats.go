package stats

import (
	"errors"
	"fmt"
	"sort"
	"strconv"
	"time"

	"github.com/cocofhu/grasp/plugins/usage/api/statstime"
	"github.com/cocofhu/grasp/plugins/usage/api/tokens"
)

// Token-stats window presets and errors.
const (
	// tokenStatsTimeout is the server-side soft deadline for large ledger scans.
	tokenStatsTimeout = 30 * time.Second
)

var (
	// ErrInvalidTokenStatsWindow is returned for unknown window query values.
	ErrInvalidTokenStatsWindow = errors.New("invalid token-stats window")
	// ErrTokenStatsTimeout is returned when aggregation exceeds the soft deadline
	// (clients should treat as retryable).
	ErrTokenStatsTimeout = errors.New("token-stats aggregation timed out")
)

// TokenStatsTrendBucket is one hour, day, or week bucket with totals, source split, and
// four components (sum of all reported sources in the bucket).
type TokenStatsTrendBucket struct {
	Bucket           string `json:"bucket"`
	Total            int64  `json:"total"`
	InputTokens      int64  `json:"inputTokens"`
	OutputTokens     int64  `json:"outputTokens"`
	CacheReadTokens  int64  `json:"cacheReadTokens"`
	CacheWriteTokens int64  `json:"cacheWriteTokens"`
	// ConversationTotal / FailedTotal / Cost are populated by global stats only.
	ConversationTotal int64   `json:"conversationTotal,omitempty"`
	FailedTotal       int64   `json:"failedTotal,omitempty"`
	Cost              float64 `json:"cost,omitempty"`
}

// TokenStatsComposition is the four-component sum for the selected window.
type TokenStatsComposition struct {
	InputTokens      int64 `json:"inputTokens"`
	OutputTokens     int64 `json:"outputTokens"`
	CacheReadTokens  int64 `json:"cacheReadTokens"`
	CacheWriteTokens int64 `json:"cacheWriteTokens"`
	Total            int64 `json:"total"`
}

// TokenStatsModel is one model-composition / model-ranking row.
type TokenStatsModel struct {
	ModelKey         string `json:"modelKey"`
	Name             string `json:"name"`
	Total            int64  `json:"total"`
	InputTokens      int64  `json:"inputTokens,omitempty"`
	OutputTokens     int64  `json:"outputTokens,omitempty"`
	CacheReadTokens  int64  `json:"cacheReadTokens,omitempty"`
	CacheWriteTokens int64  `json:"cacheWriteTokens,omitempty"`
	// Unknown marks usage with no known model. Like any other bucket,
	// it appears in ranking only when its total places it in Top10; otherwise
	// its usage is folded into other. other.Unknown must stay false.
	Unknown bool `json:"unknown,omitempty"`
	// Other marks Top10 remainder (all buckets outside Top10, including unknown
	// if it did not qualify). other is not unknown.
	Other bool `json:"other,omitempty"`
	// Filled is true when the bucket includes ACP_BRIDGE_MODEL backfill.
	Filled bool `json:"filled,omitempty"`
	// Source: upstream | via ACP_BRIDGE_MODEL | unknown (omitted for other).
	Source string `json:"source,omitempty"`
	// Cost is the estimated spend (global stats only).
	Cost float64 `json:"cost,omitempty"`
}

// tokenStatsWindowSpec is the parsed window preset.
// Calendar windows (7d/30d/90d) use days; rolling 24h uses duration; all uses neither.
type tokenStatsWindowSpec struct {
	days        int
	duration    time.Duration
	bucketWidth TokenStatsBucket
}

func parseTokenStatsWindow(window TokenStatsWindow) (tokenStatsWindowSpec, error) {
	switch window {
	case TokenStatsWindow24h:
		return tokenStatsWindowSpec{duration: 24 * time.Hour, bucketWidth: TokenStatsBucketHour}, nil
	case TokenStatsWindow7d:
		return tokenStatsWindowSpec{days: 7, bucketWidth: TokenStatsBucketDay}, nil
	case TokenStatsWindow30d:
		return tokenStatsWindowSpec{days: 30, bucketWidth: TokenStatsBucketDay}, nil
	case TokenStatsWindow90d:
		return tokenStatsWindowSpec{days: 90, bucketWidth: TokenStatsBucketDay}, nil
	case TokenStatsWindowAll:
		return tokenStatsWindowSpec{bucketWidth: TokenStatsBucketWeek}, nil
	default:
		return tokenStatsWindowSpec{}, ErrInvalidTokenStatsWindow
	}
}

func truncateLocalHour(t time.Time) time.Time {
	y, m, d := t.Date()
	return time.Date(y, m, d, t.Hour(), 0, 0, 0, t.Location())
}

func bucketKey(local time.Time, width TokenStatsBucket) string {
	if width == TokenStatsBucketHour {
		return local.Format("2006-01-02T15")
	}
	if width == TokenStatsBucketWeek {
		y, w := local.ISOWeek()
		return fmt.Sprintf("%04d-W%02d", y, w)
	}
	return local.Format("2006-01-02")
}

func fillHourBucketKeys(nowLocal, windowStart time.Time, hasStart bool, present map[string]struct{}) []string {
	start := truncateLocalHour(nowLocal)
	if hasStart {
		start = windowStart
	} else {
		for k := range present {
			t, ok := parseHourKey(k, nowLocal.Location())
			if !ok {
				continue
			}
			if t.Before(start) {
				start = t
			}
		}
	}
	// Offset changes can repeat a wall-clock hour or start one off the hour,
	// so collect the distinct local hours between the transitions.
	seen := map[string]struct{}{}
	var keys []string
	for t := start; !t.After(nowLocal); t = nextLocalHourStep(t) {
		k := bucketKey(t, TokenStatsBucketHour)
		if _, ok := seen[k]; !ok {
			seen[k] = struct{}{}
			keys = append(keys, k)
		}
	}
	sort.Strings(keys)
	return keys
}

// nextLocalHourStep returns the next local hour boundary after t, or the next
// offset transition if that comes first.
func nextLocalHourStep(t time.Time) time.Time {
	next := t.Add(time.Hour - time.Duration(t.Minute())*time.Minute -
		time.Duration(t.Second())*time.Second - time.Duration(t.Nanosecond()))
	if _, transition := t.ZoneBounds(); transition.After(t) && transition.Before(next) {
		return transition
	}
	return next
}

func parseHourKey(key string, loc *time.Location) (time.Time, bool) {
	t, err := time.ParseInLocation("2006-01-02T15", key, loc)
	if err != nil {
		return time.Time{}, false
	}
	return t, true
}

func fillBucketKeys(nowLocal, windowStart time.Time, hasStart bool, width TokenStatsBucket, present map[string]struct{}) []string {
	if width == TokenStatsBucketHour {
		return fillHourBucketKeys(nowLocal, windowStart, hasStart, present)
	}
	if width == TokenStatsBucketWeek {
		var start time.Time
		if hasStart {
			start = windowStart
		} else {
			// Earliest present week, or now if somehow empty (caller guards empty).
			start = nowLocal
			for k := range present {
				t, ok := parseWeekKey(k, nowLocal.Location())
				if !ok {
					continue
				}
				if t.Before(start) {
					start = t
				}
			}
		}
		start = startOfISOWeek(start)
		end := startOfISOWeek(nowLocal)
		var keys []string
		for t := start; !t.After(end); t = t.AddDate(0, 0, 7) {
			keys = append(keys, bucketKey(t, TokenStatsBucketWeek))
		}
		return keys
	}

	start := windowStart
	if !hasStart {
		start = statstime.StartOfDay(nowLocal)
		for k := range present {
			t, err := time.ParseInLocation("2006-01-02", k, nowLocal.Location())
			if err != nil {
				continue
			}
			if t.Before(start) {
				start = t
			}
		}
	}
	end := statstime.StartOfDay(nowLocal)
	var keys []string
	for t := start; !t.After(end); t = t.AddDate(0, 0, 1) {
		keys = append(keys, t.Format("2006-01-02"))
	}
	return keys
}

func startOfISOWeek(t time.Time) time.Time {
	t = statstime.StartOfDay(t)
	// Go Weekday: Sunday=0 … Saturday=6; ISO week starts Monday.
	wd := int(t.Weekday())
	if wd == 0 {
		wd = 7
	}
	return t.AddDate(0, 0, -(wd - 1))
}

func parseWeekKey(key string, loc *time.Location) (time.Time, bool) {
	// "YYYY-Www"
	if len(key) != 8 || key[4] != '-' || key[5] != 'W' {
		return time.Time{}, false
	}
	y, err1 := strconv.Atoi(key[:4])
	w, err2 := strconv.Atoi(key[6:])
	if err1 != nil || err2 != nil || w < 1 || w > 53 {
		return time.Time{}, false
	}
	// Find Monday of ISO week w in year y.
	jan4 := time.Date(y, 1, 4, 0, 0, 0, 0, loc)
	start := startOfISOWeek(jan4).AddDate(0, 0, (w-1)*7)
	return start, true
}

type tokenModelAgg struct {
	total  int64
	filled bool
	source string
}

// buildModelStats ranks all models, folding those below the top ten into other.
// The unknown bucket competes on total like any named model.
func buildModelStats(totals map[string]*tokenModelAgg) []TokenStatsModel {
	composition := make([]TokenStatsModel, 0, len(totals))
	for key, a := range totals {
		if a == nil {
			continue
		}
		model := TokenStatsModel{
			ModelKey: key, Name: key, Total: a.total,
			Unknown: key == tokens.TokenUsageModelUnknown, Filled: a.filled, Source: a.source,
		}
		if model.Unknown {
			model.Name = "" // The client localizes an unmapped unknown model.
		}
		composition = append(composition, model)
	}
	sort.Slice(composition, func(i, j int) bool {
		if composition[i].Total != composition[j].Total {
			return composition[i].Total > composition[j].Total
		}
		return composition[i].ModelKey < composition[j].ModelKey
	})

	n := min(len(composition), globalTokenStatsTopModels)
	ranking := make([]TokenStatsModel, n, n+1)
	copy(ranking, composition[:n])
	var other int64
	for _, model := range composition[n:] {
		other += model.Total
	}
	if other > 0 {
		ranking = append(ranking, TokenStatsModel{Name: "other", Total: other, Other: true})
	}
	return ranking
}
