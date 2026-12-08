// Package notification lists terminal-run notifications and records per-user reads.
package notification

import (
	"sort"
	"strings"
	"time"

	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/notification/api"
	"github.com/cocofhu/grasp/internal/notification/internal/store"
	runapi "github.com/cocofhu/grasp/internal/run/api"

	"gorm.io/gorm"
)

//grasp:enum
type notificationFilter string

const (
	notificationFilterAll    notificationFilter = "all"
	notificationFilterUnread notificationFilter = "unread"
	notificationFilterRead   notificationFilter = "read"
)

// Service evaluates notification state using Run projections and its own storage.
type Service struct {
	store store.Store
	runs  runapi.NotificationRunReader
}

var _ api.Service = (*Service)(nil)

func New(db *gorm.DB, runs runapi.NotificationRunReader) *Service {
	return &Service{store: store.New(db), runs: runs}
}

type notificationEnriched struct {
	item api.Item
}

// ListPage returns one page of terminal-run notifications for filter=all|unread|read,
// plus true totals for all/unread/read across the full inbox (not just the page).
func (s *Service) ListPage(username, filter string, page, pageSize int) (api.Page, error) {
	username, err := requireUsername(username)
	if err != nil {
		return api.Page{}, err
	}
	enabledAt, err := s.store.EnsureBaseline(username)
	if err != nil {
		return api.Page{}, err
	}

	filter = strings.TrimSpace(strings.ToLower(filter))
	if filter == "" {
		filter = "all"
	}
	switch filter {
	case string(notificationFilterAll), string(notificationFilterUnread), string(notificationFilterRead):
	default:
		filter = "all"
	}
	if page < 1 {
		page = 1
	}
	if pageSize < 1 {
		pageSize = api.DefaultPageSize
	}

	enriched, err := s.buildEnrichedList(username, enabledAt)
	if err != nil {
		return api.Page{}, err
	}

	var allCount, unreadCount, readCount int64
	filtered := make([]notificationEnriched, 0, len(enriched))
	for _, e := range enriched {
		allCount++
		if e.item.Unread {
			unreadCount++
		} else {
			readCount++
		}
		switch filter {
		case string(notificationFilterUnread):
			if e.item.Unread {
				filtered = append(filtered, e)
			}
		case string(notificationFilterRead):
			if !e.item.Unread {
				filtered = append(filtered, e)
			}
		default:
			filtered = append(filtered, e)
		}
	}

	total := int64(len(filtered))
	start := (page - 1) * pageSize
	if start > len(filtered) {
		start = len(filtered)
	}
	end := start + pageSize
	if end > len(filtered) {
		end = len(filtered)
	}

	items := make([]api.Item, 0, end-start)
	for _, e := range filtered[start:end] {
		items = append(items, e.item)
	}

	return api.Page{
		Items:       items,
		Page:        page,
		PageSize:    pageSize,
		Total:       total,
		AllCount:    allCount,
		UnreadCount: unreadCount,
		ReadCount:   readCount,
	}, nil
}

// MarkRead inserts an ignore row for (username, runID). Idempotent.
func (s *Service) MarkRead(username, runID string) error {
	username, err := requireUsername(username)
	if err != nil {
		return err
	}
	runID = strings.TrimSpace(runID)
	if runID == "" {
		return api.ErrRunIDRequired
	}
	if _, err := s.store.EnsureBaseline(username); err != nil {
		return err
	}
	return s.store.InsertRead(username, runID)
}

// MarkAllRead inserts a read row for every unread terminal run for the user.
// The client does not send an id list. Existing rows are left in place.
func (s *Service) MarkAllRead(username string) error {
	username, err := requireUsername(username)
	if err != nil {
		return err
	}
	enabledAt, err := s.store.EnsureBaseline(username)
	if err != nil {
		return err
	}
	enriched, err := s.buildEnrichedList(username, enabledAt)
	if err != nil {
		return err
	}
	for _, e := range enriched {
		if !e.item.Unread {
			continue
		}
		if err := s.store.InsertRead(username, e.item.RunID); err != nil {
			return err
		}
	}
	return nil
}

