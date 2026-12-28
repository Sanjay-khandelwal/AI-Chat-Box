package httpapi

import (
	"log/slog"
	"net/http"

	"github.com/gin-gonic/gin"

	applicationusage "ai-chat-box/internal/application/usage"
)

type UsageHandler struct {
	service applicationusage.Service
	logger  *slog.Logger
}

func NewUsageHandler(service applicationusage.Service, logger *slog.Logger) *UsageHandler {
	return &UsageHandler{service: service, logger: logger}
}

func (handler *UsageHandler) Summary(c *gin.Context) {
	userID, ok := authenticatedUserID(c)
	if !ok {
		return
	}
	summary, err := handler.service.Summary(c.Request.Context(), userID)
	if err != nil {
		handler.logger.Error("load usage summary", "error", err)
		writeError(c, http.StatusInternalServerError, "could not load credit usage")
		return
	}
	entries := make([]UsageEntryResponse, 0, len(summary.Entries))
	for _, entry := range summary.Entries {
		entries = append(entries, UsageEntryResponse{
			InputTokens:  entry.InputTokens,
			OutputTokens: entry.OutputTokens,
			Credits:      entry.Credits,
			Model:        entry.Model,
			CreatedAt:    formatTime(entry.CreatedAt),
		})
	}
	c.JSON(http.StatusOK, UsageSummaryResponse{
		PeriodStart:  summary.PeriodStart,
		Allowance:    summary.Allowance,
		Used:         summary.Used,
		Reserved:     summary.Reserved,
		Remaining:    summary.Remaining,
		InputTokens:  summary.InputTokens,
		OutputTokens: summary.OutputTokens,
		Entries:      entries,
	})
}
