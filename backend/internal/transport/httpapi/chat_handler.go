package httpapi

import (
	"errors"
	"io"
	"log/slog"
	"mime"
	"mime/multipart"
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"

	"ai-chat-box/internal/application/chat"
	"ai-chat-box/internal/domain/document"
	"ai-chat-box/internal/domain/llm"
	"ai-chat-box/internal/domain/usage"
)

const maxChatRequestBytes = 1 << 20
const maxChatMessageBytes = 16 << 10
const maxDocumentRequestBytes = 34 << 20
const maxDocumentFileBytes = 8 << 20
const maxDocumentFiles = 4
const multipartMemoryBytes = 4 << 20

type ChatHandler struct {
	service chat.Service
	logger  *slog.Logger
}

func NewChatHandler(service chat.Service, logger *slog.Logger) *ChatHandler {
	return &ChatHandler{
		service: service,
		logger:  logger,
	}
}

func (handler *ChatHandler) Handle(c *gin.Context) {
	userID, ok := authenticatedUserID(c)
	if !ok {
		return
	}
	request, uploads, err := bindChatRequest(c)
	if err != nil {
		var requestErr *requestError
		if errors.As(err, &requestErr) {
			writeError(c, requestErr.status, requestErr.message)
			return
		}
		writeError(c, http.StatusBadRequest, "request must contain a message")
		return
	}

	response, err := handler.service.Send(
		c.Request.Context(), userID, promptFromRequest(request), uploads,
	)
	if err != nil {
		if status, message, ok := chatErrorResponse(err); ok {
			writeError(c, status, message)
			return
		}
		handler.logger.Error("generate chat response", "error", err)
		writeError(c, http.StatusBadGateway, "LLM request failed")
		return
	}

	references := make([]ChatReference, 0, len(response.References))
	for _, reference := range response.References {
		references = append(references, ChatReference{
			ID:       reference.ID,
			Name:     reference.Name,
			Location: reference.Location,
		})
	}
	c.JSON(http.StatusOK, ChatResponse{Reply: response.Text, References: references})
}

func chatErrorResponse(err error) (int, string, bool) {
	switch {
	case errors.Is(err, chat.ErrEmptyMessage):
		return http.StatusBadRequest, "message cannot be empty", true
	case errors.Is(err, usage.ErrInsufficientCredits):
		return http.StatusPaymentRequired, "not enough credits for this request", true
	}
	if status, message, ok := documentErrorResponse(err); ok {
		return status, message, true
	}
	return 0, "", false
}

type requestError struct {
	status  int
	message string
}

func (requestErr *requestError) Error() string {
	return requestErr.message
}

func bindChatRequest(c *gin.Context) (ChatRequest, []document.Upload, error) {
	contentType, _, _ := mime.ParseMediaType(c.GetHeader("Content-Type"))
	if contentType != "multipart/form-data" {
		c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, maxChatRequestBytes)
		var request ChatRequest
		if err := c.ShouldBindJSON(&request); err != nil {
			if isMaxBytesError(err) {
				return ChatRequest{}, nil, &requestError{
					status:  http.StatusRequestEntityTooLarge,
					message: "request body is too large",
				}
			}
			return ChatRequest{}, nil, &requestError{
				status:  http.StatusBadRequest,
				message: "request must contain a message",
			}
		}
		if err := validateChatRequest(request); err != nil {
			return ChatRequest{}, nil, err
		}
		return request, nil, nil
	}

	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, maxDocumentRequestBytes)
	if err := c.Request.ParseMultipartForm(multipartMemoryBytes); err != nil {
		if isMaxBytesError(err) {
			return ChatRequest{}, nil, &requestError{
				status:  http.StatusRequestEntityTooLarge,
				message: "document upload request is too large",
			}
		}
		return ChatRequest{}, nil, &requestError{
			status:  http.StatusBadRequest,
			message: "invalid document upload request",
		}
	}
	if c.Request.MultipartForm != nil {
		defer c.Request.MultipartForm.RemoveAll()
	}

	var request ChatRequest
	if c.Request.MultipartForm != nil {
		if values := c.Request.MultipartForm.Value["message"]; len(values) > 0 {
			request.Message = strings.TrimSpace(values[0])
		}
	}
	if err := validateChatRequest(request); err != nil {
		return ChatRequest{}, nil, err
	}
	var files []*multipart.FileHeader
	if c.Request.MultipartForm != nil {
		files = c.Request.MultipartForm.File["documents"]
	}
	if len(files) > maxDocumentFiles {
		return ChatRequest{}, nil, &requestError{
			status:  http.StatusRequestEntityTooLarge,
			message: "a maximum of four documents can be attached",
		}
	}

	uploads := make([]document.Upload, 0, len(files))
	for _, fileHeader := range files {
		if fileHeader.Size > maxDocumentFileBytes {
			return ChatRequest{}, nil, &requestError{
				status:  http.StatusRequestEntityTooLarge,
				message: "each document must be 8 MB or smaller",
			}
		}
		file, err := fileHeader.Open()
		if err != nil {
			return ChatRequest{}, nil, &requestError{
				status:  http.StatusBadRequest,
				message: "could not read uploaded document",
			}
		}
		content, readErr := io.ReadAll(io.LimitReader(file, maxDocumentFileBytes+1))
		closeErr := file.Close()
		if readErr != nil || closeErr != nil {
			return ChatRequest{}, nil, &requestError{
				status:  http.StatusBadRequest,
				message: "could not read uploaded document",
			}
		}
		if len(content) > maxDocumentFileBytes {
			return ChatRequest{}, nil, &requestError{
				status:  http.StatusRequestEntityTooLarge,
				message: "each document must be 8 MB or smaller",
			}
		}
		uploads = append(uploads, document.Upload{Name: fileHeader.Filename, Content: content})
	}
	return request, uploads, nil
}

func validateChatRequest(request ChatRequest) *requestError {
	if len(request.Message) > maxChatMessageBytes {
		return &requestError{
			status:  http.StatusRequestEntityTooLarge,
			message: "message is too long",
		}
	}
	return nil
}

func promptFromRequest(request ChatRequest) llm.Prompt {
	return llm.Prompt{Text: request.Message}
}

func isMaxBytesError(err error) bool {
	var maxBytesError *http.MaxBytesError
	return errors.As(err, &maxBytesError)
}

func documentErrorResponse(err error) (int, string, bool) {
	switch {
	case errors.Is(err, document.ErrTooManyDocuments),
		errors.Is(err, document.ErrDocumentTooLarge),
		errors.Is(err, document.ErrContextTooLarge):
		return http.StatusRequestEntityTooLarge, "document upload exceeds supported limits", true
	case errors.Is(err, document.ErrUnsupportedDocument):
		return http.StatusBadRequest, "supported documents are PDF, DOCX, TXT, and Markdown", true
	case errors.Is(err, document.ErrInvalidDocument),
		errors.Is(err, document.ErrNoText):
		return http.StatusBadRequest, "could not extract text from the uploaded document", true
	default:
		return 0, "", false
	}
}

func writeError(c *gin.Context, status int, message string) {
	c.JSON(status, ErrorResponse{Error: message})
}
