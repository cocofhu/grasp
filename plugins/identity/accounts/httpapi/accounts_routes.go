package httpapi

import "github.com/gin-gonic/gin"

type SessionHandlers interface {
	ChangePasswordHandler(*gin.Context)
	LoginHandler(*gin.Context)
	LogoutHandler(*gin.Context)
	MeHandler(*gin.Context)
	ResetPasswordHandler(*gin.Context)
	SetupHandler(*gin.Context)
	SetupStatusHandler(*gin.Context)
}

type AdminHandlers interface {
	CreateAccountHandler(*gin.Context)
	ListAccountsHandler(*gin.Context)
	UpdateAccountHandler(*gin.Context)
}

type AccountRoutes interface {
	SessionHandlers
	AdminHandlers
}

func RegisterAccounts(api *gin.RouterGroup, auth AccountRoutes) {
	if auth != nil {
		api.POST("/auth/login", auth.LoginHandler)
		api.POST("/auth/logout", auth.LogoutHandler)
		api.GET("/auth/me", auth.MeHandler)
		api.GET("/auth/setup", auth.SetupStatusHandler)
		api.POST("/auth/setup", auth.SetupHandler)
		api.PUT("/auth/password", auth.ChangePasswordHandler)

		accounts := api.Group("/admin/accounts")
		accounts.GET("", auth.ListAccountsHandler)
		accounts.POST("", auth.CreateAccountHandler)
		accounts.PATCH("/:username", auth.UpdateAccountHandler)
		accounts.PUT("/:username/password", auth.ResetPasswordHandler)
	}
}
