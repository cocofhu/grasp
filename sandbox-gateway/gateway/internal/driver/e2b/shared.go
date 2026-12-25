package e2b

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"sandbox-gateway/internal/cluster"
	"sandbox-gateway/internal/driver"

	"github.com/rs/zerolog/log"
)

// Shared reloads just the target's encrypted journal inside its lifecycle
// guard. An async bootstrap never shares mutable provider data with a reader.
type Shared struct {
	opts        Options
	client      *Client
	cancel      context.CancelFunc
	background  sync.WaitGroup
	statuses    sync.Map // sandbox ID -> runningObservation
	probes      sync.Map // journal revision -> completion channel
	renewalPass atomic.Uint64
	timeouts    sync.Map // journal revision -> lookupTimeout
}

func (s *Shared) Name() string { return "e2b" }
func (s *Shared) Target() driver.Target {
	return driver.Target{
		Kind: s.Name(), Endpoint: s.client.apiOrigin.String(), Dialect: s.client.dialect,
		SandboxOrigin: s.client.sandboxOriginID(), CredentialID: s.opts.credentialID(),
	}
}

func (s *Shared) StartMaintenance() {
	if s.cancel != nil || s.opts.Cluster.DB == nil {
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	s.cancel = cancel
	s.background.Go(func() { s.maintain(ctx) })
}

func (s *Shared) Close() error {
	if s.cancel != nil {
		s.cancel()
	}
	s.background.Wait()
	return nil
}

type operation func(context.Context, *Driver) error
type providerLock func(context.Context, string, operation) error

func (s *Shared) with(ctx context.Context, id string, fn operation) error {
	guard, err := s.opts.Cluster.Lock(ctx, "provider/"+id)
	if err != nil {
		return err
	}
	defer guard.Release()
	return s.loaded(guard, id, fn)
}

// Background scans skip a busy guest without consuming its next interval.
func (s *Shared) tryWith(ctx context.Context, id string, fn operation) error {
	guard, err := s.opts.Cluster.TryLock(ctx, "provider/"+id)
	if err != nil || guard == nil {
		return err
	}
	defer guard.Release()
	return s.loaded(guard, id, fn)
}

func (s *Shared) loaded(guard *cluster.Guard, id string, fn operation) error {
	d := &Driver{opts: s.opts, client: s.client, entries: make(map[string]*entry), lifetime: guard.Lifetime}
	if err := d.load(guard.Context, id); err != nil {
		return err
	}
	return fn(guard.Context, d)
}

func (s *Shared) Create(ctx context.Context, v driver.Spec) (h *driver.Handle, err error) {
	err = s.with(ctx, v.ID, func(ctx context.Context, d *Driver) error { var e error; h, e = d.Create(ctx, v); return e })
	return
}
func (s *Shared) Get(ctx context.Context, id string) (*driver.Handle, error) {
	h, _, err := s.probe(ctx, id, true, false)
	if h == nil && err == nil {
		return nil, ErrNotFound
	}
	return h, err
}

const statusTTL = 2 * time.Second

type runningObservation struct {
	revision string
	at       time.Time
}

// Take a private snapshot, release the provider guard for network I/O,
// then validate the observation under a fresh guard before publishing it.
// In particular a delayed paused response cannot stop a replacement lease.
func (s *Shared) probe(ctx context.Context, id string, wait, cache bool) (*driver.Handle, bool, error) {
	lock := s.tryWith
	if wait {
		lock = s.with
	}
	for {
		var pending, done chan struct{}
		var snapshot *Driver
		var cached *driver.Handle
		checked := false
		err := lock(ctx, id, func(_ context.Context, d *Driver) error {
			checked = true
			e := d.entries[id]
			if e == nil {
				return nil
			}
			if hit, ok := s.statuses.Load(id); ok && cache && e.record.Phase == "running" {
				v := hit.(runningObservation)
				if v.revision == e.record.revision && time.Since(v.at) < statusTTL {
					cached = handle(&e.record, driver.StatusRunning)
					return nil
				}
			}
			if cache && e.record.Phase == "running" {
				// Wait for a concurrent preview request outside the guard.
				// A replacement can be probed independently.
				done = make(chan struct{})
				if v, exists := s.probes.LoadOrStore(e.record.revision, done); exists {
					pending = v.(chan struct{})
					return nil
				}
			}
			snapshot = d
			return nil
		})
		if pending != nil {
			if !wait {
				return nil, false, nil
			}
			select {
			case <-pending:
				continue
			case <-ctx.Done():
				return nil, false, ctx.Err()
			}
		}
		if err != nil || snapshot == nil {
			return cached, checked, err
		}
		if done != nil {
			defer close(done)
			defer s.probes.Delete(snapshot.entries[id].record.revision)
		}
		return s.observe(ctx, id, lock, snapshot, cache)
	}
}

func (s *Shared) observe(ctx context.Context, id string, lock providerLock, snapshot *Driver, cache bool) (*driver.Handle, bool, error) {
	r := &snapshot.entries[id].record
	h, err := snapshot.inspect(ctx, r)
	if err != nil {
		return nil, true, err
	}
	observed := time.Now()
	checked := false
	err = lock(ctx, id, func(_ context.Context, d *Driver) error {
		e := d.entries[id]
		if e == nil || e.record.revision != r.revision || e.record.Provider.ID != r.Provider.ID {
			return errors.New("E2B guest changed during status lookup")
		}
		if e.record.Phase != r.Phase {
			e.record.Phase, e.record.LatestSnapshotID = r.Phase, r.LatestSnapshotID
			if err := d.save(&e.record); err != nil {
				return err
			}
		}
		if cache && h.Status == driver.StatusRunning && e.record.Phase == "running" {
			s.statuses.Store(id, runningObservation{e.record.revision, observed})
		}
		checked = true
		return nil
	})
	if err != nil || !checked {
		return nil, false, err
	}
	return h, true, nil
}

func (s *Shared) status(ctx context.Context, id string, wait bool) (driver.Status, bool, error) {
	h, checked, err := s.probe(ctx, id, wait, true)
	if err != nil || !checked {
		return driver.StatusError, checked, err
	}
	if h == nil {
		return driver.StatusNotFound, true, nil
	}
	return h.Status, true, nil
}

func (s *Shared) Status(ctx context.Context, id string) (driver.Status, error) {
	st, _, err := s.status(ctx, id, true)
	return st, err
}

// TryStatus is the nonblocking provider probe used during recovery.
func (s *Shared) TryStatus(ctx context.Context, id string) (driver.Status, bool, error) {
	return s.status(ctx, id, false)
}

func (s *Shared) Logs(ctx context.Context, id string, n int) (string, error) {
	// Each loaded driver owns a private snapshot. Slow guest I/O must not
	// hold a provider guard or a foreground slot needed by another request.
	var snapshot *Driver
	if err := s.with(ctx, id, func(_ context.Context, d *Driver) error {
		if d.entries[id] == nil {
			return ErrNotFound
		}
		snapshot = d
		return nil
	}); err != nil {
		return "", err
	}
	content, err := snapshot.Logs(ctx, id, n)
	if err != nil {
		return "", err
	}
	// A journal revision changes on every write, including replacement.
	_, rev, err := s.opts.Cluster.Read(ctx, "e2b/"+id)
	if err != nil {
		return "", err
	}
	if rev != snapshot.entries[id].record.revision {
		return "", errors.New("E2B guest changed during log download")
	}
	return content, nil
}

func (s *Shared) Start(ctx context.Context, id string) error {
	return s.with(ctx, id, func(ctx context.Context, d *Driver) error { return d.Start(ctx, id) })
}
func (s *Shared) Stop(ctx context.Context, id string) error { return s.PauseSnapshot(ctx, id, 1) }
func (s *Shared) PauseSnapshot(ctx context.Context, id string, keep int) error {
	return s.with(ctx, id, func(ctx context.Context, d *Driver) error { return d.PauseSnapshot(ctx, id, keep) })
}
func (s *Shared) Destroy(ctx context.Context, id string) error {
	return s.with(ctx, id, func(ctx context.Context, d *Driver) error { return d.Destroy(ctx, id) })
}

// TryDestroy lets background cleanup skip guests with active provider work.
func (s *Shared) TryDestroy(ctx context.Context, id string) (attempted bool, err error) {
	err = s.tryWith(ctx, id, func(ctx context.Context, d *Driver) error {
		attempted = true
		return d.Destroy(ctx, id)
	})
	return
}

// ReinstallID requires the journal and the live provider to identify the
// same completed bootstrap. Never infer replacement from the gateway ID.
func (s *Shared) ReinstallID(ctx context.Context, id string) (string, error) {
	var snapshot *Driver
	err := s.tryWith(ctx, id, func(_ context.Context, d *Driver) error { snapshot = d; return nil })
	if err != nil {
		return "", err
	}
	if snapshot == nil {
		return "", errors.New("E2B replacement is busy")
	}
	e := snapshot.entries[id]
	if e == nil || e.record.IncompleteCreate || e.record.Phase == "deleting" {
		return "", nil
	}
	expected := e.record.Provider.Metadata[reinstallLabel]
	if expected == "" {
		return "", nil
	}
	live, err := snapshot.client.Get(ctx, e.record.Provider.ID)
	if errors.Is(err, ErrNotFound) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	if !snapshot.owns(live, id) || live.Metadata[reinstallLabel] != expected {
		return "", nil
	}
	_, rev, err := s.opts.Cluster.Read(ctx, "e2b/"+id)
	if err != nil {
		return "", err
	}
	if rev != e.record.revision {
		return "", errors.New("E2B guest changed during replacement lookup")
	}
	return expected, nil
}

func (s *Shared) ValidateReinstall(spec driver.Spec, preserveData bool) error {
	return s.opts.validateReinstall(spec, preserveData)
}

func (s *Shared) Reinstall(ctx context.Context, v driver.Spec, keep bool) error {
	return s.with(ctx, v.ID, func(ctx context.Context, d *Driver) error { return d.Reinstall(ctx, v, keep) })
}

func (s *Shared) ReinstallWithAdmission(ctx context.Context, v driver.Spec, keep bool, commit func(context.Context) error) error {
	return s.with(ctx, v.ID, func(ctx context.Context, d *Driver) error {
		if err := d.ValidateReinstall(v, keep); err != nil {
			return err
		}
		if err := commit(ctx); err != nil {
			return err
		}
		return d.Reinstall(ctx, v, keep)
	})
}

// Use an alphanumeric index range even for locales that ignore punctuation.
const journalRows = " FROM gateway_state WHERE name >= 'e2b' AND name < 'e2c' AND starts_with(name,'e2b/') ORDER BY name"

func (s *Shared) ids(ctx context.Context) ([]string, error) {
	rows, err := s.opts.Cluster.DB.QueryContext(ctx, "SELECT substr(name,5)"+journalRows)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var ids []string
	for rows.Next() {
		var id string
		if err = rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}

func (s *Shared) List(ctx context.Context) ([]*driver.Handle, error) {
	all, err := s.ListOrphans(ctx, nil)
	if err != nil {
		return nil, err
	}
	return all, nil
}

func (s *Shared) ListOrphans(ctx context.Context, known map[string]struct{}) ([]*driver.Handle, error) {
	var out []*driver.Handle
	err := s.walkOrphans(ctx, known, false, func(h *driver.Handle) error {
		out = append(out, h)
		return nil
	})
	return out, err
}

// WalkOrphans hands off a verified candidate before probing another guest.
// Cleanup runs after the snapshot guard has been released.
func (s *Shared) WalkOrphans(ctx context.Context, known map[string]struct{}, visit func(*driver.Handle) error) error {
	return s.walkOrphans(ctx, known, true, visit)
}

func (s *Shared) walkOrphans(ctx context.Context, known map[string]struct{}, sweep bool, visit func(*driver.Handle) error) error {
	ids, err := s.ids(ctx)
	if err != nil {
		return err
	}
	ids = slices.DeleteFunc(ids, func(id string) bool { _, managed := known[id]; return managed })
	var start int
	var last string
	var budget time.Duration
	var cutoff time.Time
	if sweep && len(ids) > 0 {
		// Keep a fixed allowance throughout this pass. Do not mark tail IDs
		// attempted with a vanishing deadline. Reserve a slot for cleanup.
		budget = 20 * time.Second
		if deadline, ok := ctx.Deadline(); ok {
			budget = min(budget, time.Until(deadline)/6)
			cutoff = deadline.Add(-2 * budget)
		}
		// Use the same descending byte order as the shared recovery cursor.
		sort.Sort(sort.Reverse(sort.StringSlice(ids)))
		start = s.opts.Cluster.SweepStart(ctx, "e2b-orphans", ids)
		defer func() { s.opts.Cluster.FinishSweep(ctx, "e2b-orphans", last) }()
	}
	var failures []error
	for i := range ids {
		if ctx.Err() != nil {
			return errors.Join(append(failures, ctx.Err())...)
		}
		if !cutoff.IsZero() && time.Now().After(cutoff) {
			break
		}
		last = ids[(start+i)%len(ids)]
		h, err := s.orphanCandidate(ctx, last, budget)
		if err != nil {
			failures = append(failures, err)
			continue
		}
		// A missing VM is absent from live inventory, but its journal and
		// retained snapshots still need the guarded orphan cleanup path.
		if h != nil && (sweep || h.Status != driver.StatusNotFound) {
			if err := visit(h); err != nil {
				return errors.Join(append(failures, err)...)
			}
		}
	}
	return errors.Join(failures...)
}

func (s *Shared) orphanCandidate(ctx context.Context, id string, budget time.Duration) (*driver.Handle, error) {
	if budget > 0 {
		bounded, cancel := context.WithTimeout(ctx, budget)
		defer cancel()
		ctx = bounded
	}
	var snapshot *Driver
	err := s.tryWith(ctx, id, func(_ context.Context, d *Driver) error {
		if d.entries[id] != nil {
			snapshot = d
		}
		return nil
	})
	if err != nil || snapshot == nil {
		return nil, err
	}
	r := &snapshot.entries[id].record
	h, err := snapshot.inspect(ctx, r)
	if err != nil {
		return nil, err
	}
	h.Revision = r.revision
	return h, nil
}

// The service rechecks database absence under its lifecycle guard. Recheck
// the private journal as well before Destroy verifies live ownership.
func (s *Shared) TryDestroyOrphan(ctx context.Context, h *driver.Handle) (attempted bool, err error) {
	err = s.tryWith(ctx, h.ID, func(ctx context.Context, d *Driver) error {
		e := d.entries[h.ID]
		if e == nil || h.Revision == "" || e.record.revision != h.Revision || e.record.Provider.ID != h.Name {
			return nil
		}
		attempted = true
		return d.Destroy(ctx, h.ID)
	})
	return
}

const renewalWorkers = cluster.RenewalSlots

// Scheduling hints only. A short lookup is inconclusive and gets a full
// window on retry. A guest that used that full window goes to the back.
// Replacements never inherit their predecessor's priority.
type lookupTimeout struct {
	short bool
	at    time.Time
}

// Bound stalled provider lookups when a backlog needs another pass.
// A successful lookup unlocks the full request budget for the update.
func (s *Shared) renewalBudget(count int) time.Duration {
	batches := max(1, (count+renewalWorkers-1)/renewalWorkers)
	budget := (s.opts.Lease - s.opts.RenewInterval) / 2 / time.Duration(batches)
	if batches > 1 {
		budget = min(budget, s.opts.Lease/10)
	}
	return min(30*time.Second, budget)
}

// A slow queue can shorten the lookup, never the following timeout update.
func (s *Shared) queuedBudget(count, index int, elapsed time.Duration) time.Duration {
	share := s.renewalBudget(count)
	limit := min(30*time.Second, s.opts.Lease/10)
	if count <= renewalWorkers || share >= limit {
		return share
	}
	// Pay for the first wave's extra allowance from the later waves.
	remaining := time.Duration((count - 1) / renewalWorkers)
	step := share - (limit-share)/remaining
	deadline := limit + time.Duration(index/renewalWorkers)*step
	return min(limit, max(step, deadline-elapsed))
}

// Recheck the last success after acquiring the guard. Return cleanup work
// only after releasing the guard so the cleanup pool can reacquire it.
func (s *Shared) maintainGuest(ctx context.Context, id string, budget time.Duration) (bool, error) {
	guard, err := s.opts.Cluster.TryRenewal(ctx, id)
	if err != nil || guard == nil {
		return false, err
	}
	defer guard.Release()
	cleanup := false
	err = s.loaded(guard, id, func(ctx context.Context, d *Driver) error {
		e := d.entries[id]
		if e == nil {
			return nil
		}
		revision := e.record.revision
		c := s.opts.Cluster
		remaining := c.RenewalRemaining(ctx, []string{revision})[revision]
		if remaining > s.opts.Lease-s.opts.RenewInterval*3/4 {
			return nil
		}
		// A healthy guest with a live lease must keep its normal lookup
		// window even if several unrelated guests have just stalled.
		limit := min(30*time.Second, s.opts.Lease/10)
		previous, _ := s.timeouts.Load(revision)
		if remaining > 0 || (previous != nil && previous.(lookupTimeout).short) {
			budget = max(budget, limit)
		}
		var renewalErr error
		cleanup, renewalErr = d.renewEntry(ctx, e, budget)
		if errors.Is(renewalErr, context.DeadlineExceeded) && ctx.Err() == nil {
			s.timeouts.Store(revision, lookupTimeout{short: budget < limit && errors.Is(renewalErr, errLeaseLookupTimeout), at: time.Now()})
		} else {
			s.timeouts.Delete(revision)
		}
		if renewalErr != nil || e.record.Phase != "running" {
			return renewalErr
		}
		return c.RecordRenewal(ctx, revision, s.opts.Lease)
	})
	return cleanup, err
}

func (s *Shared) cleanupGuest(ctx context.Context, id string) error {
	return s.tryWith(ctx, id, func(ctx context.Context, d *Driver) error {
		// Reload under a new guard. The queue can outlive a reinstall or a
		// cancelled snapshot deletion, so an old entry must never be reused.
		e := d.entries[id]
		if e == nil || !e.needsCleanup() || !s.opts.Cluster.Due(ctx, "cleanup/"+id, s.opts.RenewInterval*3/4) {
			return nil
		}
		return d.cleanupEntry(ctx, e)
	})
}

// Schedule from the encrypted journal without holding provider locks.
// Workers reload and validate the current record before taking any action.
func (s *Shared) maintenancePlan(ctx context.Context) (running, cleanup []string, err error) {
	rows, err := s.opts.Cluster.DB.QueryContext(ctx, "SELECT name,body,revision"+journalRows)
	if err != nil {
		return nil, nil, err
	}
	defer func() { _ = rows.Close() }()
	revisions := make(map[string]string)
	var active []string
	for rows.Next() {
		var name, body, rev string
		if err := rows.Scan(&name, &body, &rev); err != nil {
			return nil, nil, err
		}
		data, err := s.opts.Cluster.Decode(name, body)
		var r struct {
			Phase          string
			RecoveryPoints []struct{ Deleting bool }
		}
		if err != nil || len(data) > 8<<20 || json.Unmarshal([]byte(data), &r) != nil {
			log.Warn().Str("journal", name).Msg("invalid E2B maintenance record")
			continue
		}
		id := strings.TrimPrefix(name, "e2b/")
		switch r.Phase {
		case "running":
			running = append(running, id)
			revisions[id] = rev
			active = append(active, rev)
		case "creating", "deleting":
			cleanup = append(cleanup, id)
		default:
			for _, point := range r.RecoveryPoints {
				if point.Deleting {
					cleanup = append(cleanup, id)
					break
				}
			}
		}
	}
	if err := rows.Err(); err != nil {
		return nil, nil, err
	}
	// Order by Redis TTL to compare successful updates across replicas without
	// relying on synchronized clocks or rewriting the encrypted journal.
	if len(active) > 1 {
		ttl := s.opts.Cluster.RenewalRemaining(ctx, active)
		remaining := func(id string) time.Duration { return ttl[revisions[id]] }
		rank := make(map[string]int)
		for _, id := range running {
			if v, ok := s.timeouts.Load(revisions[id]); ok && remaining(id) == 0 {
				rank[id] = 1
				if v.(lookupTimeout).short {
					rank[id] = -1
				}
			}
		}
		sort.SliceStable(running, func(i, j int) bool {
			a, b := running[i], running[j]
			if rank[a] != rank[b] {
				return rank[a] < rank[b]
			}
			return remaining(a) < remaining(b)
		})
		// Rotate each tied cohort independently. Guests with no successful
		// update must not face the same stalled lookups at every retry.
		pass := s.renewalPass.Add(1) - 1
		for group := running; len(group) > 1; {
			end := 1
			for end < len(group) && rank[group[end]] == rank[group[0]] && remaining(group[end]) == remaining(group[0]) {
				end++
			}
			rotateRenewals(group[:end], pass)
			group = group[end:]
		}
	}
	return running, cleanup, nil
}

func rotateRenewals(ids []string, pass uint64) {
	if len(ids) <= renewalWorkers {
		return
	}
	start := int(pass%uint64((len(ids)+renewalWorkers-1)/renewalWorkers)) * renewalWorkers
	if start > 0 {
		slices.Reverse(ids[:start])
		slices.Reverse(ids[start:])
		slices.Reverse(ids)
	}
}

func (s *Shared) maintain(ctx context.Context) {
	type renewal struct {
		id           string
		pass         uint64
		count, index int
	}
	work := make(chan renewal)
	cleanup := make(chan string, 2*renewalWorkers)
	var renewers, cleaners sync.WaitGroup
	for range 2 {
		cleaners.Go(func() {
			for id := range cleanup {
				if ctx.Err() != nil {
					return
				}
				if err := s.cleanupGuest(ctx, id); err != nil && ctx.Err() == nil {
					log.Warn().Err(err).Str("sandbox_id", id).Msg("guest cleanup pending retry")
				}
			}
		})
	}
	for range renewalWorkers {
		renewers.Go(func() {
			var pass uint64
			var stalled time.Duration
			for job := range work {
				if pass != job.pass {
					pass, stalled = job.pass, 0
				}
				budget := s.queuedBudget(job.count, job.index, stalled)
				start := time.Now()
				pending, err := s.maintainGuest(ctx, job.id, budget)
				if err != nil {
					stalled += time.Since(start)
				} else {
					stalled = 0
				}
				if err != nil && ctx.Err() == nil {
					log.Warn().Err(err).Str("sandbox_id", job.id).Msg("maintain guest failed")
				}
				if pending {
					// A full cleanup queue never blocks a lease. The durable journal
					// will offer any unfinished cleanup again on the next pass.
					select {
					case cleanup <- job.id:
					default:
					}
				}
			}
		})
	}
	defer func() { close(work); renewers.Wait(); close(cleanup); cleaners.Wait() }()
	var nextCleanup int
	tick := time.NewTicker(s.opts.RenewInterval / 4)
	defer tick.Stop()
	for pass := uint64(1); ; pass++ {
		s.timeouts.Range(func(rev, v any) bool {
			if time.Since(v.(lookupTimeout).at) >= s.opts.Lease {
				s.timeouts.CompareAndDelete(rev, v)
			}
			return true
		})
		s.statuses.Range(func(id, v any) bool {
			if time.Since(v.(runningObservation).at) >= statusTTL {
				s.statuses.CompareAndDelete(id, v)
			}
			return true
		})
		ids, pending, err := s.maintenancePlan(ctx)
		if err != nil && ctx.Err() == nil {
			log.Warn().Err(err).Msg("list gateway renewals failed")
		}
		// Resume at the first guest that did not fit. A retained snapshot
		// can stay in the journal indefinitely without monopolizing the queue.
	offer:
		for range pending {
			nextCleanup %= len(pending)
			select {
			case cleanup <- pending[nextCleanup]:
				nextCleanup++
			default:
				break offer
			}
		}
		for i, id := range ids {
			select {
			case <-ctx.Done():
				return
			case work <- renewal{id: id, pass: pass, count: len(ids), index: i}:
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
	}
}
