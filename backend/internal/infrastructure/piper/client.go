package piper

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"net/url"
	"strings"
	"time"
)

const (
	defaultRequestTimeout = 2 * time.Minute
	maximumTextBytes      = 32 << 10
	maximumAudioBytes     = 10 << 20
)

type Client struct {
	endpoint   string
	voice      string
	httpClient *http.Client
}

func NewClient(serverURL, voice string, timeout time.Duration) (*Client, error) {
	serverURL = strings.TrimSpace(serverURL)
	parsedURL, err := url.Parse(serverURL)
	if err != nil ||
		(parsedURL.Scheme != "http" && parsedURL.Scheme != "https") ||
		parsedURL.Host == "" ||
		parsedURL.User != nil ||
		parsedURL.RawQuery != "" ||
		parsedURL.Fragment != "" {
		return nil, errors.New("Piper server URL must be an HTTP(S) URL without credentials or query parameters")
	}
	voice = strings.TrimSpace(voice)
	if voice == "" || strings.ContainsAny(voice, "\r\n/\\") {
		return nil, errors.New("Piper voice must be a voice name")
	}
	if timeout <= 0 {
		timeout = defaultRequestTimeout
	}

	return &Client{
		endpoint: strings.TrimRight(serverURL, "/") + "/synthesize",
		voice:    voice,
		httpClient: &http.Client{
			Timeout: timeout,
		},
	}, nil
}

func (client *Client) Synthesize(ctx context.Context, text string) ([]byte, error) {
	text = strings.TrimSpace(text)
	if text == "" {
		return nil, errors.New("speech text cannot be empty")
	}
	if len(text) > maximumTextBytes {
		return nil, fmt.Errorf("speech text exceeds the %d-byte limit", maximumTextBytes)
	}

	body, err := json.Marshal(struct {
		Text  string `json:"text"`
		Voice string `json:"voice"`
	}{Text: text, Voice: client.voice})
	if err != nil {
		return nil, fmt.Errorf("encode Piper request: %w", err)
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, client.endpoint, bytes.NewReader(body))
	if err != nil {
		return nil, fmt.Errorf("create Piper request: %w", err)
	}
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Accept", "audio/wav")

	response, err := client.httpClient.Do(request)
	if err != nil {
		return nil, fmt.Errorf("send Piper request: %w", err)
	}
	defer response.Body.Close()

	responseBody, err := io.ReadAll(io.LimitReader(response.Body, maximumAudioBytes+1))
	if err != nil {
		return nil, fmt.Errorf("read Piper response: %w", err)
	}
	if len(responseBody) > maximumAudioBytes {
		return nil, errors.New("Piper response exceeded the audio size limit")
	}
	if response.StatusCode < http.StatusOK || response.StatusCode >= http.StatusMultipleChoices {
		message := strings.TrimSpace(string(responseBody))
		if message == "" {
			message = http.StatusText(response.StatusCode)
		}
		return nil, fmt.Errorf("Piper server returned HTTP %d: %s", response.StatusCode, message)
	}

	contentType, _, err := mime.ParseMediaType(response.Header.Get("Content-Type"))
	if err != nil || contentType != "audio/wav" {
		return nil, fmt.Errorf("Piper server returned an unexpected content type %q", response.Header.Get("Content-Type"))
	}
	if len(responseBody) == 0 {
		return nil, errors.New("Piper server returned empty audio")
	}
	return responseBody, nil
}
