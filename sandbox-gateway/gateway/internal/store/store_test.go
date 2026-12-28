package store

import (
	"context"
	"errors"

	"testing"

	"sandbox-gateway/internal/database"
	"sandbox-gateway/internal/models"

	"sandbox-gateway/internal/dbtest"
)

func testStore(t *testing.T) *Store {
	t.Helper()
	pg, _ := dbtest.Postgres(t)
	db, err := database.Open(pg)
	if err != nil {
		t.Fatal(err)
	}
	return New(db)
}

func TestStoreCRUD(t *testing.T) {
	st := testStore(t)
	sb := &models.Sandbox{ID: "a1", Name: "n1", Status: models.StatusCreating, Image: "img"}
	sb.SetEnv(map[string]string{"K": "V"})
	sb.SetLabels(map[string]string{"l": "1"})
	if err := st.Create(context.Background(), sb); err != nil {
		t.Fatal(err)
	}
	got, err := st.Get(context.Background(), "a1")
	if err != nil {
		t.Fatal(err)
	}
	env, envErr := got.Env()
	labels, labelsErr := got.Labels()
	if envErr != nil || labelsErr != nil || env["K"] != "V" || labels["l"] != "1" {
		t.Fatalf("unexpected saved record: %+v", got)
	}

	got.Status = models.StatusRunning
	if err := st.Save(context.Background(), got); err != nil {
		t.Fatal(err)
	}
	got2, _ := st.Get(context.Background(), "a1")
	if got2.Status != models.StatusRunning {
		t.Fatal(got2.Status)
	}

	list, err := st.List(context.Background(), ListFilter{})
	if err != nil || len(list) != 1 {
		t.Fatalf("list: %v %d", err, len(list))
	}

	byName, err := st.GetByName(context.Background(), "n1")
	if err != nil || byName.ID != "a1" {
		t.Fatalf("GetByName: %v %+v", err, byName)
	}
	if _, err := st.GetByName(context.Background(), "missing"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("GetByName missing: %v", err)
	}

	if err := st.Delete(context.Background(), "a1"); err != nil {
		t.Fatal(err)
	}
	_, err = st.Get(context.Background(), "a1")
	if !errors.Is(err, ErrNotFound) {
		t.Fatalf("want ErrNotFound, got %v", err)
	}
}

func TestListLabelFilter(t *testing.T) {
	st := testStore(t)
	a := &models.Sandbox{ID: "a", Name: "na", Status: models.StatusRunning, Image: "img"}
	a.SetLabels(map[string]string{"owner": "team-a", "env": "prod"})
	b := &models.Sandbox{ID: "b", Name: "nb", Status: models.StatusRunning, Image: "img"}
	b.SetLabels(map[string]string{"owner": "team-b", "env": "prod"})
	c := &models.Sandbox{ID: "c", Name: "nc", Status: models.StatusRunning, Image: "img"}
	c.SetLabels(map[string]string{"owner": "team-a", "env": "dev"})
	for _, sb := range []*models.Sandbox{a, b, c} {
		if err := st.Create(context.Background(), sb); err != nil {
			t.Fatal(err)
		}
	}

	got, err := st.List(context.Background(), ListFilter{Labels: map[string]string{"owner": "team-a"}})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 {
		t.Fatalf("owner=team-a: want 2 got %d", len(got))
	}

	got, err = st.List(context.Background(), ListFilter{Labels: map[string]string{"owner": "team-a", "env": "prod"}})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].ID != "a" {
		t.Fatalf("AND filter: %+v", got)
	}

	got, err = st.List(context.Background(), ListFilter{Labels: map[string]string{"owner": "missing"}})
	if err != nil || len(got) != 0 {
		t.Fatalf("want empty, got %v err=%v", got, err)
	}
}

func TestLabelFilterRejectsMalformedLabels(t *testing.T) {
	st := testStore(t)
	// Inject a corrupt stored row independently of admission validation.
	sb := &models.Sandbox{ID: "bad", LabelsJSON: `{"owner":"matching","bad":null}`}
	if err := st.Create(t.Context(), sb); err == nil {
		t.Fatal("admission accepted malformed labels")
	}
	if err := st.db.Create(sb).Error; err != nil {
		t.Fatal(err)
	}
	if got, err := st.List(t.Context(), ListFilter{Labels: map[string]string{"owner": "matching"}}); err == nil || got != nil {
		t.Fatalf("partial label match returned %v, %v", got, err)
	}
}

