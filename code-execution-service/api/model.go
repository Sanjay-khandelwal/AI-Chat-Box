package api

import "errors"

var (
	ErrMissingAccountID = errors.New("authenticated account ID is missing")
	ErrQueueFull        = errors.New("code execution queue is full")
)

type Language string

const (
	Python     Language = "python"
	JavaScript Language = "javascript"
	Go         Language = "go"
)

type Status string

const (
	Completed Status = "completed"
	Failed    Status = "failed"
	Timeout   Status = "timeout"
)

type Request struct {
	AccountID string   `json:"accountId"`
	Language  Language `json:"language"`
	Source    string   `json:"source"`
}

type Result struct {
	ExecutionID      string   `json:"executionId"`
	Language         Language `json:"language"`
	Status           Status   `json:"status"`
	ExitCode         *int     `json:"exitCode"`
	Stdout           string   `json:"stdout"`
	Stderr           string   `json:"stderr"`
	DurationMillis   int64    `json:"durationMillis"`
	MemoryUsageBytes *int64   `json:"memoryUsageBytes"`
	StdoutTruncated  bool     `json:"stdoutTruncated"`
	StderrTruncated  bool     `json:"stderrTruncated"`
}
