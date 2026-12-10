package codeexecution

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	domain "ai-chat-box-code-execution/internal/domain/codeexecution"
)

type concurrentExecutor struct {
	active    atomic.Int32
	maxActive atomic.Int32
}

func (executor *concurrentExecutor) Execute(
	_ context.Context,
	request domain.Request,
) (domain.Result, error) {
	active := executor.active.Add(1)
	for current := executor.maxActive.Load(); active > current; current = executor.maxActive.Load() {
		if executor.maxActive.CompareAndSwap(current, active) {
			break
		}
	}
	time.Sleep(10 * time.Millisecond)
	executor.active.Add(-1)
	exitCode := 0
	return domain.Result{
		ExecutionID: "test-execution",
		Language:    request.Language,
		Status:      domain.Completed,
		ExitCode:    &exitCode,
	}, nil
}

func TestExecuteRequiresAccountID(t *testing.T) {
	service := NewService(nil, []string{"python"}, 1024, 1, 0)
	_, err := service.Execute(context.Background(), domain.Request{
		Language: domain.Python,
		Source:   "print('ok')",
	})
	if !errors.Is(err, ErrMissingAccountID) {
		t.Fatalf("Execute() error = %v, want %v", err, ErrMissingAccountID)
	}
}

func TestExecuteProcessesQueuedRequestsOneAtATime(t *testing.T) {
	executor := &concurrentExecutor{}
	service := NewService(executor, []string{"python"}, 1024, 1, 4)
	const requestCount = 4
	var wait sync.WaitGroup
	errors := make(chan error, requestCount)

	for index := 0; index < requestCount; index++ {
		wait.Add(1)
		go func() {
			defer wait.Done()
			_, err := service.Execute(context.Background(), domain.Request{
				AccountID: "test-account",
				Language:  domain.Python,
				Source:    "print('ok')",
			})
			if err != nil {
				errors <- err
			}
		}()
	}
	wait.Wait()
	close(errors)
	for err := range errors {
		t.Errorf("Execute() error = %v", err)
	}
	if maximum := executor.maxActive.Load(); maximum != 1 {
		t.Fatalf("maximum concurrent executions = %d, want 1", maximum)
	}
}