func TestTransitionStatusYieldsToConcurrentWrites(t *testing.T) {
	st := testStore(t)
	ctx := context.Background()
	sb := &models.Sandbox{ID: "a1", Name: "n1", Status: models.StatusRunning, Image: "img"}
	if err := st.Create(ctx, sb); err != nil {
		t.Fatal(err)
	}
	stale := *sb
	stale.Status = models.StatusStopped
	if changed, err := st.TransitionStatus(ctx, &stale, models.StatusRunning, ""); err != nil || changed {
		t.Fatalf("stale from-status applied: %v %v", changed, err)
	}
	stale = *sb
	if err := st.Save(ctx, sb); err != nil {
		t.Fatal(err)
	}
	if changed, err := st.TransitionStatus(ctx, &stale, models.StatusError, "stale"); err != nil || changed {
		t.Fatalf("stale version applied: %v %v", changed, err)
	}
	if changed, err := st.TransitionStatus(ctx, sb, models.StatusError, "gone"); err != nil || !changed {
		t.Fatalf("matching transition not applied: %v %v", changed, err)
	}
	got, err := st.Get(ctx, "a1")
	if err != nil || got.Status != models.StatusError || got.Error != "gone" {
		t.Fatalf("transition changed more than status: %+v %v", got, err)
	}
	if err := st.Delete(ctx, "a1"); err != nil {
		t.Fatal(err)
	}
	if changed, err := st.TransitionStatus(ctx, got, models.StatusRunning, ""); err != nil || changed {
		t.Fatalf("transition touched a deleted record: %v %v", changed, err)
	}
	if _, err := st.Get(ctx, "a1"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("deleted record resurrected: %v", err)
	}
}

func TestDeleteErrorPreservesCancellationVersion(t *testing.T) {
	st := testStore(t)
	ctx := t.Context()
	sb := &models.Sandbox{ID: "cleanup", Status: models.StatusRunning}
	if err := st.Create(ctx, sb); err != nil {
		t.Fatal(err)
	}
	if err := st.RecordDeleteError(ctx, sb); err == nil {
		t.Fatal("annotated live workload")
	}
	before := *sb
	sb.Status = models.StatusDeleting
	if err := st.Save(ctx, sb); err != nil {
		t.Fatal(err)
	}
	if err := st.RecordDeleteError(ctx, &before); err == nil {
		t.Fatal("accepted stale version")
	}
	// Compare stored timestamps at PostgreSQL precision.
	sb, err := st.Get(ctx, sb.ID)
	if err != nil {
		t.Fatal(err)
	}
	for _, diagnostic := range []string{"temporary outage", "version conflict"} {
		sb.Error = diagnostic
		if err := st.RecordDeleteError(ctx, sb); err != nil {
			t.Fatal(err)
		}
		got, err := st.Get(ctx, sb.ID)
		if err != nil || got.Error != diagnostic || !got.UpdatedAt.Equal(sb.UpdatedAt) || got.Status != models.StatusDeleting {
			t.Fatal("changed cancellation window", err)
		}
	}
	cancelled, stop := context.WithCancel(ctx)
	stop()
	if err := st.RecordDeleteError(cancelled, sb); !errors.Is(err, context.Canceled) {
		t.Fatal("ignored failed write", err)
	}
	if err := st.Delete(ctx, sb.ID); err != nil {
		t.Fatal(err)
	}
	if err := st.RecordDeleteError(ctx, sb); err == nil {
		t.Fatal("annotated retired workload")
	}
}

func TestDeleteProgressPreservesVersion(t *testing.T) {
	ctx := t.Context()
	st := testStore(t)
	sb := &models.Sandbox{ID: "one", Status: models.StatusDeleting, SpecJSON: "old"}
	if err := st.Create(ctx, sb); err != nil {
		t.Fatal(err)
	}
	original, err := st.Get(ctx, sb.ID)
	if err != nil {
		t.Fatal(err)
	}
	sb.SpecJSON = "confirmed"
	if err := st.RecordDeleteProgress(ctx, sb); err != nil {
		t.Fatal(err)
	}
	sb.Error = "cleanup failure"
	if err := st.RecordDeleteError(ctx, sb); err != nil {
		t.Fatal(err)
	}
	after, err := st.Get(ctx, sb.ID)
	if err != nil || after.SpecJSON != "confirmed" || after.Error != sb.Error || !after.UpdatedAt.Equal(original.UpdatedAt) {
		t.Fatal("lost deletion progress or changed its deadline", err)
	}
	if err := st.Delete(ctx, sb.ID); err != nil {
		t.Fatal(err)
	}
	if err := st.RecordDeleteProgress(ctx, sb); err == nil {
		t.Fatal("accepted checkpoint after deletion")
	}
}
