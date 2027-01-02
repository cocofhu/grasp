package notification_test

import (
	"testing"
	"time"

	"github.com/cocofhu/grasp/plugins/conversation/notification"
	"github.com/cocofhu/grasp/plugins/conversation/notification/api"
	"github.com/cocofhu/grasp/plugins/conversation/notification/notificationtest"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/sessionstate"
	conversation "github.com/cocofhu/grasp/plugins/conversation/records/api/storage"
	conversationschema "github.com/cocofhu/grasp/plugins/conversation/records/schema"
	"github.com/cocofhu/grasp/plugins/storage/database"
)

func TestNotificationServiceContract(t *testing.T) {
	t.Run("postgres", func(t *testing.T) {
		notificationtest.RunContract(t, func(t *testing.T) notificationtest.Fixture {
			db := setupNotificationDB(t)
			t.Cleanup(func() {
				if err := database.Close(db); err != nil {
					t.Error(err)
				}
			})
			return notificationtest.Fixture{
				Service: notification.New(db, conversation.NewRecords(db)),
				Publish: func(item api.Item) error {
					startedAt, err := time.Parse(time.RFC3339Nano, item.StartedAt)
					if err != nil {
						return err
					}
					finishedAt, err := time.Parse(time.RFC3339Nano, item.FinishedApprox)
					if err != nil {
						return err
					}
					return db.Create(&conversationschema.Conversation{UserID: "alice",
						ID: item.SessionID, Status: sessionstate.Status(item.Status),
						Title:     item.Title,
						CreatedAt: startedAt, UpdatedAt: finishedAt,
					}).Error
				},
			}
		})
	})
	t.Run("memory", func(t *testing.T) {
		notificationtest.RunContract(t, func(_ *testing.T) notificationtest.Fixture {
			fake := notificationtest.NewFake()
			return notificationtest.Fixture{
				Service: fake,
				Publish: func(item api.Item) error {
					fake.Publish("alice", item)
					return nil
				},
			}
		})
	})
}
