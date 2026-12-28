package httpapi

import (
	"net/http"

	"github.com/gin-gonic/gin"

	"ai-chat-box/internal/domain/llm"
)

type ImageHandler struct {
	generator llm.ImageGenerator
}

func NewImageHandler(generator llm.ImageGenerator) *ImageHandler {
	return &ImageHandler{generator: generator}
}

func (handler *ImageHandler) Serve(c *gin.Context) {
	if handler.generator == nil {
		c.Status(http.StatusNotFound)
		return
	}
	image, ok := handler.generator.Image(c.Param("imageID"))
	if !ok {
		c.Status(http.StatusNotFound)
		return
	}
	contentType := image.ContentType
	if contentType == "" {
		contentType = "application/octet-stream"
	}
	c.Data(http.StatusOK, contentType, image.Data)
}
