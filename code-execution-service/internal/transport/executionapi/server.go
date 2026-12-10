package executionapi

import (
	"errors"
	"log/slog"
	"net/http"

	application "ai-chat-box-code-execution/internal/application/codeexecution"
)

type Handler struct {
	service        application.Service
	token          string
	maxSourceBytes int
	logger         *slog.Logger
}

func NewHandler(
	service application.Service,
	token string,
	maxSourceBytes int,
	logger *slog.Logger,
) (*Handler, error) {
	if service == nil || token == "" || maxSourceBytes < 1 {
		return nil, errors.New("code execution API requires a service, token, and source limit")
	}
	if logger == nil {
		logger = slog.Default()
	}
	return &Handler{
		service:        service,
		token:          token,
		maxSourceBytes: maxSourceBytes,
		logger:         logger,
	}, nil
}

func (handler *Handler) Routes() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/healthz", handler.health)
	mux.Handle("/executions", handler.requireToken(http.HandlerFunc(handler.execute)))
	return mux
}

func (handler *Handler) health(writer http.ResponseWriter, request *http.Request) {
	if request.Method != http.MethodGet {
		writer.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	writer.Header().Set("Content-Type", "text/plain; charset=utf-8")
	writer.WriteHeader(http.StatusOK)
	_, _ = writer.Write([]byte("ok\n"))
}
