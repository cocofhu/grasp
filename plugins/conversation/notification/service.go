// Package notification lists chat notifications and records per-user reads.
package notification

import (
	"strings"
	"time"

	"gorm.io/gorm"

	"github.com/cocofhu/grasp/plugins/conversation/notification/api"
	"github.com/cocofhu/grasp/plugins/conversation/notification/internal/store"
	conversationapi "github.com/cocofhu/grasp/plugins/conversation/records/api"
)

//grasp:enum
type notificationFilter string

const (
	notificationFilterAll    notificationFilter = "all"
	notificationFilterUnread notificationFilter = "unread"
	notificationFilterRead   notificationFilter = "read"
)

// Service annotates account-owned chat summaries with read state.
type Service struct {
	store  store.Store
	source conversationapi.NotificationSource
}

var _ api.Service = (*Service)(nil)

func New(db *gorm.DB, source conversationapi.NotificationSource) *Service {
	return &Service{store: store.New(db), source: source}
}

// ListPage returns one page of chat notifications for filter=all|unread|read,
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
	filtered := make([]api.Item, 0, len(enriched))
	for _, e := range enriched {
		allCount++
		if e.Unread {
			unreadCount++
		} else {
			readCount++
		}
		switch filter {
		case string(notificationFilterUnread):
			if e.Unread {
				filtered = append(filtered, e)
			}
		case string(notificationFilterRead):
			if !e.Unread {
				filtered = append(filtered, e)
			}
		default:
			filtered = append(filtered, e)
		}
	}

	total := int64(len(filtered))
	start := len(filtered)
	if page-1 <= len(filtered)/pageSize {
		start = (page - 1) * pageSize
	}
	end := start + min(pageSize, len(filtered)-start)

	items := make([]api.Item, 0, end-start)
	items = append(items, filtered[start:end]...)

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

// MarkRead acknowledges the current completion of an owned session.
func (s *Service) MarkRead(username, sessionID string) error {
	username, err := requireUsername(username)
	if err != nil {
		return err
	}
	sessionID = strings.TrimSpace(sessionID)
	if sessionID == "" {
		return api.ErrSessionIDRequired
	}
	return s.markCompletions(username, sessionID)
}

func (s *Service) MarkAllRead(username string) error {
	username, err := requireUsername(username)
	if err != nil {
		return err
	}
	return s.markCompletions(username, "")
}

// Store the completion observed by this reader. A delayed mark-all must
// never acknowledge a later run of the same session.
func (s *Service) markCompletions(username, sessionID string) error {
	enabledAt, err := s.store.EnsureBaseline(username)
	if err != nil {
		return err
	}
	rows, read, err := s.completions(username, sessionID)
	if err != nil {
		return err
	}
	for _, row := range rows {
		done := completedAt(row)
		if done.After(read[row.ID]) && (sessionID != "" || done.After(enabledAt)) {
			if err := s.store.MarkRead(username, row.ID, done); err != nil {
				return err
			}
		}
	}
	return nil
}

func completedAt(row conversationapi.TerminalSession) time.Time {
	if row.ClosedAt != nil {
		return *row.ClosedAt
	}
	if !row.UpdatedAt.IsZero() {
		return row.UpdatedAt
	}
	return row.CreatedAt
}

func (s *Service) completions(username, sessionID string) ([]conversationapi.TerminalSession, map[string]time.Time, error) {
	rows, err := s.source.TerminalSessions(username, sessionID)
	if err != nil {
		return nil, nil, err
	}
	ids := make([]string, len(rows))
	for i, row := range rows {
		ids[i] = row.ID
	}
	read, err := s.store.ReadTimes(username, ids)
	return rows, read, err
}

func (s *Service) buildEnrichedList(username string, enabledAt time.Time) ([]api.Item, error) {
	rows, read, err := s.completions(username, "")
	if err != nil {
		return nil, err
	}
	items := make([]api.Item, 0, len(rows))
	for _, row := range rows {
		done := completedAt(row)
		items = append(items, api.Item{SessionID: row.ID, Title: row.Title, Status: row.Status,
			StartedAt: formatTimeUTC(row.CreatedAt), FinishedApprox: formatTimeUTC(done),
			Unread: done.After(read[row.ID]) && done.After(enabledAt), BeforeBaseline: !done.IsZero() && !done.After(enabledAt)})
	}
	return items, nil
}

func requireUsername(username string) (string, error) {
	username = strings.TrimSpace(username)
	if username == "" {
		return "", api.ErrUsernameRequired
	}
	return username, nil
}

func formatTimeUTC(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.UTC().Format(time.RFC3339Nano)
}
