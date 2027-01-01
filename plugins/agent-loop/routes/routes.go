// Package routes owns the agent-loop HTTP endpoints.
package routes

import (
	"github.com/gin-gonic/gin"
)

type Groups interface {
	SessionAPI() *gin.RouterGroup
	EmbeddedSession() *gin.RouterGroup
}

type PreviewHandlers interface {
	CreatePreviewIssue(*gin.Context)
	DeletePreviewIssue(*gin.Context)
	GetSessionPreview(*gin.Context)
	DeleteSessionPreview(*gin.Context)
	GetThumbnail(*gin.Context)
	RefreshThumbnail(*gin.Context)
	ClearThumbnail(*gin.Context)
	ListPreviewIssues(*gin.Context)
}

type TurnHandlers interface {
	DecideConversationReview(*gin.Context)
	CancelConversationTurn(*gin.Context)
	ConversationReceipt(*gin.Context)
	RemoveConversationQueued(*gin.Context)
	ReorderConversationQueue(*gin.Context)
	StartConversationTurn(*gin.Context)
	SteerConversationQueued(*gin.Context)
}

type SessionHandlers interface {
	CloseConversation(*gin.Context)
	ConversationChat(*gin.Context)
	RestartConversation(*gin.Context)
	SetConversationModel(*gin.Context)
}

type Handlers interface {
	PreviewHandlers
	TurnHandlers
	SessionHandlers
}

func Mount(g Groups, h Handlers) {
	session := g.SessionAPI()
	session.POST("/close", h.CloseConversation)
	session.POST("/restart", h.RestartConversation)
	session.GET("/preview", h.GetSessionPreview)
	session.DELETE("/preview", h.DeleteSessionPreview)
	session.GET("/preview/thumbnail", h.GetThumbnail)
	session.POST("/preview/thumbnail/refresh", h.RefreshThumbnail)
	session.DELETE("/preview/thumbnail", h.ClearThumbnail)
	session.GET("/preview-issues", h.ListPreviewIssues)
	session.POST("/preview-issues", h.CreatePreviewIssue)
	session.DELETE("/preview-issues/:issueId", h.DeletePreviewIssue)
	session.POST("/model", h.SetConversationModel)
	session.GET("/receipts/:clientMessageId", h.ConversationReceipt)
	session.POST("/turns", h.StartConversationTurn)
	session.POST("/turns/cancel", h.CancelConversationTurn)
	session.POST("/queue/review", h.DecideConversationReview)
	session.PUT("/queue", h.ReorderConversationQueue)
	session.DELETE("/queue/:turnId", h.RemoveConversationQueued)
	session.POST("/queue/:turnId/steer", h.SteerConversationQueued)
	session.GET("/chat", h.ConversationChat)
	if embed := g.EmbeddedSession(); embed != nil {
		embed.POST("/model", h.SetConversationModel)
		embed.POST("/queue/review", h.DecideConversationReview)
		embed.PUT("/queue", h.ReorderConversationQueue)
		embed.DELETE("/queue/:turnId", h.RemoveConversationQueued)
		embed.POST("/queue/:turnId/steer", h.SteerConversationQueued)
		embed.POST("/turns", h.StartConversationTurn)
		embed.POST("/turns/cancel", h.CancelConversationTurn)
	}
}
