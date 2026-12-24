package httpapi

import (
	"errors"
	"net"
	"os"
	"sync/atomic"
	"testing"
	"time"

	"gorm.io/gorm"

	"github.com/cocofhu/grasp/plugins/identity/accounts/internal/store"
)

func TestConnectionClosesWhenSessionIsRevoked(t *testing.T) {
	ports, db := freshHTTPPorts(t)
	code, err := ports.Installation.IssueSetupCode(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	sess, err := ports.Installation.Setup(t.Context(), code, "owner", "long setup password")
	if err != nil {
		t.Fatal(err)
	}
	server, client := net.Pipe()
	defer func() { _ = server.Close(); _ = client.Close() }()
	transport := NewHTTP(ports)
	writer := sessionWriter{sessions: ports.Sessions, sessionID: sess.ID, expiresAt: sess.ExpiresAt, tickers: &transport.tickers}
	var unavailable atomic.Bool
	unavailable.Store(true)
	checked := make(chan struct{}, 1)
	if err := db.Callback().Query().Before("gorm:query").Register("test:transient-outage", func(tx *gorm.DB) {
		if unavailable.Load() {
			_ = tx.AddError(errors.New("temporary database outage"))
			select {
			case checked <- struct{}{}:
			default:
			}
		}
	}); err != nil {
		t.Fatal(err)
	}
	go writer.checkSession(t.Context(), server, 15*time.Millisecond)
	select {
	case <-checked:
	case <-time.After(time.Second):
		t.Fatal("the connection did not recheck the session")
	}
	if err := client.SetReadDeadline(time.Now().Add(50 * time.Millisecond)); err != nil {
		t.Fatal(err)
	}
	var b [1]byte
	if _, err := client.Read(b[:]); !errors.Is(err, os.ErrDeadlineExceeded) {
		t.Fatalf("a transient database error disconnected the session: %v", err)
	}
	unavailable.Store(false)
	if err := db.Delete(&store.Session{ID: sess.ID}).Error; err != nil {
		t.Fatal(err)
	}
	if err := client.SetReadDeadline(time.Now().Add(time.Second)); err != nil {
		t.Fatal(err)
	}
	if _, err := client.Read(b[:]); err == nil {
		t.Fatal("connection stayed open")
	} else if nerr, ok := err.(net.Error); ok && nerr.Timeout() {
		t.Fatal("connection was not closed by session revalidation")
	}
}
