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

	var unread *bool
	switch notificationFilter(strings.TrimSpace(strings.ToLower(filter))) {
	case notificationFilterUnread:
		unread = new(true)
	case notificationFilterRead:
		unread = new(false)
	}
	if page < 1 {
		page = 1
	}
	if pageSize < 1 {
		pageSize = api.DefaultPageSize
	}

	result, err := s.store.Page(username, s.source.TerminalSessions(username, ""), enabledAt, unread, page, pageSize)
	if err != nil {
		return api.Page{}, err
	}
	items := make([]api.Item, 0, len(result.Rows))
	for _, row := range result.Rows {
		done := row.CompletedAt()
		items = append(items, api.Item{SessionID: row.ID, Title: row.Title, Status: row.Status,
			StartedAt: formatTimeUTC(row.CreatedAt), FinishedApprox: formatTimeUTC(done),
			Unread: row.Unread, BeforeBaseline: !row.Unread && !done.IsZero() && !done.After(enabledAt)})
	}
	return api.Page{
		Items: items, Page: page, PageSize: pageSize, Total: result.Total,
		AllCount: result.AllCount, UnreadCount: result.UnreadCount, ReadCount: result.AllCount - result.UnreadCount,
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
	var after *time.Time
	if sessionID == "" {
		after = &enabledAt
	}
	return s.store.MarkRead(username, s.source.TerminalSessions(username, sessionID), after)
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
