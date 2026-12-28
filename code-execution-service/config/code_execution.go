package config

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"gopkg.in/yaml.v3"
)

type CodeExecutionConfig struct {
	Version         int                               `yaml:"version"`
	Service         ExecutionServiceConfig            `yaml:"service"`
	API             ExecutionAPIConfig                `yaml:"api"`
	Execution       ExecutionOptions                  `yaml:"execution"`
	Security        ExecutionSecurityConfig           `yaml:"security"`
	Runtimes        map[string]ExecutionRuntimeConfig `yaml:"runtimes"`
	FrontendPreview FrontendPreviewConfig             `yaml:"frontend_preview"`
}

type ExecutionServiceConfig struct {
	Host                  string `yaml:"host"`
	Port                  int    `yaml:"port"`
	RequestTimeoutSeconds int    `yaml:"request_timeout_seconds"`
	Authentication        struct {
		Enabled     bool   `yaml:"enabled"`
		BearerToken string `yaml:"bearer_token"`
	} `yaml:"authentication"`
}

type ExecutionAPIConfig struct {
	ResponseFormat    string   `yaml:"response_format"`
	ExecutionIDFormat string   `yaml:"execution_id_format"`
	Statuses          []string `yaml:"statuses"`
}

type ExecutionOptions struct {
	AutoRunAfterGeneration struct {
		Enabled                bool `yaml:"enabled"`
		ManualRunButtonEnabled bool `yaml:"manual_run_button_enabled"`
	} `yaml:"auto_run_after_generation"`
	SupportedLanguages []string `yaml:"supported_languages"`
	Concurrency        struct {
		MaxRunningJobs          int `yaml:"max_running_jobs"`
		MaxQueuedJobs           int `yaml:"max_queued_jobs"`
		MaxPersistentContainers int `yaml:"max_persistent_containers"`
	} `yaml:"concurrency"`
	TimeoutSeconds    int `yaml:"timeout_seconds"`
	MaxTimeoutSeconds int `yaml:"max_timeout_seconds"`
	MaxSourceBytes    int `yaml:"max_source_bytes"`
	Output            struct {
		MaxBytesPerStream            int    `yaml:"max_bytes_per_stream"`
		OverflowBehavior             string `yaml:"overflow_behavior"`
		CaptureStdout                bool   `yaml:"capture_stdout"`
		CaptureStderr                bool   `yaml:"capture_stderr"`
		ReturnExitCode               bool   `yaml:"return_exit_code"`
		MemorySamplingIntervalMillis int    `yaml:"memory_sampling_interval_ms"`
	} `yaml:"output"`
	WorkingDirectory string `yaml:"working_directory"`
}

type ExecutionSecurityConfig struct {
	Isolation     string `yaml:"isolation"`
	NetworkAccess bool   `yaml:"network_access"`
	Filesystem    struct {
		ReadOnlyRootFilesystem bool `yaml:"read_only_root_filesystem"`
		AllowHostBindMounts    bool `yaml:"allow_host_bind_mounts"`
		AllowDockerSocket      bool `yaml:"allow_docker_socket"`
		Workspace              struct {
			Type      string `yaml:"type"`
			Path      string `yaml:"path"`
			MaxSizeMB int    `yaml:"max_size_mb"`
			Owner     string `yaml:"owner"`
		} `yaml:"workspace"`
		TemporaryDirectory struct {
			Type      string   `yaml:"type"`
			Path      string   `yaml:"path"`
			MaxSizeMB int      `yaml:"max_size_mb"`
			Options   []string `yaml:"options"`
		} `yaml:"temporary_directory"`
	} `yaml:"filesystem"`
	Container struct {
		RuntimeBinary            string   `yaml:"runtime_binary"`
		ImagePullPolicy          string   `yaml:"image_pull_policy"`
		Privileged               bool     `yaml:"privileged"`
		User                     string   `yaml:"user"`
		SupervisorUser           string   `yaml:"supervisor_user"`
		ReadOnly                 bool     `yaml:"read_only"`
		DropCapabilities         []string `yaml:"drop_capabilities"`
		SecurityOptions          []string `yaml:"security_options"`
		PidsLimit                int      `yaml:"pids_limit"`
		CPULimit                 float64  `yaml:"cpu_limit"`
		MemoryLimitMB            int      `yaml:"memory_limit_mb"`
		MemorySwapLimitMB        int      `yaml:"memory_swap_limit_mb"`
		ImagePullTimeoutSeconds  int      `yaml:"image_pull_timeout_seconds"`
		CleanupTimeoutSeconds    int      `yaml:"cleanup_timeout_seconds"`
		CleanupOnServiceShutdown bool     `yaml:"cleanup_on_service_shutdown"`
	} `yaml:"container"`
}

