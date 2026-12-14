package whispercpp

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/url"
	"strings"
	"time"
)

const (
	defaultRequestTimeout = 3 * time.Minute
	maxAudioBytes         = 25 << 20
	maxResponseBytes      = 1 << 20
)

type Client struct {
	endpoint   string
	httpClient *http.Client
}

func NewClient(serverURL string, timeout time.Duration) (*Client, error) {
	serverURL = strings.TrimSpace(serverURL)
	parsedURL, err := url.Parse(serverURL)
	if err != nil ||
		(parsedURL.Scheme != "http" && parsedURL.Scheme != "https") ||
		parsedURL.Host == "" ||
		parsedURL.User != nil ||
		parsedURL.RawQuery != "" ||
		parsedURL.Fragment != "" {
		return nil, errors.New("Whisper server URL must be an HTTP(S) URL without credentials or query parameters")
	}
	if timeout <= 0 {
		timeout = defaultRequestTimeout
	}

	return &Client{
		endpoint: strings.TrimRight(serverURL, "/") + "/inference",
		httpClient: &http.Client{
			Timeout: timeout,
		},
	}, nil
}

func (client *Client) Transcribe(
	ctx context.Context,
	filename string,
	audio []byte,
) (string, error) {
	if strings.TrimSpace(filename) == "" || strings.ContainsAny(filename, "\r\n") {
		return "", errors.New("audio filename is invalid")
	}
	if len(audio) == 0 {
		return "", errors.New("audio file cannot be empty")
	}
	if len(audio) > maxAudioBytes {
		return "", fmt.Errorf("audio file exceeds the %d-byte limit", maxAudioBytes)
	}

	var body bytes.Buffer
	writer := multipart.NewWriter(&body)
	filePart, err := writer.CreateFormFile("file", filename)
	if err != nil {
		return "", fmt.Errorf("create Whisper audio upload: %w", err)
	}
	if _, err := filePart.Write(audio); err != nil {
		return "", fmt.Errorf("write Whisper audio upload: %w", err)
	}
	if err := writer.WriteField("response_format", "json"); err != nil {
		return "", fmt.Errorf("write Whisper response format: %w", err)
	}
	if err := writer.Close(); err != nil {
		return "", fmt.Errorf("finish Whisper audio upload: %w", err)
	}

	request, err := http.NewRequestWithContext(ctx, http.MethodPost, client.endpoint, &body)
	if err != nil {
		return "", fmt.Errorf("create Whisper request: %w", err)
	}
	request.Header.Set("Content-Type", writer.FormDataContentType())
	request.Header.Set("Accept", "application/json")

	response, err := client.httpClient.Do(request)
	if err != nil {
		return "", fmt.Errorf("send Whisper request: %w", err)
	}
	defer response.Body.Close()

	responseBody, err := io.ReadAll(io.LimitReader(response.Body, maxResponseBytes+1))
	if err != nil {
		return "", fmt.Errorf("read Whisper response: %w", err)
	}
	if len(responseBody) > maxResponseBytes {
		return "", errors.New("Whisper response exceeded the size limit")
	}
	if response.StatusCode < http.StatusOK || response.StatusCode >= http.StatusMultipleChoices {
		message := strings.TrimSpace(string(responseBody))
		if message == "" {
			message = http.StatusText(response.StatusCode)
		}
		return "", fmt.Errorf("Whisper server returned HTTP %d: %s", response.StatusCode, message)
	}

	var result struct {
		Text *string `json:"text"`
	}
	if err := json.Unmarshal(responseBody, &result); err != nil {
		return "", fmt.Errorf("decode Whisper response: %w", err)
	}
	if result.Text == nil {
		return "", errors.New("Whisper response did not contain text")
	}
	return *result.Text, nil
}
