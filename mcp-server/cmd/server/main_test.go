package main

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func TestMCPEnvFilesFindsModuleRootFromServerDirectory(t *testing.T) {
	moduleRoot := t.TempDir()
	serverDirectory := filepath.Join(moduleRoot, "cmd", "server")
	if err := os.MkdirAll(serverDirectory, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(moduleRoot, "go.mod"), []byte("module test\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	got := mcpEnvFiles(serverDirectory)
	want := []string{
		filepath.Join(serverDirectory, ".env"),
		filepath.Join(moduleRoot, ".env"),
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("mcpEnvFiles() = %#v, want %#v", got, want)
	}
}

func TestConfiguredTransportRequiresExplicitMode(t *testing.T) {
	if _, err := configuredTransport(""); err == nil {
		t.Fatal("configuredTransport accepted an unset mode")
	}
	if _, err := configuredTransport("  "); err == nil {
		t.Fatal("configuredTransport accepted a blank mode")
	}
}

func TestConfiguredTransportAcceptsSupportedModes(t *testing.T) {
	for _, mode := range []string{"stdio", "streamable-http"} {
		got, err := configuredTransport(mode)
		if err != nil || got != mode {
			t.Errorf("configuredTransport(%q) = %q, %v", mode, got, err)
		}
	}
}

func TestConfiguredTransportRejectsUnknownMode(t *testing.T) {
	if _, err := configuredTransport("tcp"); err == nil {
		t.Fatal("configuredTransport accepted an unknown mode")
	}
}