type ExecutionRuntimeConfig struct {
	Image           string            `yaml:"image"`
	Version         string            `yaml:"version"`
	TimeoutSeconds  int               `yaml:"timeout_seconds"`
	Runtime         string            `yaml:"runtime"`
	RuntimeVersion  string            `yaml:"runtime_version"`
	Compiler        string            `yaml:"compiler"`
	CompilerVersion string            `yaml:"compiler_version"`
	SourceFilename  string            `yaml:"source_filename"`
	Environment     map[string]string `yaml:"environment"`
	Compile         struct {
		Enabled bool     `yaml:"enabled"`
		Command []string `yaml:"command"`
	} `yaml:"compile"`
	Run struct {
		Command []string `yaml:"command"`
	} `yaml:"run"`
}

type FrontendPreviewConfig struct {
	Enabled                 bool `yaml:"enabled"`
	ExecutionService        bool `yaml:"execution_service"`
	RenderHTMLCSSJavaScript bool `yaml:"render_html_css_javascript"`
	Isolation               struct {
		IframeSandbox         []string `yaml:"iframe_sandbox"`
		AllowSameOrigin       bool     `yaml:"allow_same_origin"`
		AllowNetworkAccess    bool     `yaml:"allow_network_access"`
		AllowForms            bool     `yaml:"allow_forms"`
		AllowPopups           bool     `yaml:"allow_popups"`
		AllowTopNavigation    bool     `yaml:"allow_top_navigation"`
		ContentSecurityPolicy string   `yaml:"content_security_policy"`
	} `yaml:"isolation"`
}

func LoadCodeExecution() (CodeExecutionConfig, error) {
	if err := LoadEnvFile(); err != nil {
		return CodeExecutionConfig{}, err
	}
	return loadConfiguredCodeExecution()
}

func loadConfiguredCodeExecution() (CodeExecutionConfig, error) {
	path, err := findCodeExecutionConfig()
	if err != nil {
		return CodeExecutionConfig{}, err
	}
	return loadCodeExecutionConfig(path)
}

func loadCodeExecutionConfig(path string) (CodeExecutionConfig, error) {
	content, err := os.ReadFile(path)
	if err != nil {
		return CodeExecutionConfig{}, fmt.Errorf("read code execution configuration %s: %w", path, err)
	}

	var configuration CodeExecutionConfig
	decoder := yaml.NewDecoder(bytes.NewReader(content))
	decoder.KnownFields(true)
	if err := decoder.Decode(&configuration); err != nil {
		return CodeExecutionConfig{}, fmt.Errorf("parse code execution configuration %s: %w", path, err)
	}
	var extra any
	if err := decoder.Decode(&extra); !errors.Is(err, io.EOF) {
		if err == nil {
			return CodeExecutionConfig{}, fmt.Errorf("code execution configuration must contain one YAML document")
		}
		return CodeExecutionConfig{}, fmt.Errorf("parse code execution configuration %s: %w", path, err)
	}

	if configuration.Service.Authentication.BearerToken == "${CODE_EXECUTION_API_TOKEN}" {
		configuration.Service.Authentication.BearerToken = strings.TrimSpace(os.Getenv("CODE_EXECUTION_API_TOKEN"))
	}
	if err := validateCodeExecutionConfig(configuration); err != nil {
		return CodeExecutionConfig{}, fmt.Errorf("validate code execution configuration: %w", err)
	}
	return configuration, nil
}

