package config

import (
	"os"
	"strings"
	"testing"
)

func TestLoadCodeExecutionConfigUsesEnvironmentTokenAndSecureDefaults(t *testing.T) {
	path, err := findCodeExecutionConfig()
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("CODE_EXECUTION_API_TOKEN", "test-token")

	configuration, err := loadCodeExecutionConfig(path)
	if err != nil {
		t.Fatalf("loadCodeExecutionConfig() error = %v", err)
	}
	if configuration.Service.Authentication.BearerToken != "test-token" {
		t.Fatal("execution service token was not loaded from the environment")
	}
	if configuration.Security.NetworkAccess ||
		configuration.Security.Container.Privileged ||
		!configuration.Security.Container.ReadOnly ||
		!configuration.Security.Container.CleanupOnServiceShutdown {
		t.Fatal("execution configuration did not retain the required Docker restrictions")
	}
	if configuration.Execution.AutoRunAfterGeneration.Enabled {
		t.Fatal("generated code must not run without an explicit user action")
	}
	if configuration.Execution.Concurrency.MaxRunningJobs != 1 {
		t.Fatalf("max running jobs = %d, want serialized execution", configuration.Execution.Concurrency.MaxRunningJobs)
	}
	if strings.Join(configuration.Execution.SupportedLanguages, ",") != "python,javascript,go" {
		t.Fatalf("supported languages = %v", configuration.Execution.SupportedLanguages)
	}
}

func TestCodeExecutionConfigRejectsNetworkEnabled(t *testing.T) {
	path, err := findCodeExecutionConfig()
	if err != nil {
		t.Fatal(err)
	}
	configuration, err := loadCodeExecutionConfig(path)
	if err != nil {
		t.Fatal(err)
	}
	configuration.Security.NetworkAccess = true
	if err := validateCodeExecutionConfig(configuration); err == nil {
		t.Fatal("expected network-enabled execution config to be rejected")
	}
}

func TestCodeExecutionConfigRequiresOneWorkerAndOneContainerPerLanguage(t *testing.T) {
	path, err := findCodeExecutionConfig()
	if err != nil {
		t.Fatal(err)
	}
	configuration, err := loadCodeExecutionConfig(path)
	if err != nil {
		t.Fatal(err)
	}

	configuration.Execution.Concurrency.MaxRunningJobs = 2
	if err := validateCodeExecutionConfig(configuration); err == nil {
		t.Fatal("expected concurrent workers to be rejected")
	}

	configuration.Execution.Concurrency.MaxRunningJobs = 1
	configuration.Execution.Concurrency.MaxPersistentContainers--
	if err := validateCodeExecutionConfig(configuration); err == nil {
		t.Fatal("expected a runtime container count that differs from enabled languages to be rejected")
	}
}

func TestCodeExecutionConfigRequiresFile(t *testing.T) {
	t.Setenv("CODE_EXECUTION_CONFIG", t.TempDir()+string(os.PathSeparator)+"missing.yaml")
	if _, err := findCodeExecutionConfig(); err == nil {
		t.Fatal("expected missing configuration file to return an error")
	}
}
