// Package notificationtest provides a memory implementation and shared notification contracts.
package notificationtest

import (
	"cmp"
	"maps"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/cocofhu/grasp/plugins/conversation/notification/api"
)

const (
	unreadFilter = "unread"
	readFilter   = "read"
)

type entry struct {
	owner      string
	item       api.Item
	finishedAt time.Time
}

type reader struct {
	enabledAt time.Time
	marked    map[string]bool
}

// Fake serves projected chat notifications and tracks each reader's state in memory.
type Fake struct {
	mu      sync.Mutex
	items   map[string]entry
	readers map[string]*reader
}

var _ api.Service = (*Fake)(nil)

func NewFake() *Fake {
	return &Fake{items: make(map[string]entry), readers: make(map[string]*reader)}
}

// Publish makes a projected chat visible to the inbox.
func (f *Fake) Publish(user string, item api.Item) {
	f.mu.Lock()
	defer f.mu.Unlock()

	finishedAt, err := time.Parse(time.RFC3339Nano, item.FinishedApprox)
	if err != nil {
		finishedAt, _ = time.Parse(time.RFC3339Nano, item.StartedAt)
	}
	f.items[item.SessionID] = entry{user, item, finishedAt}
}

func (f *Fake) ListPage(username, filter string, page, pageSize int) (api.Page, error) {
	username = strings.TrimSpace(username)
	if username == "" {
		return api.Page{}, api.ErrUsernameRequired
	}
	page = max(page, 1)
	if pageSize < 1 {
		pageSize = api.DefaultPageSize
	}

	f.mu.Lock()
	defer f.mu.Unlock()

	history := f.reader(username)
	sessions := slices.DeleteFunc(slices.Collect(maps.Values(f.items)), func(e entry) bool { return e.owner != username })
	slices.SortFunc(sessions, func(left, right entry) int {
		if order := cmp.Compare(right.finishedAt.UnixMilli(), left.finishedAt.UnixMilli()); order != 0 {
			return order
		}
		return cmp.Compare(right.item.SessionID, left.item.SessionID)
	})

	filter = strings.ToLower(strings.TrimSpace(filter))
	result := api.Page{Page: page, PageSize: pageSize, AllCount: int64(len(sessions)), Items: []api.Item{}}
	matches := make([]api.Item, 0, len(sessions))
	for _, session := range sessions {
		item := history.item(session)
		if item.Unread {
			result.UnreadCount++
		}
		if (filter == unreadFilter && !item.Unread) || (filter == readFilter && item.Unread) {
			continue
		}
		matches = append(matches, item)
	}
	result.ReadCount = result.AllCount - result.UnreadCount
	result.Total = int64(len(matches))
	if page-1 <= len(matches)/pageSize {
		start := (page - 1) * pageSize
		end := start + min(pageSize, len(matches)-start)
		result.Items = matches[start:end]
	}
	return result, nil
}

func (f *Fake) MarkRead(username, sessionID string) error {
	username = strings.TrimSpace(username)
	sessionID = strings.TrimSpace(sessionID)
	if username == "" {
		return api.ErrUsernameRequired
	}
	if sessionID == "" {
		return api.ErrSessionIDRequired
	}

	f.mu.Lock()
	defer f.mu.Unlock()
	if f.items[sessionID].owner == username {
		f.reader(username).marked[sessionID] = true
	}
	return nil
}

func (f *Fake) MarkAllRead(username string) error {
	username = strings.TrimSpace(username)
	if username == "" {
		return api.ErrUsernameRequired
	}

	f.mu.Lock()
	defer f.mu.Unlock()
	history := f.reader(username)
	for id, session := range f.items {
		if session.owner == username && history.item(session).Unread {
			history.marked[id] = true
		}
	}
	return nil
}

func (f *Fake) reader(username string) *reader {
	if f.readers[username] == nil {
		f.readers[username] = &reader{enabledAt: time.Now(), marked: make(map[string]bool)}
	}
	return f.readers[username]
}

func (r *reader) item(session entry) api.Item {
	item := session.item
	item.BeforeBaseline = !session.finishedAt.IsZero() && !session.finishedAt.After(r.enabledAt)
	item.Unread = session.finishedAt.After(r.enabledAt) && !r.marked[item.SessionID]
	return item
}
