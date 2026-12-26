package e2b

import (
	"context"
	"database/sql"
	"errors"
	"sandbox-gateway/internal/cluster"
	"sandbox-gateway/internal/database"
	"sandbox-gateway/internal/dbtest"
	"sandbox-gateway/internal/driver"
	"sort"
	"strings"
	"testing"
	"time"
)

func testJournal(t *testing.T) *cluster.Cluster {
	t.Helper()
	cfg, _ := dbtest.Postgres(t)
	db, err := database.Open(cfg)
	if err != nil {
		t.Fatal(err)
	}
	pool, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = pool.Close() })
	c, err := cluster.NewJournal(pool, "test-installation", "AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA=")
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func privateStateDriver(t *testing.T) *Driver {
	t.Helper()
	return &Driver{opts: Options{OwnerID: "state-owner", Cluster: testJournal(t)}, entries: map[string]*entry{}}
}

func (d *Driver) Close() error { d.cancel(); <-d.done; return nil }
func (d *Driver) journalExists(ctx context.Context, id string) error {
	_, _, err := d.opts.Cluster.Read(ctx, "e2b/"+id)
	return err
}
func TestPrivateStateRoundTrip(t *testing.T) {
	d := privateStateDriver(t)
	r := privateStateRecord()
	if err := d.save(&r); err != nil {
		t.Fatal(err)
	}
	var raw string
	err := d.opts.Cluster.DB.QueryRow("SELECT body FROM gateway_state WHERE name=$1", "e2b/"+r.ID).Scan(&raw)
	if err != nil || strings.Contains(raw, "private-") {
		t.Fatal("unencrypted journal", err)
	}
	if err = d.load(t.Context(), r.ID); err != nil {
		t.Fatal(err)
	}
	if d.entries[r.ID].record.Provider.TrafficAccessToken != r.Provider.TrafficAccessToken {
		t.Fatal("token not restored")
	}
	stale := r
	r.Phase = "creating"
	if err = d.save(&r); err != nil {
		t.Fatal(err)
	}
	if err = d.save(&stale); err == nil {
		t.Fatal("stale record update")
	}
	if err = d.load(t.Context(), r.ID); err != nil || d.entries[r.ID].record.Phase != "deleting" {
		t.Fatal("interrupted create", err)
	}
	if !errors.Is(d.journalExists(t.Context(), "missing"), sql.ErrNoRows) {
		t.Fatal("missing journal")
	}
}
func TestRejectCorruptPrivateState(t *testing.T) {
	for name, mutate := range map[string]func(*record){
		"provider owner": func(r *record) { r.Provider.Metadata[ownerLabel] = "other" },
		"phase":          func(r *record) { r.Phase = "invalid" },
		"no envd":        func(r *record) { r.Provider.EnvdAccessToken = "" },
		"no traffic":     func(r *record) { r.Provider.TrafficAccessToken = "" },
	} {
		t.Run(name, func(t *testing.T) {
			d := privateStateDriver(t)
			r := privateStateRecord()
			mutate(&r)
			if err := d.save(&r); err != nil {
				t.Fatal(err)
			}
			if err := d.load(t.Context(), r.ID); err == nil {
				t.Fatal("accepted invalid private record")
			}
		})
	}
}

func privateStateRecord() record {
	return record{ID: "state-id", Phase: "running", Provider: Sandbox{ID: "provider-id", EnvdAccessToken: "private-envd-token", TrafficAccessToken: "private-traffic-token", Metadata: map[string]string{ownerLabel: "state-owner", idLabel: "state-id", driverLabel: "e2b"}}, Secrets: []string{"private-user-value"}, Profile: TemplateProfile{Image: "image", TemplateID: "template", CPUCores: 2, MemoryMB: 3072, DiskGi: 20}}
}

func (d *Driver) restoreAllocations() error {
	for _, e := range d.entries {
		if e.record.Phase != "running" {
			continue
		}
		ctx, cancel := context.WithTimeout(context.Background(), d.opts.BootTimeout)
		_, err := d.refresh(ctx, &e.record)
		cancel()
		if err != nil {
			return err
		}
	}
	return nil
}

func (d *Driver) List(ctx context.Context) ([]*driver.Handle, error) {
	d.mu.Lock()
	ids := make([]string, 0, len(d.entries))
	for id := range d.entries {
		ids = append(ids, id)
	}
	d.mu.Unlock()
	sort.Strings(ids)
	var result []*driver.Handle
	for _, id := range ids {
		h, err := d.Get(ctx, id)
		if errors.Is(err, ErrNotFound) {
			continue
		}
		if err != nil {
			return nil, err
		}
		if h.Status != driver.StatusNotFound {
			result = append(result, h)
		}
	}
	return result, nil
}

func (d *Driver) maintain(ctx context.Context) {
	defer close(d.done)
	d.sweep(ctx)
	ticker := time.NewTicker(d.opts.RenewInterval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			d.sweep(ctx)
		}
	}
}
func (d *Driver) sweep(ctx context.Context) {
	d.mu.Lock()
	entries := make([]*entry, 0, len(d.entries))
	for _, e := range d.entries {
		entries = append(entries, e)
	}
	d.mu.Unlock()
	for _, e := range entries {
		d.sweepEntry(ctx, e)
	}
}

// The private driver runs both parts of a maintenance pass synchronously.
func (d *Driver) sweepEntry(ctx context.Context, e *entry) {
	if cleanup, _ := d.renewEntry(ctx, e, d.opts.RenewInterval); cleanup {
		_ = d.cleanupEntry(ctx, e)
	}
}
