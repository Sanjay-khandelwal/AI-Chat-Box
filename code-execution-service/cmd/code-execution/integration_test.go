package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os/exec"
	"strings"
	"sync"
	"testing"
	"time"

	"ai-chat-box-code-execution/config"
	application "ai-chat-box-code-execution/internal/application/codeexecution"
	domain "ai-chat-box-code-execution/internal/domain/codeexecution"
	"ai-chat-box-code-execution/internal/infrastructure/dockerexecutor"
	"ai-chat-box-code-execution/internal/transport/executionapi"
)

func TestDockerExecutionFlowRunsSupportedLanguages(t *testing.T) {
	configuration := loadIntegrationConfig(t)
	client := newIntegrationClient(t, configuration, runnerConfig(configuration))
	tests := []struct {
		language domain.Language
		source   string
		want     string
	}{
		{language: domain.Python, source: "print('python-ok')", want: "python-ok"},
		{
			language: domain.Python,
			source:   "import numpy as np\nimport pandas as pd\nprint('numpy-pandas-ok')",
			want:     "numpy-pandas-ok",
		},
		{language: domain.JavaScript, source: "console.log('javascript-ok')", want: "javascript-ok"},
		{
			language: domain.Go,
			source:   "package main\nimport \"fmt\"\nfunc main() { fmt.Println(\"go-ok\") }\n",
			want:     "go-ok",
		},
	}

	for _, test := range tests {
		t.Run(string(test.language), func(t *testing.T) {
			result, err := client.Execute(context.Background(), domain.Request{
				AccountID: "integration-account",
				Language:  test.language,
				Source:    test.source,
			})
			if err != nil {
				t.Fatalf("Execute() error = %v", err)
			}
			if result.Status != domain.Completed ||
				result.ExitCode == nil ||
				*result.ExitCode != 0 ||
				!strings.Contains(result.Stdout, test.want) {
				t.Fatalf("execution result = %+v, want successful output %q", result, test.want)
			}
			if result.ExecutionID == "" || result.DurationMillis < 0 {
				t.Fatalf("execution metadata is incomplete: %+v", result)
			}
		})
	}
	if !sameContainerIDs(
		addedContainerIDs(executionContainers(t), client.baselineContainerIDs),
		client.runtimeContainerIDs,
	) {
		t.Fatal("runtime containers were not reused for all supported languages")
	}
}

func TestDockerExecutionReportsCompileAndRuntimeErrors(t *testing.T) {
	configuration := loadIntegrationConfig(t)
	client := newIntegrationClient(t, configuration, runnerConfig(configuration))
	tests := []struct {
		name     string
		request  domain.Request
		wantText string
	}{
		{
			name:     "compile error",
			request:  domain.Request{AccountID: "integration-account", Language: domain.Go, Source: "package main\nfunc main( {\n"},
			wantText: "syntax",
		},
		{
			name:     "runtime error",
			request:  domain.Request{AccountID: "integration-account", Language: domain.Python, Source: "raise RuntimeError('runtime failure')"},
			wantText: "RuntimeError",
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			result, err := client.Execute(context.Background(), test.request)
			if err != nil {
				t.Fatalf("Execute() error = %v", err)
			}
			if result.Status != domain.Failed ||
				result.ExitCode == nil ||
				*result.ExitCode == 0 ||
				!strings.Contains(result.Stderr, test.wantText) {
				t.Fatalf("execution result = %+v, want a failed run with %q in stderr", result, test.wantText)
			}
		})
	}
}

func TestDockerExecutionTimesOutAndCleansUpProcesses(t *testing.T) {
	configuration := loadIntegrationConfig(t)
	runnerConfiguration := runnerConfig(configuration)
	pythonRuntime := runnerConfiguration.Runtimes[domain.Python]
	pythonRuntime.Timeout = time.Second
	runnerConfiguration.Runtimes[domain.Python] = pythonRuntime
	client := newIntegrationClient(t, configuration, runnerConfiguration)

	result, err := client.Execute(context.Background(), domain.Request{
		AccountID: "timeout-account",
		Language:  domain.Python,
		Source:    "while True:\n    pass",
	})
	if err != nil {
		t.Fatalf("Execute() error = %v", err)
	}
	if result.Status != domain.Timeout || result.ExitCode != nil {
		t.Fatalf("execution result = %+v, want timeout without an exit code", result)
	}
	if !sameContainerIDs(
		addedContainerIDs(executionContainers(t), client.baselineContainerIDs),
		client.runtimeContainerIDs,
	) {
		t.Fatal("runtime containers were not reused before shutdown")
	}
	if err := client.runner.Close(); err != nil {
		t.Fatalf("close execution runner: %v", err)
	}
	if !sameContainerIDs(executionContainers(t), client.baselineContainerIDs) {
		t.Fatal("runtime containers were not removed when the service closed")
	}
}

