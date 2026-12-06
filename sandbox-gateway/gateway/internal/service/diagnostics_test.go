package service

import (
	"context"
	"testing"
	"time"

	"sandbox-gateway/internal/driver/fake"
	"sandbox-gateway/internal/models"
)

type slowDiagnosticDriver struct {
	*fake.Driver
	started  chan struct{}
	release  chan struct{}
	finished chan struct{}
}

func (d *slowDiagnosticDriver) InstanceID(ctx context.Context, id string) (string, error) {
	close(d.started)
	defer close(d.finished)
	select {
	case <-ctx.Done():
		return "", ctx.Err()
	case <-d.release:
		return "replacement", nil
	}
}

func TestDiagnosticLookupDoesNotBlockDestroy(t *testing.T) {
	svc, drv, _ := testService(t)
	slow := &slowDiagnosticDriver{Driver: drv, started: make(chan struct{}), release: make(chan struct{}), finished: make(chan struct{})}
	svc.drv = slow
	sb, err := svc.Create(t.Context(), CreateRequest{})
	if err != nil {
		t.Fatal(err)
	}
	select {
	case <-slow.started:
	case <-time.After(3 * time.Second):
		t.Fatal("running identity lookup did not start")
	}
	done := make(chan error, 1)
	go func() { done <- svc.Destroy(t.Context(), sb.ID) }()
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(time.Second):
		t.Fatal("destroy waited for diagnostic lookup")
	}
	select {
	case <-slow.finished:
		t.Fatal("destroy returned only after the instance lookup had finished")
	default:
	}
	close(slow.release)
	page, err := svc.DiagnosticEvents(t.Context(), sb.ID, 0, 20)
	if err != nil || len(page.Events) < 4 || page.Events[len(page.Events)-1].Kind != "destroy.done" {
		t.Fatalf("incorrect lifecycle order: %+v, %v", page, err)
	}
	for _, item := range page.Events {
		if item.To == models.StatusRunning && item.Instance != "" {
			t.Fatalf("a superseded observation acquired a later provider identity: %+v", item)
		}
	}
}
