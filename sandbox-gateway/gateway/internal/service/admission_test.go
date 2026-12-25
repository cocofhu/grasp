package service

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"sandbox-gateway/internal/models"
	"sandbox-gateway/internal/store"

	"gorm.io/gorm"
)

func TestCanceledCreateDoesNotOutliveAdmission(t *testing.T) {
	s, d := sharedService(t)
	ctx := t.Context()
	for i := range 8 {
		guard, err := s.acquire(ctx, fmt.Sprintf("busy-%d", i), true)
		if err != nil {
			t.Fatal(err)
		}
		defer guard.Release()
	}
	request, cancel := context.WithTimeout(ctx, 100*time.Millisecond)
	defer cancel()
	result := make(chan error, 1)
	go func() { _, err := s.Create(request, CreateRequest{}); result <- err }()
	select {
	case err := <-result:
		if !errors.Is(err, context.DeadlineExceeded) {
			t.Fatal("create ignored request deadline", err)
		}
	case <-time.After(time.Second):
		t.Fatal("cancelled create still queued for a lifecycle slot")
	}
	if rows, err := s.List(ListFilter{}); err != nil || len(rows) != 0 || d.LastCreate() != nil {
		t.Fatal("cancelled request was admitted", err)
	}
}

func TestCommittedCreateSurvivesRequestCancel(t *testing.T) {
	s, _, db := provisioningService(t)
	request, cancel := context.WithCancel(t.Context())
	defer cancel()
	if err := db.Callback().Create().After("gorm:commit_or_rollback_transaction").Register("test:lost-create-reply", func(tx *gorm.DB) {
		if _, ok := tx.Statement.Dest.(*models.Sandbox); ok && tx.Error == nil {
			cancel()
		}
	}); err != nil {
		t.Fatal(err)
	}
	sb, err := s.Create(request, CreateRequest{})
	if err != nil || request.Err() == nil {
		t.Fatal("lost acceptance", err)
	}
	waitSvcRunning(t, s, sb.ID)
}

func TestSharedReservationHasOneOutcome(t *testing.T) {
	s, d := sharedService(t)
	peer := New(d, s.store, s.cfg)
	ctx := t.Context()
	for i := range 10 {
		name := fmt.Sprintf("allocation-%d", i)
		req := CreateRequest{Labels: map[string]string{"grasp.managed": "owner", "grasp.name": name}}
		start := make(chan struct{})
		result := make(chan error, 1)
		go func() { <-start; _, err := s.Create(ctx, req); result <- err }()
		close(start)
		closed, err := peer.CloseReservation(ctx, "owner", name)
		admission := <-result
		if err != nil || (closed && !errors.Is(admission, store.ErrClosedReservation)) || (!closed && admission != nil) {
			t.Fatalf("close and admission disagreed: closed=%t err=%v admission=%v", closed, err, admission)
		}
		rows, err := peer.List(ListFilter{Labels: req.Labels})
		if err != nil || (len(rows) == 0) != closed {
			t.Fatalf("closed=%t records=%d err=%v", closed, len(rows), err)
		}
	}
	if err := s.Drain(ctx); err != nil {
		t.Fatal(err)
	}
}
