package notificationtest

import (
	"errors"
	"math"
	"reflect"
	"testing"
	"time"

	"github.com/cocofhu/grasp/internal/notification/api"
)

// Fixture pairs the public service with a way to publish a terminal run.
type Fixture struct {
	Service api.Service
	Publish func(api.Item) error
}

// RunContract checks each case against a fresh inbox.
func RunContract(t *testing.T, open func(*testing.T) Fixture) {
	t.Helper()
	t.Run("baseline_counts_filters_and_pages", func(t *testing.T) {
		checkHistory(t, open(t))
	})
	t.Run("read_markers_are_idempotent_and_scoped", func(t *testing.T) {
		checkReadMarkers(t, open(t))
	})
	t.Run("invalid_input", func(t *testing.T) {
		service := open(t).Service
		if _, err := service.ListPage(" ", "", 1, 20); !errors.Is(err, api.ErrUsernameRequired) {
			t.Errorf("ListPage with blank reader: %v", err)
		}
		if err := service.MarkRead(" ", "run"); !errors.Is(err, api.ErrUsernameRequired) {
			t.Errorf("MarkRead with blank reader: %v", err)
		}
		if err := service.MarkRead("alice", " "); !errors.Is(err, api.ErrRunIDRequired) {
			t.Errorf("MarkRead with blank run ID: %v", err)
		}
		if err := service.MarkAllRead(" "); !errors.Is(err, api.ErrUsernameRequired) {
			t.Errorf("MarkAllRead with blank reader: %v", err)
		}
	})
}

func checkHistory(t *testing.T, fixture Fixture) {
	t.Helper()
	now := time.Now()
	old := notification("old", "completed", now.Add(-time.Hour))
	publish(t, fixture, old)
	old.BeforeBaseline = true
	requirePage(t, fixture.Service, " alice ", "", 0, 0, api.Page{
		Items: []api.Item{old}, Page: 1, PageSize: api.DefaultPageSize,
		Total: 1, AllCount: 1, ReadCount: 1,
	})

	first := notification("a", "completed", now.Add(time.Hour))
	second := notification("b", "failed", now.Add(time.Hour))
	publish(t, fixture, first, second)
	first.Unread, second.Unread = true, true

	requirePage(t, fixture.Service, "alice", " UnReAd ", 1, 1, api.Page{
		Items: []api.Item{second}, Page: 1, PageSize: 1,
		Total: 2, AllCount: 3, UnreadCount: 2, ReadCount: 1,
	})
	requirePage(t, fixture.Service, "alice", "unread", 2, 1, api.Page{
		Items: []api.Item{first}, Page: 2, PageSize: 1,
		Total: 2, AllCount: 3, UnreadCount: 2, ReadCount: 1,
	})
	requirePage(t, fixture.Service, "alice", "read", 1, 1, api.Page{
		Items: []api.Item{old}, Page: 1, PageSize: 1,
		Total: 1, AllCount: 3, UnreadCount: 2, ReadCount: 1,
	})
	requirePage(t, fixture.Service, "alice", "unrecognized", 4, 1, api.Page{
		Items: []api.Item{}, Page: 4, PageSize: 1,
		Total: 3, AllCount: 3, UnreadCount: 2, ReadCount: 1,
	})
	requirePage(t, fixture.Service, "alice", "all", math.MaxInt, math.MaxInt, api.Page{
		Items: []api.Item{}, Page: math.MaxInt, PageSize: math.MaxInt,
		Total: 3, AllCount: 3, UnreadCount: 2, ReadCount: 1,
	})
	requirePage(t, fixture.Service, "alice", "all", 1, math.MaxInt, api.Page{
		Items: []api.Item{second, first, old}, Page: 1, PageSize: math.MaxInt,
		Total: 3, AllCount: 3, UnreadCount: 2, ReadCount: 1,
	})
}

func checkReadMarkers(t *testing.T, fixture Fixture) {
	t.Helper()
	service := fixture.Service
	for _, username := range []string{"alice", "bob"} {
		requirePage(t, service, username, "all", 1, 1, api.Page{Items: []api.Item{}, Page: 1, PageSize: 1})
	}
	now := time.Now()
	first := notification("first", "completed", now.Add(time.Hour))
	second := notification("second", "failed", now.Add(2*time.Hour))
	publish(t, fixture, first, second)
	for range 2 {
		if err := service.MarkRead(" alice ", " first "); err != nil {
			t.Fatal(err)
		}
	}
	requirePage(t, service, "alice", "read", 1, 20, api.Page{
		Items: []api.Item{first}, Page: 1, PageSize: 20,
		Total: 1, AllCount: 2, UnreadCount: 1, ReadCount: 1,
	})
	first.Unread, second.Unread = true, true
	requirePage(t, service, "bob", "unread", 1, 20, api.Page{
		Items: []api.Item{second, first}, Page: 1, PageSize: 20,
		Total: 2, AllCount: 2, UnreadCount: 2,
	})

	for range 2 {
		if err := service.MarkAllRead("alice"); err != nil {
			t.Fatal(err)
		}
	}
	third := notification("third", "completed", now.Add(3*time.Hour))
	publish(t, fixture, third)
	third.Unread = true
	requirePage(t, service, "alice", "unread", 1, 20, api.Page{
		Items: []api.Item{third}, Page: 1, PageSize: 20,
		Total: 1, AllCount: 3, UnreadCount: 1, ReadCount: 2,
	})
	requirePage(t, service, "bob", "unread", 1, 20, api.Page{
		Items: []api.Item{third, second, first}, Page: 1, PageSize: 20,
		Total: 3, AllCount: 3, UnreadCount: 3,
	})
}

func notification(id, status string, finishedAt time.Time) api.Item {
	return api.Item{
		RunID: id, Status: status, Title: id, WorkflowName: "Contract Workflow",
		StartedAt:      finishedAt.Add(-time.Minute).UTC().Format(time.RFC3339Nano),
		FinishedApprox: finishedAt.UTC().Format(time.RFC3339Nano),
	}
}

func publish(t *testing.T, fixture Fixture, items ...api.Item) {
	t.Helper()
	for _, item := range items {
		if err := fixture.Publish(item); err != nil {
			t.Fatalf("publish %s: %v", item.RunID, err)
		}
	}
}

func requirePage(t *testing.T, service api.Service, username, filter string, page, size int, want api.Page) {
	t.Helper()
	got, err := service.ListPage(username, filter, page, size)
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("ListPage(%q, %q, %d, %d) = %+v, %v; want %+v", username, filter, page, size, got, err, want)
	}
}
