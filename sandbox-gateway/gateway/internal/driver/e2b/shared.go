package e2b

import (
	"context"
	"errors"
	"sync"
	"time"

	"sandbox-gateway/internal/cluster"
	"sandbox-gateway/internal/driver"

	"github.com/rs/zerolog/log"
)

// Shared reloads just the target's encrypted journal inside its lifecycle
// guard. An async bootstrap never shares mutable provider data with a reader.
type Shared struct {
	opts       Options
	client     *Client
	cancel     context.CancelFunc
	background sync.WaitGroup
}

func (s *Shared) Name() string { return "e2b" }
func (s *Shared) Close() error {
	s.cancel()
	s.background.Wait()
	return nil
}

type operation func(context.Context, *Driver) error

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
func (s *Shared) Get(ctx context.Context, id string) (h *driver.Handle, err error) {
	err = s.with(ctx, id, func(ctx context.Context, d *Driver) error { var e error; h, e = d.Get(ctx, id); return e })
	return
}
func (s *Shared) Status(ctx context.Context, id string) (st driver.Status, err error) {
	err = s.with(ctx, id, func(ctx context.Context, d *Driver) error { var e error; st, e = d.Status(ctx, id); return e })
	return
}

// TryStatus is the nonblocking provider probe used during recovery.
func (s *Shared) TryStatus(ctx context.Context, id string) (st driver.Status, checked bool, err error) {
	err = s.tryWith(ctx, id, func(ctx context.Context, d *Driver) error {
		checked = true
		var e error
		st, e = d.Status(ctx, id)
		return e
	})
	return
}
func (s *Shared) Logs(ctx context.Context, id string, n int) (v string, err error) {
	err = s.with(ctx, id, func(ctx context.Context, d *Driver) error { var e error; v, e = d.Logs(ctx, id, n); return e })
	return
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
func (s *Shared) Reinstall(ctx context.Context, v driver.Spec, keep bool) error {
	return s.with(ctx, v.ID, func(ctx context.Context, d *Driver) error { return d.Reinstall(ctx, v, keep) })
}
func (s *Shared) ids(ctx context.Context) ([]string, error) {
	// Use an alphanumeric index range even for locales that ignore punctuation.
	rows, err := s.opts.Cluster.DB.QueryContext(ctx, "SELECT substr(name,5) FROM gateway_state WHERE name >= 'e2b' AND name < 'e2c' AND starts_with(name,'e2b/') ORDER BY name")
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
	ids, err := s.ids(ctx)
	if err != nil {
		return nil, err
	}
	var out []*driver.Handle
	for _, id := range ids {
		var h *driver.Handle
		err := s.tryWith(ctx, id, func(ctx context.Context, d *Driver) error {
			var e error
			h, e = d.Get(ctx, id)
			return e
		})
		if errors.Is(err, ErrNotFound) {
			continue
		}
		if err != nil {
			return nil, err
		}
		if h != nil && h.Status != driver.StatusNotFound {
			out = append(out, h)
		}
	}
	return out, nil
}

// Try the provider lock before claiming the interval. Busy guests can be
// retried on the next tick without waiting for another full renewal period.
func (s *Shared) maintainGuest(ctx context.Context, id string) error {
	guard, err := s.opts.Cluster.TryLock(ctx, "provider/"+id)
	if err != nil || guard == nil {
		return err
	}
	defer guard.Release()
	if !s.opts.Cluster.Due(guard.Context, "renew/"+id, s.opts.RenewInterval*3/4) {
		return nil
	}
	return s.loaded(guard, id, func(ctx context.Context, d *Driver) error {
		if e := d.entries[id]; e != nil {
			d.sweepEntry(ctx, e)
		}
		return nil
	})
}

func (s *Shared) maintain(ctx context.Context) {
	// A slow provider request or cleanup must not block unrelated renewals.
	work := make(chan string)
	var workers sync.WaitGroup
	for range 8 {
		workers.Go(func() {
			for id := range work {
				if err := s.maintainGuest(ctx, id); err != nil && ctx.Err() == nil {
					log.Warn().Err(err).Str("sandbox_id", id).Msg("maintain guest failed")
				}
			}
		})
	}
	defer func() { close(work); workers.Wait() }()
	tick := time.NewTicker(s.opts.RenewInterval / 4)
	defer tick.Stop()
	for {
		ids, err := s.ids(ctx)
		if err != nil && ctx.Err() == nil {
			log.Warn().Err(err).Msg("list gateway renewals failed")
		}
		for _, id := range ids {
			select {
			case <-ctx.Done():
				return
			case work <- id:
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
	}
}
