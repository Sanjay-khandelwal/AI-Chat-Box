package httpapi

import (
	"errors"
	"log/slog"
	"net/http"
	"time"

	"github.com/gin-gonic/gin"

	"ai-chat-box/internal/application/auth"
	authdomain "ai-chat-box/internal/domain/auth"
	"ai-chat-box/internal/transport/httpapi/middleware"
)

const (
	sessionMaxAge    = int((7 * 24 * time.Hour) / time.Second)
	maxAuthBodyBytes = 16 << 10
)

type AuthHandler struct {
	service      auth.Service
	logger       *slog.Logger
	secureCookie bool
}

type authRequest struct {
	Email    string `json:"email"`
	Password string `json:"password"`
}

type authUserResponse struct {
	ID        string `json:"id"`
	Email     string `json:"email"`
	CreatedAt string `json:"createdAt"`
}

type authResponse struct {
	User authUserResponse `json:"user"`
}

func NewAuthHandler(service auth.Service, logger *slog.Logger, secureCookie bool) *AuthHandler {
	return &AuthHandler{
		service:      service,
		logger:       logger,
		secureCookie: secureCookie,
	}
}

func (handler *AuthHandler) Register(c *gin.Context) {
	request, err := bindAuthRequest(c)
	if err != nil {
		writeError(c, http.StatusBadRequest, "provide a valid email and a password of 8 to 72 bytes")
		return
	}
	user, token, err := handler.service.Register(c.Request.Context(), request.Email, request.Password)
	if err != nil {
		handler.writeAuthError(c, "register user", err, true)
		return
	}
	handler.setSessionCookie(c, token)
	c.JSON(http.StatusCreated, authResponse{User: authUser(user)})
}

func (handler *AuthHandler) Login(c *gin.Context) {
	request, err := bindAuthRequest(c)
	if err != nil {
		writeError(c, http.StatusBadRequest, "provide a valid email and password")
		return
	}
	user, token, err := handler.service.Login(c.Request.Context(), request.Email, request.Password)
	if err != nil {
		handler.writeAuthError(c, "login user", err, false)
		return
	}
	handler.setSessionCookie(c, token)
	c.JSON(http.StatusOK, authResponse{User: authUser(user)})
}

func (handler *AuthHandler) CurrentUser(c *gin.Context) {
	token, err := sessionToken(c)
	if err != nil {
		writeError(c, http.StatusUnauthorized, "authentication required")
		return
	}
	user, err := handler.service.CurrentUser(c.Request.Context(), token)
	if err != nil {
		if errors.Is(err, authdomain.ErrInvalidSession) {
			writeError(c, http.StatusUnauthorized, "authentication required")
			return
		}
		handler.logger.Error("load authenticated user", "error", err)
		writeError(c, http.StatusInternalServerError, "could not load the current user")
		return
	}
	c.JSON(http.StatusOK, authResponse{User: authUser(user)})
}

func (handler *AuthHandler) Logout(c *gin.Context) {
	token, _ := sessionToken(c)
	if err := handler.service.Logout(c.Request.Context(), token); err != nil {
		handler.logger.Error("logout user", "error", err)
		handler.clearSessionCookie(c)
		writeError(c, http.StatusInternalServerError, "could not end the session")
		return
	}
	handler.clearSessionCookie(c)
	c.Status(http.StatusNoContent)
}

func bindAuthRequest(c *gin.Context) (authRequest, error) {
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, maxAuthBodyBytes)
	var request authRequest
	if err := c.ShouldBindJSON(&request); err != nil {
		return authRequest{}, err
	}
	return request, nil
}

func sessionToken(c *gin.Context) (string, error) {
	cookie, err := c.Request.Cookie(middleware.SessionCookieName)
	if err != nil {
		return "", err
	}
	return cookie.Value, nil
}

func (handler *AuthHandler) setSessionCookie(c *gin.Context, token string) {
	http.SetCookie(c.Writer, &http.Cookie{
		Name:     middleware.SessionCookieName,
		Value:    token,
		Path:     "/",
		MaxAge:   sessionMaxAge,
		HttpOnly: true,
		Secure:   handler.secureCookie,
		SameSite: http.SameSiteLaxMode,
	})
}

func (handler *AuthHandler) clearSessionCookie(c *gin.Context) {
	http.SetCookie(c.Writer, &http.Cookie{
		Name:     middleware.SessionCookieName,
		Value:    "",
		Path:     "/",
		MaxAge:   -1,
		HttpOnly: true,
		Secure:   handler.secureCookie,
		SameSite: http.SameSiteLaxMode,
	})
}

func (handler *AuthHandler) writeAuthError(c *gin.Context, operation string, err error, registration bool) {
	switch {
	case errors.Is(err, authdomain.ErrEmailTaken):
		writeError(c, http.StatusConflict, "an account with this email already exists")
	case errors.Is(err, authdomain.ErrInvalidInput):
		writeError(c, http.StatusBadRequest, "provide a valid email and a password of 8 to 72 bytes")
	case errors.Is(err, authdomain.ErrInvalidCredentials):
		writeError(c, http.StatusUnauthorized, "email or password is incorrect")
	default:
		handler.logger.Error(operation, "error", err)
		message := "could not complete the authentication request"
		if registration {
			message = "could not create the account"
		}
		writeError(c, http.StatusInternalServerError, message)
	}
}

func authUser(user auth.Profile) authUserResponse {
	return authUserResponse{
		ID:        user.ID,
		Email:     user.Email,
		CreatedAt: formatTime(user.CreatedAt),
	}
}
