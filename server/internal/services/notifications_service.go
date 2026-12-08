package services

import (
	"github.com/cocofhu/grasp/internal/notification"
	"github.com/cocofhu/grasp/internal/notification/api"

	"gorm.io/gorm"
)

// NotificationService adapts the existing service composition to the notification module.
type NotificationService struct{ *notification.Service }

type NotificationItemDTO = api.Item

var (
	ErrNotificationUsernameRequired = api.ErrUsernameRequired
	ErrNotificationRunIDRequired    = api.ErrRunIDRequired
)

func NewNotificationService(db *gorm.DB, runs *RunService) *NotificationService {
	if runs == nil {
		runs = NewRunService(db)
	}
	return &NotificationService{Service: notification.New(db, runs)}
}
