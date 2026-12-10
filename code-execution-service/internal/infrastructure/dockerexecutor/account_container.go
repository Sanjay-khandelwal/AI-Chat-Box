package dockerexecutor

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os/exec"
	"strings"

	domain "ai-chat-box-code-execution/internal/domain/codeexecution"
)

func (runner *Runner) accountContainer(
	ctx context.Context,
	accountID string,
	language domain.Language,
	runtime Runtime,
) (string, error) {
	key := containerKey{accountID: accountID, language: language}
	runner.mu.Lock()
	defer runner.mu.Unlock()
	if runner.closed {
		return "", errors.New("code execution runner is closed")
	}
	if containerID, exists := runner.containers[key]; exists {
		running, err := runner.containerIsRunning(ctx, containerID)
		if err != nil {
			return "", fmt.Errorf("inspect account execution container: %w", err)
		}
		if running {
			return containerID, nil
		}
		if err := runner.startContainer(ctx, containerID); err != nil {
			return "", fmt.Errorf("restart account execution container: %w", err)
		}
		return containerID, nil
	}
	if len(runner.containers) >= runner.config.MaxPersistentContainers {
		return "", domain.ErrContainerCapacity
	}

	containerName := runner.containerName(accountID, language)
	arguments := runner.createArguments(containerName, runtime)
	arguments = append(arguments, "--label", "ai-chat-box.execution.account-hash="+accountHash(accountID))
	arguments = append(
		arguments,
		runtime.Image,
		"sh",
		"-c",
		"while :; do sleep 3600; done",
	)
	commandContext, cancel := context.WithTimeout(ctx, runner.config.CleanupTimeout)
	defer cancel()
	output, err := exec.CommandContext(commandContext, runner.config.Binary, arguments...).Output()
	if err != nil {
		return "", fmt.Errorf("create account execution container: %w", err)
	}
	containerID := strings.TrimSpace(string(output))
	if containerID == "" {
		return "", errors.New("Docker returned an empty account container ID")
	}
	if err := runner.startContainer(commandContext, containerID); err != nil {
		removeErr := runner.removeContainer(containerID)
		if removeErr != nil {
			err = errors.Join(err, removeErr)
		}
		return "", fmt.Errorf("start account execution container: %w", err)
	}
	runner.containers[key] = containerID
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

func (runner *Runner) cleanExecutionProcesses(ctx context.Context, containerID string) error {
	const cleanupScript = `for process in /proc/[0-9]*; do
pid=${process##*/}
if [ "$pid" != "1" ] && [ "$pid" != "$$" ]; then
  kill -KILL "$pid" 2>/dev/null || true
fi
done`
	command := exec.CommandContext(
		ctx,
		runner.config.Binary,
		"exec",
		"--user",
		runner.config.User,
		containerID,
		"sh",
		"-c",
		cleanupScript,
	)
	if output, err := command.CombinedOutput(); err != nil {
		return fmt.Errorf("%w: %s", err, strings.TrimSpace(string(output)))
	}
	return nil
}

func (runner *Runner) forgetContainer(accountID string, language domain.Language, containerID string) {
	runner.mu.Lock()
	defer runner.mu.Unlock()
	key := containerKey{accountID: accountID, language: language}
	if runner.containers[key] == containerID {
		delete(runner.containers, key)
	}
}

func (runner *Runner) containerName(accountID string, language domain.Language) string {
	return "ai-chat-exec-" + runner.instanceID[:8] + "-" + accountHash(accountID) + "-" + string(language)
}

func accountHash(accountID string) string {
	hash := sha256.Sum256([]byte(accountID))
	return hex.EncodeToString(hash[:16])
}
