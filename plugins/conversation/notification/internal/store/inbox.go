package store

import (
	"context"
	"database/sql"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	config "github.com/cocofhu/grasp/plugins/storage/settings"
)

type Completion struct {
	ID, Title, Status    string
	CreatedAt, UpdatedAt time.Time
	ClosedAt             *time.Time
	Unread               bool
}

func (c Completion) CompletedAt() time.Time {
	if c.ClosedAt != nil {
		return *c.ClosedAt
	}
	if !c.UpdatedAt.IsZero() {
		return c.UpdatedAt
	}
	return c.CreatedAt
}

type Page struct {
	Rows                         []Completion
	AllCount, UnreadCount, Total int64
}

const inboxFrom = " FROM ? AS inbox LEFT JOIN notification_reads AS marker ON marker.username = ? AND marker.session_id = inbox.id"

const unreadPredicate = `((marker.restarts IS NOT NULL AND inbox.restarts > marker.restarts) OR
    (inbox.finished_at > ? AND (marker.read_at IS NULL OR
    (inbox.restarts = marker.restarts AND marker.read_at < inbox.finished_at))))`

// Page uses one read snapshot for the full counts and the selected slice.
// Only the requested page crosses the database boundary.
func (s Store) Page(username string, source clause.Expression, baseline time.Time, unread *bool, page, size int) (Page, error) {
	var result Page
	err := s.db.For(context.Background()).Transaction(func(tx *gorm.DB) error {
		var counts struct{ AllCount, UnreadCount int64 }
		totals := "SELECT COUNT(*) AS all_count, COUNT(CASE WHEN " + unreadPredicate + " THEN 1 END) AS unread_count" + inboxFrom
		if err := tx.Raw(totals, baseline, source, username).Scan(&counts).Error; err != nil {
			return err
		}
		result.AllCount, result.UnreadCount = counts.AllCount, counts.UnreadCount
		result.Total = counts.AllCount
		query := "SELECT inbox.id, inbox.title, inbox.status, inbox.created_at, inbox.updated_at, inbox.closed_at, CASE WHEN " + unreadPredicate + " THEN 1 ELSE 0 END AS unread" + inboxFrom
		args := []any{baseline, source, username}
		if unread != nil {
			if *unread {
				query += " WHERE " + unreadPredicate
				result.Total = counts.UnreadCount
			} else {
				query += " WHERE NOT " + unreadPredicate
				result.Total = counts.AllCount - counts.UnreadCount
			}
			args = append(args, baseline)
		}
		if result.Total == 0 || int64(page-1) > (result.Total-1)/int64(size) {
			return nil
		}
		offset := int64(page-1) * int64(size)
		query += " ORDER BY inbox.finished_at DESC, inbox.id DESC LIMIT ? OFFSET ?"
		return tx.Raw(query, append(args, min(int64(size), result.Total-offset), offset)...).Scan(&result.Rows).Error
	}, &sql.TxOptions{Isolation: sql.LevelRepeatableRead, ReadOnly: true})
	return result, err
}

// MarkRead writes the observed completion in one statement. A delayed reader
// cannot advance the marker past that run or move a newer marker backwards.
func (s Store) MarkRead(username string, source clause.Expression, after *time.Time) error {
	db := s.db.For(context.Background())
	query := "INSERT INTO notification_reads (username,session_id,restarts,read_at) SELECT ?, inbox.id, inbox.restarts, inbox.finished_at"
	args := []any{username, source}
	if after != nil {
		query += inboxFrom + " WHERE " + unreadPredicate
		args = append(args, username, *after)
	} else {
		query += " FROM ? AS inbox WHERE inbox.finished_at IS NOT NULL"
	}
	if db.Name() == string(config.DatabaseDriverMySQL) {
		// MySQL assigns columns left-to-right. Compare the old run before
		// advancing it so a newer run may have an earlier finish time.
		query += ` ON DUPLICATE KEY UPDATE read_at = IF(
			notification_reads.restarts < inbox.restarts OR
			(notification_reads.restarts = inbox.restarts AND
			 (notification_reads.read_at IS NULL OR notification_reads.read_at < inbox.finished_at)),
			inbox.finished_at, notification_reads.read_at),
			restarts = GREATEST(notification_reads.restarts, inbox.restarts)`
	} else {
		query += ` ON CONFLICT (username,session_id) DO UPDATE SET restarts = excluded.restarts, read_at = excluded.read_at
			WHERE notification_reads.restarts < excluded.restarts OR
			(notification_reads.restarts = excluded.restarts AND
			(notification_reads.read_at IS NULL OR notification_reads.read_at < excluded.read_at))`
	}
	return db.Exec(query, args...).Error
}
