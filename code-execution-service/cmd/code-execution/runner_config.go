package main

import (
	"time"

	"ai-chat-box-code-execution/config"
	domain "ai-chat-box-code-execution/internal/domain/codeexecution"
	"ai-chat-box-code-execution/internal/infrastructure/dockerexecutor"
)

func runnerConfig(configuration config.CodeExecutionConfig) dockerexecutor.Config {
	runtimes := make(map[domain.Language]dockerexecutor.Runtime, len(configuration.Runtimes))
	supportedLanguages := make([]domain.Language, 0, len(configuration.Execution.SupportedLanguages))
	for _, language := range configuration.Execution.SupportedLanguages {
		supportedLanguages = append(supportedLanguages, domain.Language(language))
	}
	for language, runtime := range configuration.Runtimes {
		var compileCommand []string
		if runtime.Compile.Enabled {
			compileCommand = runtime.Compile.Command
		}

		timeout := runtime.TimeoutSeconds
		if timeout == 0 {
			timeout = configuration.Execution.TimeoutSeconds
		}
		if timeout > configuration.Execution.MaxTimeoutSeconds {
			timeout = configuration.Execution.MaxTimeoutSeconds
		}
		runtimes[domain.Language(language)] = dockerexecutor.Runtime{
			Image:          runtime.Image,
			SourceFilename: runtime.SourceFilename,
			Environment:    runtime.Environment,
			CompileCommand: compileCommand,
			RunCommand:     runtime.Run.Command,
			Timeout:        time.Duration(timeout) * time.Second,
		}
	}

	return dockerexecutor.Config{
		Binary:            configuration.Security.Container.RuntimeBinary,
		ImagePullPolicy:   configuration.Security.Container.ImagePullPolicy,
		WorkspacePath:     configuration.Security.Filesystem.Workspace.Path,
		WorkspaceSizeMB:   configuration.Security.Filesystem.Workspace.MaxSizeMB,
		WorkspaceOwner:    configuration.Security.Filesystem.Workspace.Owner,
		TemporaryPath:     configuration.Security.Filesystem.TemporaryDirectory.Path,
		TemporarySizeMB:   configuration.Security.Filesystem.TemporaryDirectory.MaxSizeMB,
		TemporaryOptions:  configuration.Security.Filesystem.TemporaryDirectory.Options,
		ReadOnlyRoot:      configuration.Security.Container.ReadOnly,
		NetworkAccess:     configuration.Security.NetworkAccess,
		Privileged:        configuration.Security.Container.Privileged,
		User:              configuration.Security.Container.User,
		SupervisorUser:    configuration.Security.Container.SupervisorUser,
		DropCapabilities:  configuration.Security.Container.DropCapabilities,
		SecurityOptions:   configuration.Security.Container.SecurityOptions,
		PidsLimit:         configuration.Security.Container.PidsLimit,
		CPULimit:          configuration.Security.Container.CPULimit,
		MemoryLimitMB:     configuration.Security.Container.MemoryLimitMB,
		MemorySwapLimitMB: configuration.Security.Container.MemorySwapLimitMB,
		OutputLimitBytes:  configuration.Execution.Output.MaxBytesPerStream,
		CaptureStdout:     configuration.Execution.Output.CaptureStdout,
		CaptureStderr:     configuration.Execution.Output.CaptureStderr,
		ReturnExitCode:    configuration.Execution.Output.ReturnExitCode,
		MemorySamplingInterval: time.Duration(
			configuration.Execution.Output.MemorySamplingIntervalMillis,
		) * time.Millisecond,
		CleanupTimeout: time.Duration(
			configuration.Security.Container.CleanupTimeoutSeconds,
		) * time.Second,
		MaxPersistentContainers:  configuration.Execution.Concurrency.MaxPersistentContainers,
		CleanupOnServiceShutdown: configuration.Security.Container.CleanupOnServiceShutdown,
		SupportedLanguages:       supportedLanguages,
		Runtimes:                 runtimes,
	}
}

func runtimeImages(configuration config.CodeExecutionConfig) []string {
	images := make([]string, 0, len(configuration.Execution.SupportedLanguages))
	seen := make(map[string]struct{}, len(configuration.Execution.SupportedLanguages))
	for _, language := range configuration.Execution.SupportedLanguages {
		image := configuration.Runtimes[language].Image
		if _, exists := seen[image]; exists {
			continue
		}
		seen[image] = struct{}{}
		images = append(images, image)
	}
	return images
}
