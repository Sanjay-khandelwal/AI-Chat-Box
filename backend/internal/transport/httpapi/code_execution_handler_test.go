package httpapi

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"

	application "ai-chat-box/internal/application/codeexecution"
	domain "ai-chat-box/internal/domain/codeexecution"
	"ai-chat-box/internal/transport/httpapi/middleware"
)

type recordingCodeExecutionService struct {
	request domain.Request
}

func (service *recordingCodeExecutionService) Execute(
	_ context.Context,
	request domain.Request,
) (domain.Result, error) {
	service.request = request
	exitCode := 0
	return domain.Result{
		ExecutionID: "test-execution",
		Language:    request.Language,
		Status:      domain.Completed,
		ExitCode:    &exitCode,
	}, nil
}

var _ application.Service = (*recordingCodeExecutionService)(nil)

func TestCodeExecutionUsesAuthenticatedAccountID(t *testing.T) {
	gin.SetMode(gin.TestMode)
	service := &recordingCodeExecutionService{}
	handler := NewCodeExecutionHandler(service, 1024, nil)
	router := gin.New()
	router.POST("/executions", func(c *gin.Context) {
		c.Set(middleware.AuthenticatedUserIDKey, "trusted-account")
		handler.Execute(c)
	})
	request := httptest.NewRequest(
		http.MethodPost,
		"/executions",
		strings.NewReader(`{"accountId":"spoofed-account","language":"python","source":"print('ok')"}`),
	)
	request.Header.Set("Content-Type", "application/json")
	response := httptest.NewRecorder()

	router.ServeHTTP(response, request)

	if response.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d; body = %s", response.Code, http.StatusOK, response.Body.String())
	}
	if service.request.AccountID != "trusted-account" {
		t.Fatalf("execution account ID = %q, want trusted authenticated ID", service.request.AccountID)
	}
}
