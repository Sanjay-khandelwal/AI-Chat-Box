package middleware

import (
	"context"
	"errors"
	"log/slog"
	"net/http"

	"github.com/gin-gonic/gin"

	"ai-chat-box/internal/application/auth"
	authdomain "ai-chat-box/internal/domain/auth"
)

const (
	SessionCookieName      = "ai_chat_session"
	AuthenticatedUserIDKey = "authenticatedUserID"
)

type Authenticator interface {
	CurrentUser(context.Context, string) (auth.Profile, error)
}

func RequireAuthentication(service Authenticator, logger *slog.Logger) gin.HandlerFunc {
	return func(c *gin.Context) {
		token, err := c.Cookie(SessionCookieName)
		if err != nil {
			unauthorized(c)
			return
		}
		user, err := service.CurrentUser(c.Request.Context(), token)
		if errors.Is(err, authdomain.ErrInvalidSession) {
			unauthorized(c)
			return
		}
		if err != nil {
			logger.Error("authenticate request", "error", err)
			c.AbortWithStatusJSON(http.StatusInternalServerError, gin.H{"error": "could not validate the session"})
			return
		}
		c.Set(AuthenticatedUserIDKey, user.ID)
		c.Next()
	}
}

func AuthenticatedUserID(c *gin.Context) (string, bool) {
	value, exists := c.Get(AuthenticatedUserIDKey)
	if !exists {
		return "", false
	}
	userID, ok := value.(string)
	return userID, ok && userID != ""
}

func unauthorized(c *gin.Context) {
	c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{"error": "authentication required"})
}
