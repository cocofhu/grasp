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
	ListPreviewIssues(*gin.Context)
}

type TurnHandlers interface {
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
	ConversationEmbedModelCatalog(*gin.Context)
	RestartConversation(*gin.Context)
	SetConversationModel(*gin.Context)
}

type Handlers interface {
	PreviewHandlers
	TurnHandlers
	SessionHandlers
}

func Mount(g Groups, h Handlers) {
	session, conversationEmbed := g.SessionAPI(), g.EmbeddedSession()
	session.POST("/close", h.CloseConversation)
	session.POST("/restart", h.RestartConversation)
	session.GET("/preview", h.GetSessionPreview)
	session.GET("/preview-issues", h.ListPreviewIssues)
	session.POST("/preview-issues", h.CreatePreviewIssue)
	session.DELETE("/preview-issues/:issueId", h.DeletePreviewIssue)
	session.POST("/model", h.SetConversationModel)
	session.GET("/receipts/:clientMessageId", h.ConversationReceipt)
	session.POST("/turns", h.StartConversationTurn)
	session.POST("/turns/cancel", h.CancelConversationTurn)
	session.PUT("/queue", h.ReorderConversationQueue)
	session.DELETE("/queue/:turnId", h.RemoveConversationQueued)
	session.POST("/queue/:turnId/steer", h.SteerConversationQueued)
	session.GET("/chat", h.ConversationChat)
	conversationEmbed.GET("/model-catalog", h.ConversationEmbedModelCatalog)
	conversationEmbed.POST("/model", h.SetConversationModel)
	conversationEmbed.PUT("/queue", h.ReorderConversationQueue)
	conversationEmbed.DELETE("/queue/:turnId", h.RemoveConversationQueued)
	conversationEmbed.POST("/queue/:turnId/steer", h.SteerConversationQueued)
	conversationEmbed.POST("/turns", h.StartConversationTurn)
	conversationEmbed.POST("/turns/cancel", h.CancelConversationTurn)
}
