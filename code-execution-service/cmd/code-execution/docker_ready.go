package main

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

var localRuntimeBuilds = map[string]struct {
	dockerfile string
}{
	"local/ai-chat-box-python:3.13-numpy-pandas": {
		dockerfile: "python.Dockerfile",
	},
}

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
	if build, exists := localRuntimeBuilds[image]; exists {
		return buildLocalRuntimeImage(parent, binary, image, build.dockerfile, pullTimeout)
	}
	ctx, cancel := context.WithTimeout(parent, pullTimeout)
	defer cancel()
	output, err := exec.CommandContext(ctx, binary, "pull", image).CombinedOutput()
	if err != nil {
		return fmt.Errorf("pull execution image %q: %w: %s", image, err, strings.TrimSpace(string(output)))
	}
	return nil
}

func buildLocalRuntimeImage(
	parent context.Context,
	binary string,
	image string,
	dockerfileName string,
	buildTimeout time.Duration,
) error {
	serviceDirectory, err := findCodeExecutionDirectory()
	if err != nil {
		return err
	}
	dockerfile := filepath.Join(serviceDirectory, dockerfileName)
	if _, err := os.Stat(dockerfile); err != nil {
		return fmt.Errorf("inspect local runtime Dockerfile %q: %w", dockerfile, err)
	}
	ctx, cancel := context.WithTimeout(parent, buildTimeout)
	defer cancel()
	output, err := exec.CommandContext(
		ctx,
		binary,
		"build",
		"--file",
		dockerfile,
		"--tag",
		image,
		serviceDirectory,
	).CombinedOutput()
	if err != nil {
		return fmt.Errorf("build execution image %q: %w: %s", image, err, strings.TrimSpace(string(output)))
	}
	return nil
}

func findCodeExecutionDirectory() (string, error) {
	currentDirectory, err := os.Getwd()
	if err != nil {
		return "", fmt.Errorf("get working directory: %w", err)
	}
	for {
		candidates := []string{
			currentDirectory,
			filepath.Join(currentDirectory, "code-execution-service"),
		}
		for _, candidate := range candidates {
			dockerfile := filepath.Join(candidate, "python.Dockerfile")
			configFile := filepath.Join(candidate, "code-execution.yaml")
			if _, dockerfileErr := os.Stat(dockerfile); dockerfileErr == nil {
				if _, configErr := os.Stat(configFile); configErr == nil {
					return candidate, nil
				}
			}
		}
		parent := filepath.Dir(currentDirectory)
		if parent == currentDirectory {
			break
		}
		currentDirectory = parent
	}
	return "", fmt.Errorf("code-execution-service/python.Dockerfile was not found")
}
