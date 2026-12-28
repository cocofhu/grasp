package serverschema_test

import (
	"testing"

	"github.com/cocofhu/grasp/cmd/grasp/serverschema"
	"github.com/cocofhu/grasp/internal/databasetest"
	notificationschema "github.com/cocofhu/grasp/plugins/conversation/notification/schema"
	previewschema "github.com/cocofhu/grasp/plugins/preview/schema"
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

func TestPreviewTableRegistration(t *testing.T) {
	for name, models := range map[string][]any{
		"product":    serverschema.Tables(),
		"repository": databasetest.Tables(),
	} {
		var ports, issues int
		for _, model := range models {
			switch model.(type) {
			case *previewschema.SessionPreviewPort:
				ports++
			case *previewschema.PreviewIssue:
				issues++
			}
		}
		if ports != 1 || issues != 1 {
			t.Errorf("%s: registered SessionPreviewPort %d times and PreviewIssue %d times", name, ports, issues)
		}
	}
}
