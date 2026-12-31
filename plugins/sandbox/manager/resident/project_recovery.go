package resident

import (
	"context"
	"errors"
	"net/http"
	"sync"
	"time"

	apperr "github.com/cocofhu/grasp/kernel/errors"
	"github.com/cocofhu/grasp/kernel/i18n"
	sandboxcodes "github.com/cocofhu/grasp/plugins/sandbox/api/errcodes"
	"github.com/cocofhu/grasp/plugins/sandbox/gateway"
	sandboxops "github.com/cocofhu/grasp/plugins/sandbox/manager"
	sandboxmsg "github.com/cocofhu/grasp/plugins/sandbox/messages"
	"github.com/cocofhu/grasp/plugins/sandbox/records/api/sandboxstate"
	sandboxrecords "github.com/cocofhu/grasp/plugins/sandbox/records/api/storage"
)

// Wake restores the project and verifies bridge readiness for all its chats.
func (s *Service) Wake(ctx context.Context, id uint) error {
	ctx, cancel := context.WithTimeout(ctx, 20*time.Minute)
	defer cancel()
	use, err := s.pinRunningProject(ctx, id)
	if err != nil {
		if errors.Is(err, gateway.ErrPausePending) {
			return apperr.Wrap(err, http.StatusServiceUnavailable, sandboxcodes.PausePending, "sandbox is saving a snapshot", nil)
		}
		return apperr.APIError(http.StatusServiceUnavailable, sandboxmsg.ErrorsSandboxRecoveryFailed, i18n.Args{"Detail": err})
	}
	defer use.release()
	// Readiness is per caller. A slow handshake must not hold the project
	// lock, and a failed or cancelled probe must not overwrite shared state.
	if !s.probeReleasedChat(ctx, id, use.guest) {
		if err := s.waitProjectBridge(ctx, use.guest); err != nil {
			return apperr.APIError(http.StatusServiceUnavailable, sandboxmsg.ErrorsSandboxBridgeNotReady, i18n.Args{"Detail": err})
		}
	}
	if err := sandboxrecords.NewRecords(s.db).CheckWorkspace(ctx, id, use.owner); err != nil {
		return err
	}
	s.MarkModelActivity(id)
	return nil
}

func (s *Service) probeReleasedChat(ctx context.Context, id uint, sb *gateway.Sandbox) bool {
	sessionID, chatID := sandboxops.ChatWakeTarget(ctx)
	if sb == nil || sessionID == "" || chatID == "" || s.conversationBridgeReady != nil {
		return false
	}
	s.mu.Lock()
	b := s.chats[sessionID]
	if b == nil || b.sandboxID != id || b.observer || b.busy {
		s.mu.Unlock()
		return false
	}
	client := b.client
	s.mu.Unlock()
	return client.ProbeReleased(ctx, sb.ACP().WithChatID(chatID))
}

func (s *Service) waitProjectBridge(ctx context.Context, sb *gateway.Sandbox) error {
	if sb == nil {
		return errors.New("project guest is unavailable")
	}
	if s.conversationBridgeReady != nil {
		return s.conversationBridgeReady(ctx, sb)
	}
	return gateway.WaitForACPReady(ctx, sb.Host, sb.Port, sb.Password, 120*time.Second)
}

// RecoverProjectSandboxes retries durable queued work. Saved projects with no
// pending turns stay asleep until an explicit access.
func (s *Service) RecoverProjectSandboxes(ctx context.Context) {
	s.startup.RetryStarts(ctx)
	if s.conversationBusy == nil || s.mgr == nil {
		return
	}
	rows, err := sandboxrecords.NewRecords(s.db).RecoveringResidents()
	if err != nil {
		return
	}
	// A bridge can take minutes to respond. Keep other eligible projects
	// moving without starting unbounded wake requests during a restart.
	const maxWakes = 4
	slots := make(chan struct{}, maxWakes)
	var wakes sync.WaitGroup
	defer wakes.Wait()
	for i := range rows {
		row := &rows[i]
		if ctx.Err() != nil {
			return
		}
		if row.CleanupPending || row.ProjectID == "" || !s.conversationBusy(row.ID) || row.Status == sandboxstate.SandboxStatusSaving || row.Status == sandboxstate.SandboxStatusResuming {
			continue
		}
		select {
		case <-ctx.Done():
			return
		case slots <- struct{}{}:
		}
		wakes.Go(func() {
			defer func() { <-slots }()
			if s.Wake(ctx, row.ID) == nil {
				s.invokeConversationRecoveredHook(row.ID)
			}
		})
	}
}

// RunProjectRecovery owns both scans, including the first one. A slow guest
// must not hold up discovery of abandoned turns on other projects. Each
// loop is serial with itself, and shutdown waits for both to leave the DB.
func (s *Service) RunProjectRecovery(ctx context.Context, retryQueues func()) {
	var workers sync.WaitGroup
	workers.Go(func() {
		runRecoveryScan(ctx, func(initial bool) {
			s.RecoverProjectSandboxes(ctx)
			if !initial && ctx.Err() == nil {
				s.observeProjectPauses(ctx)
			}
		})
	})
	if retryQueues != nil {
		runRecoveryScan(ctx, func(_ bool) { retryQueues() })
	}
	workers.Wait()
}

func runRecoveryScan(ctx context.Context, scan func(initial bool)) {
	ticker := time.NewTicker(30 * time.Second)
	defer ticker.Stop()
	for initial := true; ctx.Err() == nil; initial = false {
		scan(initial)
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

func (s *Service) observeProjectPauses(ctx context.Context) {
	if s.mgr == nil {
		return
	}
	records := sandboxrecords.NewRecords(s.db)
	rows, err := records.RunningResidents()
	if err != nil {
		return
	}
	for _, row := range rows {
		if ctx.Err() != nil {
			return
		}
		if row.ProjectID == "" || row.CleanupPending {
			continue
		}
		status, err := s.mgr.ProbeStatus(ctx, row.Name)
		if err == nil && status == string(sandboxstate.SandboxObservationRunning) && len(row.PendingChatReleases) > 0 {
			s.retryChatReleases(ctx, &row)
			continue
		}
		if err != nil || (status != string(sandboxstate.SandboxObservationStopped) && status != string(sandboxstate.SandboxObservationExited)) {
			continue
		}
		release, err := s.lockSandboxRecovery(ctx, row.ID)
		if err != nil {
			return
		}
		// A turn may have resumed this project while we were waiting.
		again, err := s.mgr.ProbeStatus(ctx, row.Name)
		if err == nil && again == status && records.RecordPaused(&row) {
			s.disconnectSessions(row.ID)
			s.invokeConversationPausedHook(row.ID)
		}
		release()
	}
}