func TestDockerExecutionHandlesConcurrentRequests(t *testing.T) {
	configuration := loadIntegrationConfig(t)
	client := newIntegrationClient(t, configuration, runnerConfig(configuration))
	const requestCount = 4
	results := make(chan domain.Result, requestCount)
	errors := make(chan error, requestCount)
	var wait sync.WaitGroup

	for index := 0; index < requestCount; index++ {
		wait.Add(1)
		go func() {
			defer wait.Done()
			result, err := client.Execute(context.Background(), domain.Request{
				AccountID: "concurrent-account",
				Language:  domain.Python,
				Source:    "import time\ntime.sleep(0.25)\nprint('parallel-ok')",
			})
			if err != nil {
				errors <- err
				return
			}
			results <- result
		}()
	}
	wait.Wait()
	close(results)
	close(errors)
	for err := range errors {
		t.Errorf("concurrent Execute() error = %v", err)
	}
	seen := make(map[string]struct{}, requestCount)
	for result := range results {
		if result.Status != domain.Completed || !strings.Contains(result.Stdout, "parallel-ok") {
			t.Errorf("concurrent execution result = %+v", result)
		}
		if _, exists := seen[result.ExecutionID]; exists {
			t.Errorf("duplicate execution ID %q", result.ExecutionID)
		}
		seen[result.ExecutionID] = struct{}{}
	}
	if len(seen) != requestCount {
		t.Fatalf("completed %d executions, want %d", len(seen), requestCount)
	}
}

func TestDockerExecutionClearsSharedContainerBetweenRequests(t *testing.T) {
	configuration := loadIntegrationConfig(t)
	client := newIntegrationClient(t, configuration, runnerConfig(configuration))
	ctx := context.Background()

	created, err := client.Execute(ctx, domain.Request{
		AccountID: "account-a",
		Language:  domain.Python,
		Source:    "from pathlib import Path\nPath('/workspace/account-state').write_text('private')\nPath('/tmp/account-temp').write_text('private')\nprint('saved')",
	})
	if err != nil || created.Status != domain.Completed {
		t.Fatalf("create temporary state: result = %+v, error = %v", created, err)
	}

	isolated, err := client.Execute(ctx, domain.Request{
		AccountID: "account-b",
		Language:  domain.Python,
		Source:    "from pathlib import Path\nprint(Path('/workspace/account-state').exists(), Path('/tmp/account-temp').exists())",
	})
	if err != nil {
		t.Fatalf("check previous request state: %v", err)
	}
	if isolated.Status != domain.Completed || !strings.Contains(isolated.Stdout, "False False") {
		t.Fatalf("previous request state was not cleared: result = %+v", isolated)
	}
}

func loadIntegrationConfig(t *testing.T) config.CodeExecutionConfig {
	t.Helper()
	if _, err := exec.LookPath("docker"); err != nil {
		t.Skip("Docker CLI is not installed")
	}
	if _, err := exec.Command("docker", "info", "--format", "{{.ServerVersion}}").Output(); err != nil {
		t.Skip("Docker Engine is unavailable")
	}
	configuration, err := config.LoadCodeExecution()
	if err != nil {
		t.Fatalf("LoadCodeExecution() error = %v", err)
	}
	if err := prepareDocker(
		configuration.Security.Container.RuntimeBinary,
		runtimeImages(configuration),
		time.Duration(configuration.Security.Container.ImagePullTimeoutSeconds)*time.Second,
	); err != nil {
		t.Fatalf("prepare Docker runtime images: %v", err)
	}
	return configuration
}

