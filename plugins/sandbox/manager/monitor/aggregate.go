// Package monitor consumes a read-only Runner stream and serves project history.
package monitor

import (
	"math"
	"sort"
	"time"

	"github.com/cocofhu/grasp/link"
	api "github.com/cocofhu/grasp/plugins/sandbox/records/api"
)

func merge(dst map[string]api.Statistic, p api.MetricPoint) {
	for name, v := range p.Values {
		stat, ok := dst[name]
		if !ok {
			dst[name] = v
			continue
		}
		n := stat.Duration + v.Duration
		if n > 0 {
			stat.Average = (stat.Average*float64(stat.Duration) + v.Average*float64(v.Duration)) / float64(n)
		}
		stat.Duration = n
		stat.Count += v.Count
		if stat.Peak < v.Peak {
			stat.Peak, stat.PeakAt = v.Peak, v.PeakAt
		}
		stat.Min = min(stat.Min, v.Min)
		if v.LastAt > stat.LastAt {
			stat.LastAt, stat.Last = v.LastAt, v.Last
		}
		dst[name] = stat
	}
}

// Keep the window statistics only for metrics observed in the last sample.
// Historical inputs may already be rollups, with a different LastAt per key.
func keepLatest(summary map[string]api.Statistic, last api.MetricPoint) {
	at := last.At
	for _, stat := range last.Values {
		at = max(at, stat.LastAt)
	}
	for key := range summary {
		if stat, ok := last.Values[key]; !ok || stat.LastAt < at {
			delete(summary, key)
		}
	}
}

const (
	metricCpu         = "cpu"
	metricCores       = "cores"
	metricCpulimit    = "cpuLimit"
	metricMemory      = "memory"
	metricMemorybytes = "memoryBytes"
	metricMemorylimit = "memoryLimit"
	metricDisk        = "disk"
	metricDiskbytes   = "diskBytes"
	metricDisklimit   = "diskLimit"
	metricRx          = "rx"
	metricTx          = "tx"
)

func point(m link.MetricSample) api.MetricPoint {
	p := api.MetricPoint{At: m.At, Values: map[string]api.Statistic{}}
	for key, x := range m.Values {
		if math.IsNaN(x) || math.IsInf(x, 0) || x < 0 || x > 1e24 {
			continue
		}
		switch key {
		case metricCpu, metricCores, metricCpulimit, metricMemory, metricMemorybytes, metricMemorylimit, metricDisk, metricDiskbytes, metricDisklimit, metricRx, metricTx:
			p.Values[key] = api.Statistic{Average: x, Peak: x, Min: x, Last: x, LastAt: m.At, PeakAt: m.At, Count: 1, Duration: min(30000, max(0, m.Millis))}
		}
	}
	return p
}
func buckets(points []api.MetricPoint, step int64) []api.MetricPoint {
	out := []api.MetricPoint{}
	sort.Slice(points, func(i, j int) bool { return points[i].At < points[j].At })
	for _, p := range points {
		at := p.At / step * step
		if len(out) == 0 || out[len(out)-1].At != at {
			out = append(out, api.MetricPoint{At: at, Values: map[string]api.Statistic{}})
		}
		merge(out[len(out)-1].Values, p)
	}
	return out
}
func resolution(now time.Time, from, to int64) (int64, int64) {
	age := now.UnixMilli() - from
	step := int64(10000)
	switch {
	case age > 7*86400000:
		step = 1800000
	case age > 86400000:
		step = 300000
	case age > 3600000:
		step = 60000
	}
	return step, step * max(1, (to-from+step*719-1)/(step*719))
}
