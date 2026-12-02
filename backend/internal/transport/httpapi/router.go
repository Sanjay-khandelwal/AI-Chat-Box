package httpapi

import (
	"log/slog"
	"net/http"

	"github.com/gin-gonic/gin"

	"ai-chat-box/internal/transport/httpapi/middleware"
)

func NewRouter(
	authHandler *AuthHandler,
	authenticator middleware.Authenticator,
	chatHandler *ChatHandler,
	conversationHandler *ConversationHandler,
	usageHandler *UsageHandler,
	settingsHandler *SettingsHandler,
	allowedOrigins []string,
	logger *slog.Logger,
) *gin.Engine {
	router := gin.Default()
	router.Use(middleware.CORS(allowedOrigins))
	router.GET("/healthz", func(c *gin.Context) {
		c.String(http.StatusOK, "ok\n")
	})
	router.POST("/auth/register", authHandler.Register)
	router.POST("/auth/login", authHandler.Login)
	router.POST("/auth/logout", authHandler.Logout)
	router.GET("/auth/me", authHandler.CurrentUser)

	authenticated := router.Group("")
	authenticated.Use(middleware.RequireAuthentication(authenticator, logger))
	authenticated.POST("/chat", chatHandler.Handle)
	authenticated.POST("/chat/stream", chatHandler.Stream)
	authenticated.GET("/conversations", conversationHandler.List)
	authenticated.POST("/conversations", conversationHandler.Create)
	authenticated.GET("/conversations/:conversationID", conversationHandler.Get)
	authenticated.DELETE("/conversations/:conversationID", conversationHandler.Delete)
	authenticated.POST("/conversations/:conversationID/messages/stream", conversationHandler.StreamMessage)
	authenticated.GET("/usage", usageHandler.Summary)
	authenticated.GET("/settings/system-prompt", settingsHandler.GetSystemPrompt)
	authenticated.PUT("/settings/system-prompt", settingsHandler.UpdateSystemPrompt)
	return router
}
