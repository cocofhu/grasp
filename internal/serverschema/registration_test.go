package serverschema_test

import (
	"testing"

	notificationschema "github.com/cocofhu/grasp/plugins/conversation/notification/schema"
	"github.com/cocofhu/grasp/internal/serverschema"
)

func TestNotificationRegistration(t *testing.T) {
	ms := serverschema.Tables()
	if len(ms) < 10 {
		t.Fatalf("registered tables=%d", len(ms))
	}
	foundNotifRead := false
	foundNotifBaseline := false
	for _, m := range ms {
		if _, ok := m.(*notificationschema.NotificationRead); ok {
			foundNotifRead = true
		}
		if _, ok := m.(*notificationschema.NotificationBaseline); ok {
			foundNotifBaseline = true
		}
	}
	if !foundNotifRead {
		t.Fatal("registered tables missing NotificationRead")
	}
	if !foundNotifBaseline {
		t.Fatal("registered tables missing NotificationBaseline")
	}
}
