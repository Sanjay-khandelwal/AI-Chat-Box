package httpapi

import (
	"errors"
	"log/slog"
	"net/http"

	"github.com/gin-gonic/gin"

	"ai-chat-box/internal/domain/llm"
)

type DocumentHandler struct {
	generator llm.DocumentGenerator
	logger    *slog.Logger
}

func NewDocumentHandler(generator llm.DocumentGenerator, logger *slog.Logger) *DocumentHandler {
	if logger == nil {
		logger = slog.Default()
	}
	return &DocumentHandler{generator: generator, logger: logger}
}

func (handler *DocumentHandler) Serve(c *gin.Context) {
	if handler.generator == nil {
		c.Status(http.StatusNotFound)
		return
	}
	userID, ok := authenticatedUserID(c)
	if !ok {
		return
	}
	document, err := handler.generator.Document(c.Request.Context(), userID, c.Param("documentID"))
	if errors.Is(err, llm.ErrGeneratedDocumentNotFound) {
		c.Status(http.StatusNotFound)
		return
	}
	if err != nil {
		handler.logger.Error("load generated document", "error", err)
		writeError(c, http.StatusInternalServerError, "could not load generated document")
		return
	}
	contentType := document.ContentType
	if contentType == "" {
		contentType = "application/octet-stream"
	}
	disposition := "inline"
	if c.Query("download") == "1" {
		disposition = "attachment"
	}
	c.Header("Content-Disposition", disposition+"; filename="+strconvQuote(document.Name))
	c.Data(http.StatusOK, contentType, document.Data)
}

func strconvQuote(value string) string {
	return `"` + value + `"`
}
