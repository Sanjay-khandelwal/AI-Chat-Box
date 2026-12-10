package codeexecution

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"ai-chat-box/internal/config"
	domain "ai-chat-box/internal/domain/codeexecution"
)

type Client struct {
	endpoint        string
	token           string
	maxResponseSize int64
	httpClient      *http.Client
}

var _ domain.Executor = (*Client)(nil)

func NewClient(configuration config.CodeExecutionConfig) *Client {
	baseURL := url.URL{
		Scheme: "http",
		Host: net.JoinHostPort(
			strings.Trim(configuration.Service.Host, "[]"),
			strconv.Itoa(configuration.Service.Port),
		),
	}
	timeout := time.Duration(configuration.Service.RequestTimeoutSeconds) * time.Second
	if timeout <= 0 {
		timeout = time.Second
	}
	maxResponseSize := int64(configuration.Execution.Output.MaxBytesPerStream)*2 + 64*1024
	return &Client{
		endpoint:        baseURL.ResolveReference(&url.URL{Path: "/executions"}).String(),
		token:           configuration.Service.Authentication.BearerToken,
		maxResponseSize: maxResponseSize,
		httpClient:      &http.Client{Timeout: timeout},
	}
}

func (client *Client) Execute(
	ctx context.Context,
	request domain.Request,
) (domain.Result, error) {
	if client.token == "" {
		return domain.Result{}, domain.ErrServiceNotConfigured
	}
	requestBody, err := json.Marshal(request)
	if err != nil {
		return domain.Result{}, fmt.Errorf("encode code execution request: %w", err)
	}
	httpRequest, err := http.NewRequestWithContext(
		ctx,
		http.MethodPost,
		client.endpoint,
		bytes.NewReader(requestBody),
	)
	if err != nil {
		return domain.Result{}, fmt.Errorf("create code execution request: %w", err)
	}
	httpRequest.Header.Set("Authorization", "Bearer "+client.token)
	httpRequest.Header.Set("Content-Type", "application/json")
	httpRequest.Header.Set("Accept", "application/json")

	response, err := client.httpClient.Do(httpRequest)
	if err != nil {
		return domain.Result{}, fmt.Errorf("%w: %v", domain.ErrServiceUnavailable, err)
	}
	defer response.Body.Close()
	body, err := io.ReadAll(io.LimitReader(response.Body, client.maxResponseSize+1))
	if err != nil {
		return domain.Result{}, fmt.Errorf("read code execution response: %w", err)
	}
	if int64(len(body)) > client.maxResponseSize {
		return domain.Result{}, errors.New("code execution response exceeded the configured limit")
	}
	if response.StatusCode != http.StatusOK {
		if response.StatusCode == http.StatusTooManyRequests {
			return domain.Result{}, domain.ErrContainerCapacity
		}
		return domain.Result{}, fmt.Errorf("%w: %s", domain.ErrServiceUnavailable, upstreamError(body))
	}

	var result domain.Result
	if err := json.Unmarshal(body, &result); err != nil {
		return domain.Result{}, fmt.Errorf("decode code execution response: %w", err)
	}
	if err := validateResult(result); err != nil {
		return domain.Result{}, err
	}
	return result, nil
}

func validateResult(result domain.Result) error {
	if result.ExecutionID == "" ||
		result.Language == "" ||
		result.DurationMillis < 0 ||
		(result.Status != domain.Completed && result.Status != domain.Failed && result.Status != domain.Timeout) {
		return errors.New("code execution service returned an invalid result")
	}
	if result.Status == domain.Timeout {
		if result.ExitCode != nil {
			return errors.New("timed out execution unexpectedly returned an exit code")
		}
		return nil
	}
	if result.ExitCode == nil ||
		(result.Status == domain.Completed && *result.ExitCode != 0) ||
		(result.Status == domain.Failed && *result.ExitCode == 0) {
		return errors.New("code execution service returned an inconsistent exit status")
	}
	return nil
}

func upstreamError(body []byte) string {
	var response struct {
		Error string `json:"error"`
	}
	if err := json.Unmarshal(body, &response); err == nil && strings.TrimSpace(response.Error) != "" {
		return strings.TrimSpace(response.Error)
	}
	return "request failed"
}
