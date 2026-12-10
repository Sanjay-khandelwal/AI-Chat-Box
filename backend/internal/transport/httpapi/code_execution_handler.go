package httpapi

import (
	"errors"
	"log/slog"
	"net/http"

	"github.com/gin-gonic/gin"

	application "ai-chat-box/internal/application/codeexecution"
	domain "ai-chat-box/internal/domain/codeexecution"
	"ai-chat-box/internal/transport/httpapi/middleware"
)

type codeExecutionInput struct {
	Language domain.Language `json:"language"`
	Source   string          `json:"source"`
}

type CodeExecutionHandler struct {
	service        application.Service
	maxSourceBytes int
	logger         *slog.Logger
}

func NewCodeExecutionHandler(
	service application.Service,
	maxSourceBytes int,
	logger *slog.Logger,
) *CodeExecutionHandler {
	if logger == nil {
		logger = slog.Default()
	}
	return &CodeExecutionHandler{
		service:        service,
		maxSourceBytes: maxSourceBytes,
		logger:         logger,
	}
}

func (handler *CodeExecutionHandler) Execute(c *gin.Context) {
	c.Request.Body = http.MaxBytesReader(
		c.Writer,
		c.Request.Body,
		int64(handler.maxSourceBytes)+1024,
	)
	var input codeExecutionInput
	if err := c.ShouldBindJSON(&input); err != nil {
		if isMaxBytesError(err) {
			writeError(c, http.StatusRequestEntityTooLarge, "source code exceeds the configured limit")
			return
		}
		writeError(c, http.StatusBadRequest, "invalid execution request")
		return
	}
	accountID, ok := middleware.AuthenticatedUserID(c)
	if !ok {
		writeError(c, http.StatusUnauthorized, "authentication required")
		return
	}
	request := domain.Request{
		AccountID: accountID,
		Language:  input.Language,
		Source:    input.Source,
	}

	result, err := handler.service.Execute(c.Request.Context(), request)
	if err != nil {
		status, message := codeExecutionError(err)
		if status >= http.StatusInternalServerError {
			handler.logger.Error("forward code execution request", "error", err)
		}
		writeError(c, status, message)
		return
	}
	c.JSON(http.StatusOK, result)
}

func codeExecutionError(err error) (int, string) {
	switch {
	case errors.Is(err, application.ErrMissingAccountID):
		return http.StatusUnauthorized, "authentication required"
	case errors.Is(err, application.ErrEmptySource):
		return http.StatusBadRequest, err.Error()
	case errors.Is(err, application.ErrUnsupportedLanguage):
		return http.StatusBadRequest, err.Error()
	case errors.Is(err, application.ErrSourceTooLarge):
		return http.StatusRequestEntityTooLarge, err.Error()
	case errors.Is(err, application.ErrQueueFull):
		return http.StatusTooManyRequests, err.Error()
	case errors.Is(err, domain.ErrContainerCapacity):
		return http.StatusTooManyRequests, "execution container capacity is full; try again later"
	case errors.Is(err, domain.ErrServiceNotConfigured):
		return http.StatusServiceUnavailable,
			"code execution is not configured; set CODE_EXECUTION_API_TOKEN and start the code-execution service"
	case errors.Is(err, domain.ErrServiceUnavailable):
		return http.StatusServiceUnavailable, "code execution service is unavailable"
	default:
		return http.StatusServiceUnavailable, "code execution is temporarily unavailable"
	}
}