func (s *Service) buildEnrichedList(username string, enabledAt time.Time) ([]notificationEnriched, error) {
	runs := s.runs.TerminalRunsForNotifications()
	ids := make([]string, 0, len(runs))
	enriched := make([]notificationEnriched, 0, len(runs))
	for _, r := range runs {
		item, ok := mapRunToNotification(r)
		if !ok {
			continue
		}
		ids = append(ids, item.RunID)
		enriched = append(enriched, notificationEnriched{item: item})
	}
	sort.SliceStable(enriched, func(i, j int) bool {
		ti := parseMillis(enriched[i].item.FinishedApprox, enriched[i].item.StartedAt)
		tj := parseMillis(enriched[j].item.FinishedApprox, enriched[j].item.StartedAt)
		if ti != tj {
			return ti > tj
		}
		return enriched[i].item.RunID > enriched[j].item.RunID
	})
	read, err := s.store.ReadSet(username, ids)
	if err != nil {
		return nil, err
	}
	for i := range enriched {
		finished := parseTime(enriched[i].item.FinishedApprox, enriched[i].item.StartedAt)
		before := !finished.IsZero() && !enabledAt.IsZero() && !finished.After(enabledAt)
		enriched[i].item.BeforeBaseline = before
		_, marked := read[enriched[i].item.RunID]
		enriched[i].item.Unread = !before && !marked && !finished.IsZero() && finished.After(enabledAt)
	}
	return enriched, nil
}

func requireUsername(username string) (string, error) {
	username = strings.TrimSpace(username)
	if username == "" {
		return "", api.ErrUsernameRequired
	}
	return username, nil
}

// mapRunToNotification projects a terminal run into an inbox item (no unread flags).
func mapRunToNotification(r runapi.NotificationRun) (api.Item, bool) {
	status := models.RunStatus(r.Status)
	if status != models.RunStatusCompleted && status != models.RunStatusFailed {
		return api.Item{}, false
	}
	raw := strings.TrimSpace(r.Title)
	workflowName := strings.TrimSpace(r.WorkflowName)
	finished := finishedApprox(r)
	started := r.StartedAt
	if started.IsZero() {
		started = r.CreatedAt
	}

	title := raw
	if title == "" {
		title = workflowName
	}
	if title == "" {
		title = r.ID
	}
	titleNeutral := false
	if isNoisyNotificationTitle(title) {
		name := workflowName
		if name == "" {
			name = r.ID
		}
		title = name + " · " + r.Status
		titleNeutral = true
	}

	return api.Item{
		RunID:          r.ID,
		Status:         r.Status,
		Title:          title,
		TitleNeutral:   titleNeutral,
		WorkflowName:   workflowName,
		StartedAt:      formatTimeUTC(started),
		FinishedApprox: formatTimeUTC(finished),
	}, true
}

func finishedApprox(r runapi.NotificationRun) time.Time {
	start := r.StartedAt
	if start.IsZero() {
		start = r.CreatedAt
	}
	if r.DurationSec > 0 && !start.IsZero() {
		return start.Add(time.Duration(r.DurationSec) * time.Second)
	}
	return start
}

func formatTimeUTC(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.UTC().Format(time.RFC3339Nano)
}

func parseTime(finishedApprox, startedAt string) time.Time {
	for _, s := range []string{finishedApprox, startedAt} {
		s = strings.TrimSpace(s)
		if s == "" {
			continue
		}
		if t, err := time.Parse(time.RFC3339Nano, s); err == nil {
			return t
		}
		if t, err := time.Parse(time.RFC3339, s); err == nil {
			return t
		}
	}
	return time.Time{}
}

func parseMillis(finishedApprox, startedAt string) int64 {
	t := parseTime(finishedApprox, startedAt)
	if t.IsZero() {
		return 0
	}
	return t.UnixMilli()
}
