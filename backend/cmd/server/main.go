package main

import (
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"time"

	applicationauth "ai-chat-box/internal/application/auth"
	"ai-chat-box/internal/application/chat"
	applicationconversation "ai-chat-box/internal/application/conversation"
	applicationdocument "ai-chat-box/internal/application/document"
	"ai-chat-box/internal/config"
	infrastructureauth "ai-chat-box/internal/infrastructure/auth"
	infrastructureconversation "ai-chat-box/internal/infrastructure/conversation"
	infrastructuredocument "ai-chat-box/internal/infrastructure/document"
	"ai-chat-box/internal/infrastructure/gemini"
	"ai-chat-box/internal/transport/httpapi"
)

func main() {
	if err := run(); err != nil {
		slog.Error("application stopped", "error", err)
		os.Exit(1)
	}
}

func run() error {
	logger := slog.New(slog.NewJSONHandler(os.Stdout, nil))

	cfg, err := config.Load()
	if err != nil {
		return fmt.Errorf("load configuration: %w", err)
	}

	generator := gemini.NewGeminiClient(
		cfg.LLMConfig.GeminiAPIKey,
		cfg.LLMConfig.GeminiModel,
		cfg.LLMConfig.Timeout,
	)
	documentService := applicationdocument.NewService(infrastructuredocument.NewExtractor())
	authService := applicationauth.NewService(infrastructureauth.NewMemoryRepository())
	conversationService := applicationconversation.NewService(infrastructureconversation.NewMemoryRepository())
	chatService := chat.NewService(generator, cfg.LLMConfig.SystemPrompt, documentService, conversationService)
	authHandler := httpapi.NewAuthHandler(authService, logger, cfg.AuthCookieSecure)
	chatHandler := httpapi.NewChatHandler(chatService, logger)
	conversationHandler := httpapi.NewConversationHandler(conversationService, chatService, logger)
	handler := httpapi.NewRouter(
		authHandler,
		authService,
		chatHandler,
		conversationHandler,
		cfg.CORSAllowedOrigins,
		logger,
	)

	server := &http.Server{
		Addr:              fmt.Sprintf(":%d", cfg.ServerPort),
		Handler:           handler,
		ReadHeaderTimeout: 5 * time.Second,
	}

	logger.Info("server starting", "address", server.Addr, "gemini_model", cfg.LLMConfig.GeminiModel)
	if err := server.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		return fmt.Errorf("serve HTTP: %w", err)
	}
	return nil
}
