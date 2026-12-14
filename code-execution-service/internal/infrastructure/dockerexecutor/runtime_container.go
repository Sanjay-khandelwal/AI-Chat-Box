package dockerexecutor

import (
	"context"
	"errors"
	"fmt"
	"os/exec"
	"strings"

	domain "ai-chat-box-code-execution/internal/domain/codeexecution"
)

func (runner *Runner) Start(ctx context.Context) error {
	if err := runner.removeStaleRuntimeContainers(ctx); err != nil {
		return err
	}
	for _, language := range runner.config.SupportedLanguages {
		if err := runner.startRuntimeContainer(ctx, language); err != nil {
			return fmt.Errorf("start %s execution container: %w", language, err)
		}
	}
	return nil
}

func (runner *Runner) removeStaleRuntimeContainers(ctx context.Context) error {
	commandContext, cancel := context.WithTimeout(ctx, runner.config.CleanupTimeout)
	defer cancel()
	output, err := exec.CommandContext(
		commandContext,
		runner.config.Binary,
		"ps",
		"--all",
		"--quiet",
		"--filter", "label=ai-chat-box.execution=true",
		"--filter", "label=ai-chat-box.execution.instance",
	).Output()
	if err != nil {
		return fmt.Errorf("list stale runtime containers: %w", err)
	}
	for _, containerID := range strings.Fields(string(output)) {
		if err := runner.removeContainer(containerID); err != nil {
			return fmt.Errorf("remove stale runtime container %s: %w", containerID, err)
		}
	}
	return nil
}

func (runner *Runner) startRuntimeContainer(ctx context.Context, language domain.Language) error {
	runner.mu.Lock()
	defer runner.mu.Unlock()
	if runner.closed {
		return errors.New("code execution runner is closed")
	}
	if containerID, exists := runner.containers[language]; exists {
		running, err := runner.containerIsRunning(ctx, containerID)
		if err != nil {
			return fmt.Errorf("inspect runtime container: %w", err)
		}
		if !running {
			return errors.New("runtime container stopped during startup")
		}
		return nil
	}
	if len(runner.containers) >= runner.config.MaxPersistentContainers {
		return errors.New("configured runtime container limit is too small")
	}

	runtime := runner.config.Runtimes[language]
	containerName := runner.containerName(language)
	arguments := runner.createArguments(containerName, runtime)
	arguments = append(arguments, "--label", "ai-chat-box.execution.language="+string(language))
	arguments = append(arguments, runtime.Image, "sh", "-c", "while :; do sleep 3600; done")

	commandContext, cancel := context.WithTimeout(ctx, runner.config.CleanupTimeout)
	defer cancel()
	output, err := exec.CommandContext(commandContext, runner.config.Binary, arguments...).Output()
	if err != nil {
		return fmt.Errorf("create runtime container: %w", err)
	}
	containerID := strings.TrimSpace(string(output))
	if containerID == "" {
		return errors.New("Docker returned an empty runtime container ID")
	}
	runner.containers[language] = containerID
	if err := runner.startContainer(commandContext, containerID); err != nil {
		removeErr := runner.removeContainer(containerID)
		if removeErr == nil {
			delete(runner.containers, language)
		} else {
			err = errors.Join(err, removeErr)
		}
		return fmt.Errorf("start runtime container: %w", err)
	}
	return nil
}

func (runner *Runner) executionContainer(language domain.Language) (string, error) {
	runner.mu.Lock()
	defer runner.mu.Unlock()
	if runner.closed {
		return "", errors.New("code execution runner is closed")
	}
	if err := runner.containerErrors[language]; err != nil {
		return "", fmt.Errorf("runtime container is unavailable: %w", err)
	}
	containerID, exists := runner.containers[language]
	if !exists {
		return "", fmt.Errorf("runtime container for %q was not started", language)
	}
	return containerID, nil
}

func (runner *Runner) containerIsRunning(ctx context.Context, containerID string) (bool, error) {
	command := exec.CommandContext(
		ctx,
		runner.config.Binary,
		"inspect",
		"--format",
		"{{.State.Running}}",
		containerID,
	)
	output, err := command.CombinedOutput()
	if err != nil {
		return false, fmt.Errorf("%w: %s", err, strings.TrimSpace(string(output)))
	}
	return strings.TrimSpace(string(output)) == "true", nil
}

func (runner *Runner) startContainer(ctx context.Context, containerID string) error {
	command := exec.CommandContext(ctx, runner.config.Binary, "start", containerID)
	if output, err := command.CombinedOutput(); err != nil {
		return fmt.Errorf("%w: %s", err, strings.TrimSpace(string(output)))
	}
	return nil
}

func (runner *Runner) resetExecutionEnvironment(ctx context.Context, containerID string) error {
	const resetScript = `for process in /proc/[0-9]*; do
pid=${process##*/}
if [ "$pid" != "1" ] && [ "$pid" != "$$" ]; then
  kill -KILL "$pid" 2>/dev/null || true
fi
done
chmod 700 "$1" &&
find "$1" -mindepth 1 -maxdepth 1 -exec rm -rf {} + &&
find "$2" -mindepth 1 -maxdepth 1 -exec rm -rf {} + &&
find /dev/shm -mindepth 1 -maxdepth 1 -exec rm -rf {} +`
	command := exec.CommandContext(
		ctx,
		runner.config.Binary,
		"exec",
		"--user",
		runner.config.User,
		containerID,
		"sh",
		"-c",
		resetScript,
		"sh",
		runner.config.WorkspacePath,
		runner.config.TemporaryPath,
	)
	if output, err := command.CombinedOutput(); err != nil {
		return fmt.Errorf("reset execution workspace and processes: %w: %s", err, strings.TrimSpace(string(output)))
	}
	return nil
}

func (runner *Runner) markContainerUnhealthy(language domain.Language, err error) {
	runner.mu.Lock()
	defer runner.mu.Unlock()
	runner.containerErrors[language] = err
}

func (runner *Runner) containerName(language domain.Language) string {
	return "ai-chat-exec-" + runner.instanceID[:8] + "-" + string(language)
}
