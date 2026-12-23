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
	audioHandler *AudioHandler,
	conversationHandler *ConversationHandler,
	usageHandler *UsageHandler,
	settingsHandler *SettingsHandler,
	postgresMCPSettingsHandler *PostgresMCPSettingsHandler,
	postgresMCPResolverHandler *PostgresMCPResolverHandler,
	googleSheetsHandler *GoogleSheetsHandler,
	mcpAccessHandler *MCPAccessHandler,
	imageHandler *ImageHandler,
	codeExecutionHandler *CodeExecutionHandler,
	allowedOrigins []string,
	logger *slog.Logger,
	handlers ...any,
) *gin.Engine {
	router := gin.Default()
	router.Use(middleware.CORS(allowedOrigins))
	router.GET("/healthz", func(c *gin.Context) {
		c.String(http.StatusOK, "ok\n")
	})
	if imageHandler != nil {
		router.GET("/images/:imageID", imageHandler.Serve)
	}
	var voiceHandler *VoiceHandler
	var documentHandler *DocumentHandler
	for _, handler := range handlers {
		switch typed := handler.(type) {
		case *VoiceHandler:
			voiceHandler = typed
		case *DocumentHandler:
			documentHandler = typed
		}
	}
	router.POST("/auth/register", authHandler.Register)
	router.POST("/auth/login", authHandler.Login)
	router.POST("/auth/logout", authHandler.Logout)
	router.GET("/auth/me", authHandler.CurrentUser)
	router.POST("/internal/mcp/resolve", postgresMCPResolverHandler.Resolve)
	router.POST("/internal/postgres-mcp/resolve", postgresMCPResolverHandler.Resolve)

	authenticated := router.Group("")
	authenticated.Use(middleware.RequireAuthentication(authenticator, logger))
	if documentHandler != nil {
		authenticated.GET("/documents/:documentID", documentHandler.Serve)
	}
	authenticated.POST("/chat", chatHandler.Handle)
	authenticated.POST("/chat/stream", chatHandler.Stream)
	authenticated.POST("/audio/transcriptions", audioHandler.Transcribe)
	if voiceHandler != nil {
		authenticated.GET("/voice/ws", voiceHandler.WebSocket)
		authenticated.GET("/voice/options", voiceHandler.Options)
		authenticated.POST("/voice/preview", voiceHandler.Preview)
		authenticated.POST("/voice/synthesize", voiceHandler.Synthesize)
	}
	authenticated.GET("/conversations", conversationHandler.List)
	authenticated.POST("/conversations", conversationHandler.Create)
	authenticated.GET("/conversations/:conversationID", conversationHandler.Get)
	authenticated.DELETE("/conversations/:conversationID", conversationHandler.Delete)
	authenticated.POST("/conversations/:conversationID/messages/stream", conversationHandler.StreamMessage)
	authenticated.POST("/executions", codeExecutionHandler.Execute)
	authenticated.GET("/usage", usageHandler.Summary)
	authenticated.GET("/settings/system-prompt", settingsHandler.GetSystemPrompt)
	authenticated.PUT("/settings/system-prompt", settingsHandler.UpdateSystemPrompt)
	authenticated.GET("/settings/postgres-connection", postgresMCPSettingsHandler.Get)
	authenticated.PUT("/settings/postgres-connection", postgresMCPSettingsHandler.Save)
	authenticated.POST("/settings/postgres-connection/token", postgresMCPSettingsHandler.RotateToken)
	authenticated.DELETE("/settings/postgres-connection", postgresMCPSettingsHandler.Delete)
	authenticated.GET("/settings/google-sheets", googleSheetsHandler.Get)
	authenticated.POST("/settings/google-sheets", googleSheetsHandler.Connect)
	authenticated.GET("/settings/google-sheets/spreadsheets", googleSheetsHandler.ListSpreadsheets)
	authenticated.PUT("/settings/google-sheets/spreadsheet", googleSheetsHandler.SelectSpreadsheet)
	authenticated.DELETE("/settings/google-sheets", googleSheetsHandler.Delete)
	authenticated.GET("/settings/mcp-access", mcpAccessHandler.Get)
	authenticated.POST("/settings/mcp-access/token", mcpAccessHandler.RotateToken)
	authenticated.DELETE("/settings/mcp-access/token", mcpAccessHandler.Delete)
	return router
}
