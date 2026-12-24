package store

import (
	"context"
	"database/sql"
	"fmt"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	config "github.com/cocofhu/grasp/plugins/storage/settings"
	"github.com/cocofhu/grasp/plugins/storage/sqlutil"
)

// Completion retains the original timestamp columns so SQLite can decode
// their declared datetime types even when the sort key is an expression.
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

// SQLite stores Go timestamps with their original UTC offset. Convert only
// the whole seconds and append the original fractional part. SQLite's date
// functions alone would discard sub-millisecond differences between runs.
// Column names here are fixed by the store, never taken from a request.
func timeKey(db *gorm.DB, column string) string {
	if db.Name() != sqlutil.SQLiteDialect {
		return column
	}
	return fmt.Sprintf(`(CASE WHEN substr(%[1]s, -6, 1) IN ('+', '-')
		THEN datetime(substr(%[1]s, 1, 19) || substr(%[1]s, -6)) || substr(%[1]s, 20, length(%[1]s) - 25)
		ELSE %[1]s END)`, column)
}

func baselineKey(db *gorm.DB, at time.Time) any {
	if db.Name() == sqlutil.SQLiteDialect {
		return at.UTC().Format("2006-01-02 15:04:05.999999999")
	}
	return at
}

func unreadPredicate(db *gorm.DB) string {
	finished := timeKey(db, "inbox.finished_at")
	return "((marker.restarts IS NOT NULL AND inbox.restarts > marker.restarts) OR (" + finished + " > ? AND (marker.read_at IS NULL OR (inbox.restarts = marker.restarts AND " + timeKey(db, "marker.read_at") + " < " + finished + "))))"
}

// Page uses one read snapshot for the full counts and the selected slice.
// Only the requested page crosses the database boundary.
func (s Store) Page(username string, source clause.Expression, baseline time.Time, unread *bool, page, size int) (Page, error) {
	var result Page
	err := s.db.For(context.Background()).Transaction(func(tx *gorm.DB) error {
		var counts struct{ AllCount, UnreadCount int64 }
		isUnread := unreadPredicate(tx)
		cutoff := baselineKey(tx, baseline)
		totals := "SELECT COUNT(*) AS all_count, COUNT(CASE WHEN " + isUnread + " THEN 1 END) AS unread_count" + inboxFrom
		if err := tx.Raw(totals, cutoff, source, username).Scan(&counts).Error; err != nil {
			return err
		}
		result.AllCount, result.UnreadCount = counts.AllCount, counts.UnreadCount
		result.Total = counts.AllCount
		query := "SELECT inbox.id, inbox.title, inbox.status, inbox.created_at, inbox.updated_at, inbox.closed_at, CASE WHEN " + isUnread + " THEN 1 ELSE 0 END AS unread" + inboxFrom
		args := []any{cutoff, source, username}
		if unread != nil {
			if *unread {
				query += " WHERE " + isUnread
				result.Total = counts.UnreadCount
			} else {
				query += " WHERE NOT " + isUnread
				result.Total = counts.AllCount - counts.UnreadCount
			}
			args = append(args, cutoff)
		}
		if result.Total == 0 || int64(page-1) > (result.Total-1)/int64(size) {
			return nil
		}
		offset := int64(page-1) * int64(size)
		query += " ORDER BY " + timeKey(tx, "inbox.finished_at") + " DESC, inbox.id DESC LIMIT ? OFFSET ?"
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
		query += inboxFrom + " WHERE " + unreadPredicate(db)
		args = append(args, username, baselineKey(db, *after))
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
			(notification_reads.read_at IS NULL OR ` + timeKey(db, "notification_reads.read_at") + " < " + timeKey(db, "excluded.read_at") + "))"
	}
	return db.Exec(query, args...).Error
}