func validateCodeExecutionConfig(configuration CodeExecutionConfig) error {
	if configuration.Service.Host == "" ||
		configuration.Service.Port < 1 ||
		configuration.Service.Port > 65535 ||
		configuration.Service.RequestTimeoutSeconds < 1 {
		return fmt.Errorf("service host, port, and request timeout must be configured")
	}
	if configuration.API.ResponseFormat != "json" ||
		configuration.API.ExecutionIDFormat != "uuid" {
		return fmt.Errorf("only JSON responses and UUID execution IDs are supported")
	}
	if configuration.Execution.Concurrency.MaxRunningJobs != 1 ||
		configuration.Execution.Concurrency.MaxQueuedJobs < 0 ||
		configuration.Execution.Concurrency.MaxPersistentContainers != len(configuration.Execution.SupportedLanguages) ||
		configuration.Execution.TimeoutSeconds < 1 ||
		configuration.Execution.MaxTimeoutSeconds < configuration.Execution.TimeoutSeconds ||
		configuration.Execution.MaxSourceBytes < 1 ||
		configuration.Execution.Output.MaxBytesPerStream < 1 ||
		configuration.Execution.Output.MemorySamplingIntervalMillis < 1 {
		return fmt.Errorf("execution limits must be positive and internally consistent")
	}
	if configuration.Execution.WorkingDirectory != configuration.Security.Filesystem.Workspace.Path {
		return fmt.Errorf("execution working directory must match the isolated workspace")
	}
	if configuration.Security.Isolation != "docker" ||
		configuration.Security.NetworkAccess ||
		configuration.Security.Filesystem.AllowHostBindMounts ||
		configuration.Security.Filesystem.AllowDockerSocket ||
		!configuration.Security.Filesystem.ReadOnlyRootFilesystem ||
		!configuration.Security.Container.ReadOnly ||
		configuration.Security.Container.Privileged ||
		!configuration.Security.Container.CleanupOnServiceShutdown {
		return fmt.Errorf("execution security settings must keep Docker isolation enabled")
	}
	if configuration.Security.Container.RuntimeBinary == "" ||
		configuration.Security.Container.ImagePullPolicy != "never" ||
		configuration.Security.Container.User == "" ||
		configuration.Security.Container.SupervisorUser == "" ||
		configuration.Security.Container.PidsLimit < 1 ||
		configuration.Security.Container.CPULimit <= 0 ||
		configuration.Security.Container.MemoryLimitMB < 1 ||
		configuration.Security.Container.MemorySwapLimitMB < configuration.Security.Container.MemoryLimitMB ||
		configuration.Security.Container.ImagePullTimeoutSeconds < 1 ||
		configuration.Security.Container.CleanupTimeoutSeconds < 1 {
		return fmt.Errorf("Docker resource and cleanup limits must be configured")
	}
	if configuration.Security.Filesystem.Workspace.Type != "tmpfs" ||
		configuration.Security.Filesystem.TemporaryDirectory.Type != "tmpfs" ||
		configuration.Security.Filesystem.Workspace.MaxSizeMB < 1 ||
		configuration.Security.Filesystem.TemporaryDirectory.MaxSizeMB < 1 {
		return fmt.Errorf("execution workspace and temporary directory must use bounded tmpfs mounts")
	}
	if len(configuration.Execution.SupportedLanguages) == 0 {
		return fmt.Errorf("at least one supported language must be configured")
	}
	for _, language := range configuration.Execution.SupportedLanguages {
		runtime, exists := configuration.Runtimes[strings.ToLower(language)]
		if !exists ||
			runtime.Image == "" ||
			filepath.Base(runtime.SourceFilename) != runtime.SourceFilename ||
			len(runtime.Run.Command) == 0 {
			return fmt.Errorf("runtime configuration for %q is incomplete", language)
		}
		if runtime.Compile.Enabled && len(runtime.Compile.Command) == 0 {
			return fmt.Errorf("compile command for %q is required", language)
		}
		if runtime.TimeoutSeconds < 1 ||
			runtime.TimeoutSeconds > configuration.Execution.MaxTimeoutSeconds {
			return fmt.Errorf("runtime timeout for %q exceeds the configured maximum", language)
		}
	}
	if configuration.Version != 1 {
		return fmt.Errorf("unsupported code execution configuration version")
	}
	return nil
}

func findCodeExecutionConfig() (string, error) {
	if configuredPath := strings.TrimSpace(os.Getenv("CODE_EXECUTION_CONFIG")); configuredPath != "" {
		path, err := filepath.Abs(configuredPath)
		if err != nil {
			return "", fmt.Errorf("resolve CODE_EXECUTION_CONFIG: %w", err)
		}
		if _, err := os.Stat(path); err != nil {
			return "", fmt.Errorf("inspect CODE_EXECUTION_CONFIG: %w", err)
		}
		return path, nil
	}

	workingDirectory, err := os.Getwd()
	if err != nil {
		return "", fmt.Errorf("get working directory: %w", err)
	}
	currentDirectory, err := filepath.Abs(workingDirectory)
	if err != nil {
		return "", fmt.Errorf("resolve working directory: %w", err)
	}
	for {
		candidates := []string{
			filepath.Join(currentDirectory, "code-execution-service", "code-execution.yaml"),
		}
		if filepath.Base(currentDirectory) == "code-execution-service" {
			candidates = append(candidates, filepath.Join(currentDirectory, "code-execution.yaml"))
		}
		for _, path := range candidates {
			if _, err := os.Stat(path); err == nil {
				return path, nil
			} else if !errors.Is(err, os.ErrNotExist) {
				return "", fmt.Errorf("inspect code execution configuration %s: %w", path, err)
			}
		}
		parent := filepath.Dir(currentDirectory)
		if parent == currentDirectory {
			break
		}
		currentDirectory = parent
	}
	return "", fmt.Errorf("code-execution.yaml was not found; set CODE_EXECUTION_CONFIG")
}
