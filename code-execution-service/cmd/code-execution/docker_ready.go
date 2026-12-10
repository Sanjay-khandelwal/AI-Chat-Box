package main

import (
	"context"
	"fmt"
	"os/exec"
	"strings"
	"time"
)

func prepareDocker(binary string, images []string, pullTimeout time.Duration) error {
	if _, err := exec.LookPath(binary); err != nil {
		return fmt.Errorf("Docker executable %q is unavailable: %w", binary, err)
	}
	checkContext, cancel := context.WithTimeout(context.Background(), pullTimeout)
	defer cancel()
	if output, err := exec.CommandContext(
		checkContext,
		binary,
		"info",
		"--format",
		"{{.ServerVersion}}",
	).Output(); err != nil {
		return fmt.Errorf("connect to Docker Engine: %w: %s", err, output)
	}
	for _, image := range images {
		if err := ensureImage(checkContext, binary, image, pullTimeout); err != nil {
			return err
		}
	}
	return nil
}

func ensureImage(
	parent context.Context,
	binary string,
	image string,
	pullTimeout time.Duration,
) error {
	if _, err := exec.CommandContext(parent, binary, "image", "inspect", image).Output(); err == nil {
		return nil
	}
	ctx, cancel := context.WithTimeout(parent, pullTimeout)
	defer cancel()
	output, err := exec.CommandContext(ctx, binary, "pull", image).CombinedOutput()
	if err != nil {
		return fmt.Errorf("pull execution image %q: %w: %s", image, err, strings.TrimSpace(string(output)))
	}
	return nil
}
