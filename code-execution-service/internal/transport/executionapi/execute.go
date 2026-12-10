package executionapi

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"

	application "ai-chat-box-code-execution/internal/application/codeexecution"
	domain "ai-chat-box-code-execution/internal/domain/codeexecution"
)

func (handler *Handler) execute(writer http.ResponseWriter, request *http.Request) {
	if request.Method != http.MethodPost {
		writeJSONError(writer, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	request.Body = http.MaxBytesReader(writer, request.Body, int64(handler.maxSourceBytes)+1024)
	decoder := json.NewDecoder(request.Body)
	decoder.DisallowUnknownFields()
	var executionRequest domain.Request
	if err := decoder.Decode(&executionRequest); err != nil {
		var maxBytesError *http.MaxBytesError
		if errors.As(err, &maxBytesError) {
			writeJSONError(writer, http.StatusRequestEntityTooLarge, "source code exceeds the configured limit")
			return
		}
		writeJSONError(writer, http.StatusBadRequest, "invalid execution request")
		return
	}
	var trailing any
	if err := decoder.Decode(&trailing); err != io.EOF {
		writeJSONError(writer, http.StatusBadRequest, "request must contain one JSON object")
		return
	}

	result, err := handler.service.Execute(request.Context(), executionRequest)
	if err != nil {
		status, message := executionError(err)
		if status >= http.StatusInternalServerError {
			handler.logger.Error("execute code request", "error", err)
		}
		writeJSONError(writer, status, message)
		return
	}
	writer.Header().Set("Content-Type", "application/json")
	writer.WriteHeader(http.StatusOK)
	if err := json.NewEncoder(writer).Encode(result); err != nil {
		handler.logger.Error("write code execution response", "error", err)
	}
}

func executionError(err error) (int, string) {
	switch {
	case errors.Is(err, application.ErrMissingAccountID):
		return http.StatusBadRequest, err.Error()
	case errors.Is(err, application.ErrEmptySource):
		return http.StatusBadRequest, err.Error()
	case errors.Is(err, application.ErrUnsupportedLanguage):
		return http.StatusBadRequest, err.Error()
	case errors.Is(err, application.ErrSourceTooLarge):
		return http.StatusRequestEntityTooLarge, err.Error()
	case errors.Is(err, application.ErrQueueFull):
		return http.StatusTooManyRequests, err.Error()
	case errors.Is(err, domain.ErrContainerCapacity):
		return http.StatusTooManyRequests, err.Error()
	case errors.Is(err, domain.ErrServiceNotConfigured),
		errors.Is(err, domain.ErrServiceUnavailable):
		return http.StatusServiceUnavailable, "code execution is temporarily unavailable"
	default:
		return http.StatusServiceUnavailable, "code execution is temporarily unavailable"
	}
}

func writeJSONError(writer http.ResponseWriter, status int, message string) {
	writer.Header().Set("Content-Type", "application/json")
	writer.WriteHeader(status)
	_ = json.NewEncoder(writer).Encode(struct {
		Error string `json:"error"`
	}{Error: message})
}
