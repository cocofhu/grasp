package services

import (
	"github.com/cocofhu/grasp/internal/history"
	"gorm.io/gorm"
)

type ConversationHistoryService = history.Service
type ConversationScopeSource = history.ScopeSource

func NewConversationHistoryService(db *gorm.DB, binding ConversationScopeSource) *ConversationHistoryService {
	return history.New(db, binding)
}
