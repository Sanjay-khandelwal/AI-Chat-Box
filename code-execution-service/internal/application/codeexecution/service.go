package codeexecution

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"unicode/utf8"

	domain "ai-chat-box-code-execution/internal/domain/codeexecution"
)

var (
	ErrEmptySource         = errors.New("source code cannot be empty")
	ErrMissingAccountID    = domain.ErrMissingAccountID
	ErrSourceTooLarge      = errors.New("source code exceeds the configured limit")
	ErrUnsupportedLanguage = errors.New("language is not enabled for execution")
	ErrQueueFull           = errors.New("code execution queue is full")
)

type Service interface {
	Execute(context.Context, domain.Request) (domain.Result, error)
}

type service struct {
	executor      domain.Executor
	supported     map[domain.Language]struct{}
	maxSourceSize int
	jobs          chan executionJob
}

type executionJob struct {
	ctx     context.Context
	request domain.Request
	result  chan executionResult
}

type executionResult struct {
	result domain.Result
	err    error
}

var _ Service = (*service)(nil)

func NewService(
	executor domain.Executor,
	supportedLanguages []string,
	maxSourceBytes int,
	maxRunningJobs int,
	maxQueuedJobs int,
) Service {
	supported := make(map[domain.Language]struct{}, len(supportedLanguages))
	for _, language := range supportedLanguages {
		supported[domain.Language(strings.ToLower(strings.TrimSpace(language)))] = struct{}{}
	}
	instance := &service{
		executor:      executor,
		supported:     supported,
		maxSourceSize: maxSourceBytes,
		jobs:          make(chan executionJob, maxQueuedJobs),
	}
	for worker := 0; worker < maxRunningJobs; worker++ {
		go instance.run()
	}
	return instance
}

func (service *service) Execute(
	ctx context.Context,
	request domain.Request,
) (domain.Result, error) {
	request.Language = domain.Language(strings.ToLower(strings.TrimSpace(string(request.Language))))
	if strings.TrimSpace(request.AccountID) == "" {
		return domain.Result{}, ErrMissingAccountID
	}
	if _, ok := service.supported[request.Language]; !ok {
		return domain.Result{}, ErrUnsupportedLanguage
	}
	if strings.TrimSpace(request.Source) == "" || !utf8.ValidString(request.Source) {
		return domain.Result{}, ErrEmptySource
	}
	if len(request.Source) > service.maxSourceSize {
		return domain.Result{}, ErrSourceTooLarge
	}

	job := executionJob{
		ctx:     ctx,
		request: request,
		result:  make(chan executionResult, 1),
	}
	select {
	case service.jobs <- job:
	case <-ctx.Done():
		return domain.Result{}, fmt.Errorf("queue code execution request: %w", ctx.Err())
	default:
		return domain.Result{}, ErrQueueFull
	}
	select {
	case execution := <-job.result:
		return execution.result, execution.err
	case <-ctx.Done():
		return domain.Result{}, fmt.Errorf("wait for code execution result: %w", ctx.Err())
	}
}

func (service *service) run() {
	for job := range service.jobs {
		if err := job.ctx.Err(); err != nil {
			job.result <- executionResult{err: fmt.Errorf("execution request expired in queue: %w", err)}
			continue
		}
		result, err := service.executor.Execute(job.ctx, job.request)
		job.result <- executionResult{result: result, err: err}
	}
}
