package notification_test

import (
	"testing"
	"time"

	"github.com/cocofhu/grasp/internal/database"
	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/notification"
	"github.com/cocofhu/grasp/internal/notification/api"
	"github.com/cocofhu/grasp/internal/notification/notificationtest"
	"github.com/cocofhu/grasp/internal/run"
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
				Service: notification.New(db, run.New(db)),
				Publish: func(item api.Item) error {
					startedAt, err := time.Parse(time.RFC3339Nano, item.StartedAt)
					if err != nil {
						return err
					}
					finishedAt, err := time.Parse(time.RFC3339Nano, item.FinishedApprox)
					if err != nil {
						return err
					}
					return db.Create(&models.Run{
						ID: item.RunID, Status: models.RunStatus(item.Status),
						Title: item.Title, WorkflowName: item.WorkflowName,
						StartedAt: startedAt, DurationSec: int(finishedAt.Sub(startedAt) / time.Second),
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
					fake.Publish(item)
					return nil
				},
			}
		})
	})
}
