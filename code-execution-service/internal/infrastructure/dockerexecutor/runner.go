package dockerexecutor

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os/exec"
	"path"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	domain "ai-chat-box-code-execution/internal/domain/codeexecution"
)

type Runtime struct {
	Image          string
	SourceFilename string
	Environment    map[string]string
	CompileCommand []string
	RunCommand     []string
	Timeout        time.Duration
}

type Config struct {
	Binary                   string
	ImagePullPolicy          string
	WorkspacePath            string
	WorkspaceSizeMB          int
	WorkspaceOwner           string
	TemporaryPath            string
	TemporarySizeMB          int
	TemporaryOptions         []string
	ReadOnlyRoot             bool
	NetworkAccess            bool
	Privileged               bool
	User                     string
	SupervisorUser           string
	DropCapabilities         []string
	SecurityOptions          []string
	PidsLimit                int
	CPULimit                 float64
	MemoryLimitMB            int
	MemorySwapLimitMB        int
	OutputLimitBytes         int
	CaptureStdout            bool
	CaptureStderr            bool
	ReturnExitCode           bool
	MemorySamplingInterval   time.Duration
	CleanupTimeout           time.Duration
	MaxPersistentContainers  int
	CleanupOnServiceShutdown bool
	Runtimes                 map[domain.Language]Runtime
}

type containerKey struct {
	accountID string
	language  domain.Language
}

type Runner struct {
	config     Config
	logger     *slog.Logger
	instanceID string
	mu         sync.Mutex
	closeMu    sync.Mutex
	containers map[containerKey]string
	closed     bool
}

var _ domain.Executor = (*Runner)(nil)

func New(config Config, logger *slog.Logger) (*Runner, error) {
	if logger == nil {
		logger = slog.Default()
	}
	if config.Binary == "" ||
		config.ImagePullPolicy != "never" ||
		config.WorkspacePath == "" ||
		config.TemporaryPath == "" ||
		config.WorkspaceSizeMB < 1 ||
		config.TemporarySizeMB < 1 ||
		config.PidsLimit < 1 ||
		config.CPULimit <= 0 ||
		config.MemoryLimitMB < 1 ||
		config.MemorySwapLimitMB < config.MemoryLimitMB ||
		config.OutputLimitBytes < 1 ||
		config.MemorySamplingInterval <= 0 ||
		config.CleanupTimeout <= 0 ||
		config.MaxPersistentContainers < 1 ||
		config.NetworkAccess ||
		config.Privileged ||
		!config.ReadOnlyRoot ||
		!config.CleanupOnServiceShutdown ||
		config.User == "" ||
		config.SupervisorUser == "" ||
		len(config.Runtimes) == 0 {
		return nil, errors.New("invalid or unsafe Docker execution configuration")
	}
	if !path.IsAbs(config.WorkspacePath) || !path.IsAbs(config.TemporaryPath) {
		return nil, errors.New("Docker container paths must be absolute POSIX paths")
	}
	for language, runtime := range config.Runtimes {
		if runtime.Image == "" ||
			runtime.SourceFilename == "" ||
			filepath.Base(runtime.SourceFilename) != runtime.SourceFilename ||
			len(runtime.RunCommand) == 0 ||
			runtime.Timeout <= 0 {
			return nil, fmt.Errorf("incomplete Docker runtime configuration for %q", language)
		}
	}
	instanceID, err := newExecutionID()
	if err != nil {
		return nil, fmt.Errorf("create execution service ID: %w", err)
	}
	return &Runner{
		config:     config,
		logger:     logger,
		instanceID: strings.ReplaceAll(instanceID, "-", ""),
		containers: make(map[containerKey]string),
	}, nil
}

func (runner *Runner) Execute(
	ctx context.Context,
	request domain.Request,
) (domain.Result, error) {
	runtime, exists := runner.config.Runtimes[request.Language]
	if !exists {
		return domain.Result{}, errors.New("runtime is not configured")
	}
	request.AccountID = strings.TrimSpace(request.AccountID)
	if request.AccountID == "" {
		return domain.Result{}, domain.ErrMissingAccountID
	}
	executionID, err := newExecutionID()
	if err != nil {
		return domain.Result{}, fmt.Errorf("create execution ID: %w", err)
	}
	result := domain.Result{
		ExecutionID: executionID,
		Language:    request.Language,
		Status:      domain.Failed,
	}
	startedAt := time.Now()
	containerID, err := runner.accountContainer(ctx, request.AccountID, request.Language, runtime)
	if err != nil {
		return domain.Result{}, err
	}

	executionContext, cancelExecution := context.WithTimeout(ctx, runtime.Timeout)
	stdout := &limitedBuffer{limit: runner.config.OutputLimitBytes}
	stderr := &limitedBuffer{limit: runner.config.OutputLimitBytes}
	memoryUsage := &atomic.Int64{}
	statsContext, cancelStats := context.WithCancel(executionContext)
	var statsWait sync.WaitGroup
	statsWait.Add(1)
	go runner.sampleMemory(statsContext, containerID, memoryUsage, &statsWait)

	executionCommand := exec.CommandContext(
		executionContext,
		runner.config.Binary,
		"exec",
		"--interactive",
		"--user", runner.config.User,
		"--workdir", runner.config.WorkspacePath,
		containerID,
		"sh",
		"-c",
		runtimeScript(runner.config.WorkspacePath, runtime),
	)
	executionCommand.Stdin = strings.NewReader(request.Source)
	if runner.config.CaptureStdout {
		executionCommand.Stdout = stdout
	}
	if runner.config.CaptureStderr {
		executionCommand.Stderr = stderr
	}
	runErr := executionCommand.Run()
	cancelStats()
	statsWait.Wait()
	cancelExecution()

	var executionErr error
	if errors.Is(executionContext.Err(), context.DeadlineExceeded) {
		result.Status = domain.Timeout
	} else if err := ctx.Err(); err != nil {
		executionErr = fmt.Errorf("execute isolated code: %w", err)
	} else if runErr == nil {
		result.Status = domain.Completed
		if runner.config.ReturnExitCode {
			exitCode := 0
			result.ExitCode = &exitCode
		}
	} else {
		var exitError *exec.ExitError
		if !errors.As(runErr, &exitError) {
			executionErr = fmt.Errorf("execute code in account container: %w", runErr)
		} else {
			result.Status = domain.Failed
			if runner.config.ReturnExitCode {
				exitCode := exitError.ExitCode()
				result.ExitCode = &exitCode
			}
		}
	}

	cleanupContext, cancelCleanup := context.WithTimeout(context.Background(), runner.config.CleanupTimeout)
	cleanupErr := runner.cleanExecutionProcesses(cleanupContext, containerID)
	cancelCleanup()
	if cleanupErr != nil {
		removeErr := runner.removeContainer(containerID)
		runner.forgetContainer(request.AccountID, request.Language, containerID)
		if removeErr != nil {
			cleanupErr = errors.Join(cleanupErr, removeErr)
		}
		return domain.Result{}, fmt.Errorf("reset account execution container after run: %w", cleanupErr)
	}
	if executionErr != nil {
		return domain.Result{}, executionErr
	}

	result.Stdout = stdout.String()
	result.Stderr = stderr.String()
	result.StdoutTruncated = stdout.truncated
	result.StderrTruncated = stderr.truncated
	result.DurationMillis = time.Since(startedAt).Milliseconds()
	if sampledMemory := memoryUsage.Load(); sampledMemory > 0 {
		result.MemoryUsageBytes = &sampledMemory
	}
	return result, nil
}
