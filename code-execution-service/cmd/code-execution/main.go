package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"syscall"
	"time"

	"ai-chat-box-code-execution/config"
	application "ai-chat-box-code-execution/internal/application/codeexecution"
	"ai-chat-box-code-execution/internal/infrastructure/dockerexecutor"
	"ai-chat-box-code-execution/internal/transport/executionapi"
)

func main() {
	if err := run(); err != nil {
		slog.Error("code execution service stopped", "error", err)
		os.Exit(1)
	}
}

func run() error {
	logger := slog.New(slog.NewJSONHandler(os.Stdout, nil))
	configuration, err := config.LoadCodeExecution()
	if err != nil {
		return fmt.Errorf("load code execution configuration: %w", err)
	}
	token := configuration.Service.Authentication.BearerToken
	if !configuration.Service.Authentication.Enabled || token == "" {
		return errors.New("set CODE_EXECUTION_API_TOKEN and enable service authentication")
	}
	imagePullTimeout := time.Duration(
		configuration.Security.Container.ImagePullTimeoutSeconds,
	) * time.Second
	if err := prepareDocker(
		configuration.Security.Container.RuntimeBinary,
		runtimeImages(configuration),
		imagePullTimeout,
	); err != nil {
		return err
	}

	runner, err := dockerexecutor.New(runnerConfig(configuration), logger)
	if err != nil {
		return fmt.Errorf("configure Docker execution: %w", err)
	}
	defer func() {
		if err := runner.Close(); err != nil {
			logger.Error("clean up runtime containers", "error", err)
		}
	}()
	if err := runner.Start(context.Background()); err != nil {
		return fmt.Errorf("start runtime containers: %w", err)
	}
	service := application.NewService(
		runner,
		configuration.Execution.SupportedLanguages,
		configuration.Execution.MaxSourceBytes,
		configuration.Execution.Concurrency.MaxRunningJobs,
		configuration.Execution.Concurrency.MaxQueuedJobs,
	)
	handler, err := executionapi.NewHandler(
		service,
		token,
		configuration.Execution.MaxSourceBytes,
		logger,
	)
	if err != nil {
		return fmt.Errorf("configure code execution API: %w", err)
	}

	server := &http.Server{
		Addr:              net.JoinHostPort(configuration.Service.Host, strconv.Itoa(configuration.Service.Port)),
		Handler:           handler.Routes(),
		ReadHeaderTimeout: time.Duration(configuration.Service.RequestTimeoutSeconds) * time.Second,
	}
	serveErrors := make(chan error, 1)
	go func() {
		serveErrors <- server.ListenAndServe()
	}()
	logger.Info("code execution service starting", "address", server.Addr, "runtime_containers", len(configuration.Execution.SupportedLanguages))

	signalContext, stopSignals := signal.NotifyContext(
		context.Background(),
		os.Interrupt,
		syscall.SIGTERM,
	)
	defer stopSignals()
	select {
	case err := <-serveErrors:
		if errors.Is(err, http.ErrServerClosed) {
			return nil
		}
		return fmt.Errorf("serve code execution API: %w", err)
	case <-signalContext.Done():
		shutdownContext, cancelShutdown := context.WithTimeout(
			context.Background(),
			time.Duration(configuration.Security.Container.CleanupTimeoutSeconds)*time.Second,
		)
		defer cancelShutdown()
		if err := server.Shutdown(shutdownContext); err != nil {
			return fmt.Errorf("shut down code execution API: %w", err)
		}
		if err := runner.Close(); err != nil {
			return fmt.Errorf("clean up runtime containers: %w", err)
		}
		return nil
	}
}
