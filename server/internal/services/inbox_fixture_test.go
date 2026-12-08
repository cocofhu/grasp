package services

import (
	runmodule "github.com/cocofhu/grasp/internal/run"
	"gorm.io/gorm"
)

func newTestInbox(db *gorm.DB) *InboxService { return NewInboxService(db, runmodule.New(db)) }
