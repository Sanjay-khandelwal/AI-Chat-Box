package config

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/joho/godotenv"
)

func loadEnvFile() error {
	workingDirectory, err := os.Getwd()
	if err != nil {
		return fmt.Errorf("get working directory: %w", err)
	}

	envPath, err := findEnvFile(workingDirectory)
	if err != nil {
		return err
	}
	if envPath == "" {
		return nil
	}

	if err := godotenv.Load(envPath); err != nil {
		return fmt.Errorf("load %s: %w", envPath, err)
	}
	return nil
}

func findEnvFile(startDirectory string) (string, error) {
	currentDirectory, err := filepath.Abs(startDirectory)
	if err != nil {
		return "", fmt.Errorf("resolve working directory: %w", err)
	}

	for {
		envPath := filepath.Join(currentDirectory, ".env")
		if _, err := os.Stat(envPath); err == nil {
			return envPath, nil
		} else if !errors.Is(err, os.ErrNotExist) {
			return "", fmt.Errorf("inspect %s: %w", envPath, err)
		}

		goModPath := filepath.Join(currentDirectory, "go.mod")
		if _, err := os.Stat(goModPath); err == nil {
			return "", nil
		} else if !errors.Is(err, os.ErrNotExist) {
			return "", fmt.Errorf("inspect %s: %w", goModPath, err)
		}

		parentDirectory := filepath.Dir(currentDirectory)
		if parentDirectory == currentDirectory {
			return "", nil
		}
		currentDirectory = parentDirectory
	}
}
