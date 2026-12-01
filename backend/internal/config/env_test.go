package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestFindEnvFileFromNestedDirectory(t *testing.T) {
	moduleDirectory := t.TempDir()
	nestedDirectory := filepath.Join(moduleDirectory, "cmd", "server")
	if err := os.MkdirAll(nestedDirectory, 0o755); err != nil {
		t.Fatalf("create nested directory: %v", err)
	}
	if err := os.WriteFile(filepath.Join(moduleDirectory, "go.mod"), []byte("module test\n"), 0o600); err != nil {
		t.Fatalf("create go.mod: %v", err)
	}
	expectedPath := filepath.Join(moduleDirectory, ".env")
	if err := os.WriteFile(expectedPath, []byte("GEMINI_API_KEY=test\n"), 0o600); err != nil {
		t.Fatalf("create .env: %v", err)
	}

	got, err := findEnvFile(nestedDirectory)
	if err != nil {
		t.Fatalf("findEnvFile() error = %v", err)
	}
	if got != expectedPath {
		t.Errorf("findEnvFile() = %q, want %q", got, expectedPath)
	}
}

func TestFindEnvFileStopsAtModuleRoot(t *testing.T) {
	moduleDirectory := t.TempDir()
	nestedDirectory := filepath.Join(moduleDirectory, "cmd", "server")
	if err := os.MkdirAll(nestedDirectory, 0o755); err != nil {
		t.Fatalf("create nested directory: %v", err)
	}
	if err := os.WriteFile(filepath.Join(moduleDirectory, "go.mod"), []byte("module test\n"), 0o600); err != nil {
		t.Fatalf("create go.mod: %v", err)
	}

	got, err := findEnvFile(nestedDirectory)
	if err != nil {
		t.Fatalf("findEnvFile() error = %v", err)
	}
	if got != "" {
		t.Errorf("findEnvFile() = %q, want no env file", got)
	}
}
