package monitor

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"net"
	"strconv"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/redis/go-redis/v9"
	"gorm.io/gorm"

	"github.com/cocofhu/grasp/link"
	api "github.com/cocofhu/grasp/plugins/sandbox/records/api"
	"github.com/cocofhu/grasp/plugins/sandbox/records/api/record"
	"github.com/cocofhu/grasp/plugins/sandbox/records/api/storage"
)

type Monitor struct {
	prefix    string
	cache     *redis.Client
	history   storage.MetricsHistory
	inventory storage.Records
	open      func(context.Context, string) (net.Conn, error)
}

func New(db *gorm.DB, tenant, endpoint string, open func(context.Context, string) (net.Conn, error)) *Monitor {
	opts, err := redis.ParseURL(endpoint)
	if err != nil || tenant == "" {
		return nil
	}
	opts.MaxRetries = -1
	opts.ContextTimeoutEnabled = true
	opts.PoolSize = 16
	opts.ReadTimeout = 2 * time.Second
	opts.WriteTimeout = 2 * time.Second
	return &Monitor{prefix: "grasp:" + tenant + ":metrics:", cache: redis.NewClient(opts), history: storage.NewHistory(db), inventory: storage.NewRecords(db), open: open}
}

func (m *Monitor) Run(ctx context.Context) {
	if m == nil {
		return
	}
	ctx, cancel := context.WithCancel(ctx)
	var wg sync.WaitGroup
	var active sync.Map
	defer func() { cancel(); wg.Wait(); _ = m.cache.Close() }()
	ticker := time.NewTicker(10 * time.Second)
	defer ticker.Stop()
	var expired time.Time
	for ctx.Err() == nil {
		now := time.Now()
		if now.Sub(expired) > time.Hour {
			if m.history.Expire(ctx, now.UTC()) == nil {
				expired = now
			}
		}
		rows, err := m.inventory.RunningResidents()
		if err == nil {
			for _, row := range rows {
				if row.ProjectID == "" || row.Name == "" {
					continue
				}
				if _, busy := active.LoadOrStore(row.ID, true); busy {
					continue
				}
				wg.Go(func() { defer active.Delete(row.ID); m.consume(ctx, row) })
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

var appendSample = redis.NewScript(`
if redis.call('get',KEYS[1]) ~= ARGV[1] then return -1 end
redis.call('expire',KEYS[1],30)
if not redis.call('set',KEYS[3],1,'NX','EX',3600) then return 0 end
redis.call('zadd',KEYS[2],ARGV[2],ARGV[3])
redis.call('zremrangebyscore',KEYS[2],'-inf',ARGV[4])
redis.call('expire',KEYS[2],3600)
return 1`)

var releaseLease = redis.NewScript(`if redis.call('get',KEYS[1]) == ARGV[1] then return redis.call('del',KEYS[1]) end return 0`)

func (m *Monitor) consume(ctx context.Context, r record.Resident) {
	key := m.prefix + r.ProjectID
	lease := uuid.NewString()
	ok, err := m.cache.SetNX(ctx, key+":lease", lease, 30*time.Second).Result()
	if err != nil || !ok {
		return
	}
	defer func() {
		release, cancel := context.WithTimeout(context.WithoutCancel(ctx), 2*time.Second)
		defer cancel()
		_ = releaseLease.Run(release, m.cache, []string{key + ":lease"}, lease).Err()
	}()
	conn, err := m.open(ctx, r.Name)
	if err != nil {
		return
	}
	defer func() { _ = conn.Close() }()
	stop := context.AfterFunc(ctx, func() { _ = conn.Close() })
	defer stop()
	scan := bufio.NewScanner(conn)
	scan.Buffer(make([]byte, 4096), 8192)
	var lastFlush time.Time
	for ctx.Err() == nil {
		_ = conn.SetReadDeadline(time.Now().Add(23 * time.Second))
		if !scan.Scan() {
			return
		}
		var sample link.MetricSample
		now := time.Now()
		if json.Unmarshal(scan.Bytes(), &sample) != nil || sample.Version != 1 || len(sample.Boot) != 32 || sample.Sequence <= 0 || sample.At < now.Add(-3*time.Minute).UnixMilli() || sample.At > now.Add(20*time.Second).UnixMilli() {
			return
		}
		current, err := m.inventory.ProjectResident(ctx, r.ProjectOwner, r.ProjectID)
		if err != nil || current == nil || current.ID != r.ID || current.Name != r.Name || current.Status != r.Status {
			return
		}
		dedup := key + ":" + sample.Boot + ":" + strconv.FormatInt(sample.Sequence, 10)
		fresh, err := appendSample.Run(ctx, m.cache, []string{key + ":lease", key, dedup}, lease, sample.At, scan.Text(), now.Add(-time.Hour).UnixMilli()).Int()
		if err != nil || fresh < 0 {
			return
		}
		if fresh == 1 && (lastFlush.IsZero() || now.Sub(lastFlush) >= time.Minute) && sample.At > now.Add(-15*time.Second).UnixMilli() {
			if m.flush(ctx, r.ProjectID, now) == nil {
				lastFlush = now
			}
		}
	}
}

func (m *Monitor) raw(ctx context.Context, id string, from, to int64) ([]api.MetricPoint, error) {
	rows, err := m.cache.ZRangeArgs(ctx, redis.ZRangeArgs{Key: m.prefix + id, ByScore: true, Start: strconv.FormatInt(from, 10), Stop: "(" + strconv.FormatInt(to, 10), Count: 500}).Result()
	if err != nil {
		return nil, err
	}
	out := make([]api.MetricPoint, 0, len(rows))
	for _, row := range rows {
		var sample link.MetricSample
		if json.Unmarshal([]byte(row), &sample) == nil {
			out = append(out, point(sample))
		}
	}
	return out, nil
}

func (m *Monitor) flush(ctx context.Context, id string, now time.Time) error {
	end := now.UnixMilli()
	raw, err := m.raw(ctx, id, end-3600000, end+1)
	if err != nil {
		return err
	}
	for _, step := range []int64{60000, 300000, 1800000} {
		// Never replace the first, partly expired bucket with a partial tail.
		rows := buckets(raw, step)
		if len(rows) > 0 && rows[0].At < end-3600000 {
			rows = rows[1:]
		}
		if err := m.history.Save(ctx, id, step, rows); err != nil {
			return err
		}
	}
	return nil
}

func (m *Monitor) Read(ctx context.Context, id string, from, to int64) (api.MetricsWindow, error) {
	now := time.Now()
	if m == nil || from >= to || to-from > 30*86400000 {
		return api.MetricsWindow{}, errors.New("invalid metrics window")
	}
	base, step := resolution(now, from, to)
	start := from / base * base
	end := to
	var rows []api.MetricPoint
	var err error
	if base == 10000 {
		rows, err = m.raw(ctx, id, from, to)
	} else {
		boundary := max(start, (now.UnixMilli()-180000)/base*base)
		if boundary > start {
			rows, err = m.history.Range(ctx, id, base, start, min(boundary, end))
		}
		if err == nil && end > boundary {
			var tail []api.MetricPoint
			tail, err = m.raw(ctx, id, boundary, end)
			rows = append(rows, tail...)
		}
	}
	if err != nil {
		return api.MetricsWindow{}, err
	}
	result := api.MetricsWindow{From: start, To: end, Step: step, Points: buckets(rows, step), Summary: map[string]api.Statistic{}}
	for _, p := range result.Points {
		merge(result.Summary, p)
	}
	if len(rows) > 0 {
		// buckets sorts rows in place. Use the final input, not the merged
		// bucket: a previous boot can contribute values to that same bucket.
		keepLatest(result.Summary, rows[len(rows)-1])
	}
	return result, nil
}

func (m *Monitor) Forget(ctx context.Context, id string) error {
	if m == nil {
		return nil
	}
	key := m.prefix + id
	return m.cache.Del(ctx, key, key+":lease").Err()
}
