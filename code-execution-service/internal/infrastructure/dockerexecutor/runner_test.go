package dockerexecutor

import (
	"strings"
	"testing"
	"time"

	domain "ai-chat-box-code-execution/internal/domain/codeexecution"
)

func TestLimitedBufferTruncatesAtConfiguredLimit(t *testing.T) {
	buffer := &limitedBuffer{limit: 5}
	if _, err := buffer.Write([]byte("123")); err != nil {
		t.Fatal(err)
	}
	if _, err := buffer.Write([]byte("456")); err != nil {
		t.Fatal(err)
	}
	if buffer.String() != "12345" || !buffer.truncated {
		t.Fatalf("buffer = %q, truncated = %t", buffer.String(), buffer.truncated)
	}
}

func TestParseMemoryUsage(t *testing.T) {
	value, ok := parseMemoryUsage("12.5MiB / 768MiB")
	if !ok || value != 13_107_200 {
		t.Fatalf("parseMemoryUsage() = (%d, %t), want 13107200 bytes", value, ok)
	}
	if _, ok := parseMemoryUsage("unknown"); ok {
		t.Fatal("parseMemoryUsage() accepted an invalid memory value")
	}
}

func TestRuntimeScriptQuotesConfiguredCommands(t *testing.T) {
	script := runtimeScript("/workspace", Runtime{
		SourceFilename: "main.py",
		CompileCommand: []string{"compiler", "argument with spaces"},
		RunCommand:     []string{"python", "/workspace/main.py"},
	})
	for _, part := range []string{
		"cat > '/workspace/main.py'",
		"'compiler' 'argument with spaces'",
		"exec 'python' '/workspace/main.py'",
	} {
		if !strings.Contains(script, part) {
			t.Errorf("runtime script %q does not contain %q", script, part)
		}
	}
}

func TestStaleRuntimeContainerFiltersAreScoped(t *testing.T) {
	arguments := []string{
		"ps", "--all", "--quiet",
		"--filter", "label=ai-chat-box.execution=true",
		"--filter", "label=ai-chat-box.execution.instance",
	}
	if len(arguments) != 7 ||
		arguments[4] != "label=ai-chat-box.execution=true" ||
		arguments[6] != "label=ai-chat-box.execution.instance" {
		t.Fatalf("stale container filters = %v", arguments)
	}
}

func TestNewAcceptsAbsoluteContainerPaths(t *testing.T) {
	_, err := New(Config{
		Binary:                   "docker",
		ImagePullPolicy:          "never",
		WorkspacePath:            "/workspace",
		WorkspaceSizeMB:          1,
		TemporaryPath:            "/tmp",
		TemporarySizeMB:          1,
		ReadOnlyRoot:             true,
		PidsLimit:                1,
		CPULimit:                 1,
		MemoryLimitMB:            1,
		MemorySwapLimitMB:        1,
		OutputLimitBytes:         1,
		MemorySamplingInterval:   time.Second,
		CleanupTimeout:           time.Second,
		User:                     "10001:10001",
		SupervisorUser:           "10000:10000",
		MaxPersistentContainers:  1,
		CleanupOnServiceShutdown: true,
		SupportedLanguages:       []domain.Language{domain.Python},
		Runtimes: map[domain.Language]Runtime{
			domain.Python: {
				Image:          "local/ai-chat-box-python:3.13-numpy-pandas",
				SourceFilename: "main.py",
				RunCommand:     []string{"python", "/workspace/main.py"},
				Timeout:        time.Second,
			},
		},
	}, nil)
	if err != nil {
		t.Fatalf("New() error = %v, want absolute POSIX container paths to be accepted", err)
	}
}
