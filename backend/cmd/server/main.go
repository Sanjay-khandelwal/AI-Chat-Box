package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"time"

	applicationauth "ai-chat-box/internal/application/auth"
	"ai-chat-box/internal/application/chat"
	applicationcodeexecution "ai-chat-box/internal/application/codeexecution"
	applicationconversation "ai-chat-box/internal/application/conversation"
	applicationdocument "ai-chat-box/internal/application/document"
	applicationgooglesheets "ai-chat-box/internal/application/googlesheets"
	applicationimage "ai-chat-box/internal/application/image"
	applicationmcpaccess "ai-chat-box/internal/application/mcpaccess"
	applicationpostgresmcp "ai-chat-box/internal/application/postgresmcp"
	applicationrag "ai-chat-box/internal/application/rag"
	applicationsettings "ai-chat-box/internal/application/settings"
	applicationusage "ai-chat-box/internal/application/usage"
	applicationvoice "ai-chat-box/internal/application/voice"
	"ai-chat-box/internal/config"
	"ai-chat-box/internal/domain/llm"
	infrastructurecloudflare "ai-chat-box/internal/infrastructure/cloudflare"
	infrastructurecodeexecution "ai-chat-box/internal/infrastructure/codeexecution"
	infrastructuredocument "ai-chat-box/internal/infrastructure/document"
	"ai-chat-box/internal/infrastructure/gemini"
	infrastructurepiper "ai-chat-box/internal/infrastructure/piper"
	"ai-chat-box/internal/infrastructure/postgres"
	infrastructurepostgresmcp "ai-chat-box/internal/infrastructure/postgresmcp"
	infrastructurewhispercpp "ai-chat-box/internal/infrastructure/whispercpp"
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
	whisperClient, err := infrastructurewhispercpp.NewClient(
		cfg.Whisper.ServerURL,
		cfg.Whisper.Timeout,
	)
	if err != nil {
		return fmt.Errorf("configure local Whisper client: %w", err)
	}
	voiceOptions := applicationvoice.AvailableVoices(cfg.Voice.PiperVoice)
	availableVoiceIDs := make([]string, len(voiceOptions))
	for index, voiceOption := range voiceOptions {
		availableVoiceIDs[index] = voiceOption.ID
	}
	piperClient, err := infrastructurepiper.NewClient(
		cfg.Voice.TTSURL,
		cfg.Voice.PiperVoice,
		0,
		availableVoiceIDs...,
	)
	if err != nil {
		return fmt.Errorf("configure local Piper client: %w", err)
	}

	startupContext, cancelStartup := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancelStartup()
	database, err := postgres.Open(startupContext, cfg.DatabaseURL)
	if err != nil {
		return fmt.Errorf("connect to database: %w", err)
	}
	defer database.Close()
	if err := postgres.Migrate(startupContext, database); err != nil {
		return fmt.Errorf("migrate database: %w", err)
	}
	cancelStartup()

	postgresMCPService := applicationpostgresmcp.NewService(
		postgres.NewPostgresMCPRepository(database),
		postgres.NewPostgresMCPConnectionValidator(),
		cfg.MCPEncryptionKey,
	)
	googleSheetsService := applicationgooglesheets.NewService(
		postgres.NewGoogleSheetsRepository(database),
		cfg.MCPEncryptionKey,
	)
	mcpAccessService := applicationmcpaccess.NewService(postgres.NewMCPAccessRepository(database))
	var postgresMCPAccess applicationpostgresmcp.Service
	var toolProvider llm.ToolProvider
	if cfg.MCPServerURL != "" {
		postgresMCPAccess = postgresMCPService
		provider, err := infrastructurepostgresmcp.NewHTTPToolProvider(
			cfg.MCPServerURL,
			cfg.MCPResolverKey,
			cfg.LLMConfig.Timeout,
		)
		if err != nil {
			return fmt.Errorf("configure PostgreSQL MCP client: %w", err)
		}
		toolProvider = provider
	}
	imageGenerator := infrastructurecloudflare.NewImageGenerator(
		cfg.ImageConfig.CloudflareAccountID,
		cfg.ImageConfig.CloudflareAPIToken,
		cfg.ImageConfig.CloudflareModel,
		cfg.LLMConfig.Timeout,
	)
	imageTool, err := applicationimage.NewTool(imageGenerator)
	if err != nil {
		return fmt.Errorf("configure image generation tool: %w", err)
	}
	documentGenerator, err := applicationdocument.NewGenerator(
		postgres.NewGeneratedDocumentStore(database),
	)
	if err != nil {
		return fmt.Errorf("configure generated document storage: %w", err)
	}
	geminiClient := gemini.NewGeminiClientWithDocumentTool(
		cfg.LLMConfig.GeminiAPIKey,
		cfg.LLMConfig.GeminiModel,
		cfg.LLMConfig.Timeout,
		cfg.LLMConfig.GeminiEmbeddingModel,
		toolProvider,
		imageTool,
		documentGenerator,
	)
	responder := llm.Responder(geminiClient)
	embedder := llm.Embedder(geminiClient)
	modelName := cfg.LLMConfig.GeminiModel
	usageService := applicationusage.NewService(postgres.NewUsageRepository(database))
	settingsRepository := postgres.NewSettingsRepository(database)
	settingsService := applicationsettings.NewService(settingsRepository)
	documentExtractor := infrastructuredocument.NewExtractor()
	ragService := applicationrag.NewService(
		embedder,
		documentExtractor,
		postgres.NewVectorStore(database),
	)
	authService := applicationauth.NewService(postgres.NewAuthRepository(database))
	conversationService := applicationconversation.NewService(postgres.NewConversationRepository(database))
	var chatService chat.Service
	if toolProvider != nil {
		chatService = chat.NewServiceWithDocumentGenerator(
			responder,
			cfg.LLMConfig.SystemPrompt,
			settingsService,
			ragService,
			conversationService,
			usageService,
			modelName,
			postgresMCPAccess,
			googleSheetsService,
			imageGenerator,
			documentGenerator,
		)
	} else {
		chatService = chat.NewServiceWithDocumentGenerator(
			responder,
			cfg.LLMConfig.SystemPrompt,
			settingsService,
			ragService,
			conversationService,
			usageService,
			modelName,
			postgresMCPAccess,
			nil,
			imageGenerator,
			documentGenerator,
		)
	}
	authHandler := httpapi.NewAuthHandler(authService, logger, cfg.AuthCookieSecure)
	chatHandler := httpapi.NewChatHandler(chatService, logger)
	audioHandler := httpapi.NewAudioHandlerWithMaxSize(
		whisperClient,
		logger,
		cfg.Voice.AudioMaxSize,
	)
	voiceService := applicationvoice.NewService(
		whisperClient,
		chatService,
		piperClient,
		cfg.Voice.AudioMaxSize,
	)
	voiceHandler := httpapi.NewVoiceHandler(
		voiceService,
		logger,
		cfg.Voice.AudioMaxSize,
		cfg.Voice.AudioSampleRate,
		cfg.CORSAllowedOrigins,
		piperClient,
		cfg.Voice.PiperVoice,
	)
	conversationHandler := httpapi.NewConversationHandler(conversationService, chatService, logger)
	usageHandler := httpapi.NewUsageHandler(usageService, logger)
	settingsHandler := httpapi.NewSettingsHandler(settingsService, logger)
	postgresMCPSettingsHandler := httpapi.NewPostgresMCPSettingsHandler(
		postgresMCPService,
		cfg.MCPServerURL,
		logger,
	)
	postgresMCPResolverHandler := httpapi.NewPostgresMCPResolverHandler(
		postgresMCPService,
		mcpAccessService,
		googleSheetsService,
		cfg.MCPResolverKey,
		logger,
	)
	googleSheetsHandler := httpapi.NewGoogleSheetsHandler(
		googleSheetsService,
		logger,
		cfg.MCPServerURL != "",
	)
	mcpAccessHandler := httpapi.NewMCPAccessHandler(mcpAccessService, cfg.MCPServerURL, logger)
	imageHandler := httpapi.NewImageHandler(imageGenerator)
	documentHandler := httpapi.NewDocumentHandler(documentGenerator, logger)
	codeExecutionService := applicationcodeexecution.NewService(
		infrastructurecodeexecution.NewClient(cfg.CodeExecution),
		cfg.CodeExecution.Execution.SupportedLanguages,
		cfg.CodeExecution.Execution.MaxSourceBytes,
		cfg.CodeExecution.Execution.Concurrency.MaxRunningJobs,
		cfg.CodeExecution.Execution.Concurrency.MaxQueuedJobs,
	)
	codeExecutionHandler := httpapi.NewCodeExecutionHandler(
		codeExecutionService,
		cfg.CodeExecution.Execution.MaxSourceBytes,
		logger,
	)
	handler := httpapi.NewRouter(
		authHandler,
		authService,
		chatHandler,
		audioHandler,
		conversationHandler,
		usageHandler,
		settingsHandler,
		postgresMCPSettingsHandler,
		postgresMCPResolverHandler,
		googleSheetsHandler,
		mcpAccessHandler,
		imageHandler,
		codeExecutionHandler,
		cfg.CORSAllowedOrigins,
		logger,
		voiceHandler,
		documentHandler,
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
