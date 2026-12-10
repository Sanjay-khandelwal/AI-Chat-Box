package codeexecution

import (
	"context"
	"errors"

	"ai-chat-box-code-execution/api"
)

var (
	ErrContainerCapacity    = api.ErrContainerCapacity
	ErrMissingAccountID     = api.ErrMissingAccountID
	ErrServiceUnavailable   = errors.New("code execution service is unavailable")
	ErrServiceNotConfigured = errors.New("code execution service is not configured")
)

type Language = api.Language

const (
	Python     = api.Python
	JavaScript = api.JavaScript
	Go         = api.Go
)

type Status = api.Status

const (
	Completed = api.Completed
	Failed    = api.Failed
	Timeout   = api.Timeout
)

type Request = api.Request
type Result = api.Result

type Executor interface {
	Execute(context.Context, Request) (Result, error)
}