func newIntegrationClient(
	t *testing.T,
	configuration config.CodeExecutionConfig,
	dockerConfiguration dockerexecutor.Config,
) *integrationClient {
	t.Helper()
	baselineContainerIDs := executionContainers(t)
	runner, err := dockerexecutor.New(dockerConfiguration, nil)
	if err != nil {
		t.Fatalf("dockerexecutor.New() error = %v", err)
	}
	t.Cleanup(func() {
		if err := runner.Close(); err != nil {
			t.Errorf("close execution runner: %v", err)
		}
	})
	if err := runner.Start(context.Background()); err != nil {
		t.Fatalf("start execution runner: %v", err)
	}
	runtimeContainerIDs := addedContainerIDs(executionContainers(t), baselineContainerIDs)
	if len(runtimeContainerIDs) != len(configuration.Execution.SupportedLanguages) {
		t.Fatalf(
			"started %d runtime containers, want %d",
			len(runtimeContainerIDs),
			len(configuration.Execution.SupportedLanguages),
		)
	}
	service := application.NewService(
		runner,
		configuration.Execution.SupportedLanguages,
		configuration.Execution.MaxSourceBytes,
		configuration.Execution.Concurrency.MaxRunningJobs,
		configuration.Execution.Concurrency.MaxQueuedJobs,
	)
	handler, err := executionapi.NewHandler(
		service,
		"integration-test-token",
		configuration.Execution.MaxSourceBytes,
		nil,
	)
	if err != nil {
		t.Fatalf("executionapi.NewHandler() error = %v", err)
	}
	server := httptest.NewServer(handler.Routes())
	t.Cleanup(server.Close)

	return &integrationClient{
		endpoint:             server.URL + "/executions",
		httpClient:           server.Client(),
		token:                "integration-test-token",
		runner:               runner,
		baselineContainerIDs: baselineContainerIDs,
		runtimeContainerIDs:  runtimeContainerIDs,
	}
}

type integrationClient struct {
	endpoint             string
	httpClient           *http.Client
	token                string
	runner               *dockerexecutor.Runner
	baselineContainerIDs []string
	runtimeContainerIDs  []string
}

func addedContainerIDs(current, baseline []string) []string {
	existing := make(map[string]struct{}, len(baseline))
	for _, containerID := range baseline {
		existing[containerID] = struct{}{}
	}
	added := make([]string, 0)
	for _, containerID := range current {
		if _, exists := existing[containerID]; !exists {
			added = append(added, containerID)
		}
	}
	return added
}

func sameContainerIDs(left, right []string) bool {
	if len(left) != len(right) {
		return false
	}
	ids := make(map[string]int, len(left))
	for _, containerID := range left {
		ids[containerID]++
	}
	for _, containerID := range right {
		if ids[containerID] == 0 {
			return false
		}
		ids[containerID]--
	}
	return true
}

func (client *integrationClient) Execute(
	ctx context.Context,
	executionRequest domain.Request,
) (domain.Result, error) {
	requestBody, err := json.Marshal(executionRequest)
	if err != nil {
		return domain.Result{}, fmt.Errorf("encode integration request: %w", err)
	}
	request, err := http.NewRequestWithContext(
		ctx,
		http.MethodPost,
		client.endpoint,
		bytes.NewReader(requestBody),
	)
	if err != nil {
		return domain.Result{}, fmt.Errorf("create integration request: %w", err)
	}
	request.Header.Set("Authorization", "Bearer "+client.token)
	request.Header.Set("Content-Type", "application/json")
	response, err := client.httpClient.Do(request)
	if err != nil {
		return domain.Result{}, fmt.Errorf("call execution API: %w", err)
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		var apiError struct {
			Error string `json:"error"`
		}
		if err := json.NewDecoder(io.LimitReader(response.Body, 1<<20)).Decode(&apiError); err != nil {
			return domain.Result{}, fmt.Errorf("execution API returned HTTP %d: %w", response.StatusCode, err)
		}
		return domain.Result{}, fmt.Errorf("execution API returned HTTP %d: %s", response.StatusCode, apiError.Error)
	}

	var result domain.Result
	if err := json.NewDecoder(io.LimitReader(response.Body, 1<<20)).Decode(&result); err != nil {
		return domain.Result{}, fmt.Errorf("decode execution API response: %w", err)
	}
	return result, nil
}

func executionContainers(t *testing.T) []string {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	output, err := exec.CommandContext(
		ctx,
		"docker",
		"ps",
		"--all",
		"--quiet",
		"--filter",
		"label=ai-chat-box.execution=true",
	).Output()
	if err != nil {
		t.Fatalf("inspect execution containers: %v", err)
	}
	lines := strings.Split(strings.TrimSpace(string(output)), "\n")
	if len(lines) == 1 && lines[0] == "" {
		return nil
	}
	return lines
}
