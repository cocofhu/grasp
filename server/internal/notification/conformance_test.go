package notification_test

import (
	"testing"
	"time"

	"github.com/cocofhu/grasp/internal/database"
	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/notification"
	"github.com/cocofhu/grasp/internal/notification/api"
	"github.com/cocofhu/grasp/internal/notification/notificationtest"
	solo "github.com/cocofhu/grasp/internal/solo/api/storage"
)

func TestNotificationServiceContract(t *testing.T) {
	t.Run("sqlite", func(t *testing.T) {
		notificationtest.RunContract(t, func(t *testing.T) notificationtest.Fixture {
			db := setupNotificationDB(t)
			t.Cleanup(func() {
				if err := database.Close(db); err != nil {
					t.Error(err)
				}
			})
			return notificationtest.Fixture{
				Service: notification.New(db, solo.NewRecords(db)),
				Publish: func(item api.Item) error {
					startedAt, err := time.Parse(time.RFC3339Nano, item.StartedAt)
					if err != nil {
						return err
					}
					finishedAt, err := time.Parse(time.RFC3339Nano, item.FinishedApprox)
					if err != nil {
						return err
					}
					return db.Create(&models.SoloSession{UserID: "alice",
						ID: item.SessionID, Status: models.SoloStatus(item.Status),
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
