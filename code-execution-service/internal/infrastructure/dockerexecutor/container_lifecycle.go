package dockerexecutor

import (
	"context"
	"errors"
	"fmt"
	"os/exec"
	"strings"
	"time"

	domain "ai-chat-box-code-execution/internal/domain/codeexecution"
)

func (runner *Runner) Close() error {
	runner.closeMu.Lock()
	defer runner.closeMu.Unlock()

	runner.mu.Lock()
	if runner.closed && len(runner.containers) == 0 {
		runner.mu.Unlock()
		return nil
	}
	runner.closed = true
	containers := make(map[domain.Language]string, len(runner.containers))
	for language, containerID := range runner.containers {
		containers[language] = containerID
	}
	runner.mu.Unlock()

	var cleanupErrors []error
	for language, containerID := range containers {
		if err := runner.removeContainer(containerID); err != nil {
			cleanupErrors = append(cleanupErrors, fmt.Errorf("remove runtime container %s: %w", containerID, err))
			continue
		}
		runner.mu.Lock()
		if runner.containers[language] == containerID {
			delete(runner.containers, language)
		}
		runner.mu.Unlock()
	}
	return errors.Join(cleanupErrors...)
}

func (runner *Runner) removeContainer(containerID string) error {
	ctx, cancel := context.WithTimeout(context.Background(), runner.config.CleanupTimeout)
	defer cancel()
	command := exec.CommandContext(ctx, runner.config.Binary, "rm", "--force", containerID)
	output, err := command.CombinedOutput()
	if err != nil {
		message := strings.TrimSpace(string(output))
		lowerMessage := strings.ToLower(message)
		if strings.Contains(lowerMessage, "no such container") {
			return nil
		}
		if strings.Contains(lowerMessage, "removal of container") &&
			strings.Contains(lowerMessage, "already in progress") {
			return runner.waitForContainerRemoval(containerID)
		}
		return fmt.Errorf("%w: %s", err, message)
	}
	return nil
}

func (runner *Runner) waitForContainerRemoval(containerID string) error {
	ctx, cancel := context.WithTimeout(context.Background(), runner.config.CleanupTimeout)
	defer cancel()
	ticker := time.NewTicker(100 * time.Millisecond)
	defer ticker.Stop()

	for {
		output, err := exec.CommandContext(ctx, runner.config.Binary, "inspect", containerID).CombinedOutput()
		if err != nil {
			message := strings.ToLower(strings.TrimSpace(string(output)))
			if strings.Contains(message, "no such container") {
				return nil
			}
			if !strings.Contains(message, "marked for removal") {
				return fmt.Errorf("wait for runtime container removal: %w: %s", err, strings.TrimSpace(string(output)))
			}
		}

		select {
		case <-ctx.Done():
			return fmt.Errorf("wait for runtime container removal: %w", ctx.Err())
		case <-ticker.C:
		}
	}
}
