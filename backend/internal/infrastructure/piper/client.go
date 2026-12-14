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
	"regexp"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

const (
	defaultRequestTimeout = 2 * time.Minute
	maximumTextBytes      = 32 << 10
	maximumAudioBytes     = 10 << 20
)

type Client struct {
	endpoint   string
	voice      string
	voices     map[string]struct{}
	httpClient *http.Client
}

var (
	codeFencePattern       = regexp.MustCompile("(?s)```[^\\n]*\\n.*?```")
	markdownLinkPattern    = regexp.MustCompile(`!?\[([^\]]*)\]\([^)]*\)`)
	markdownHeadingPattern = regexp.MustCompile(`(?m)^[ \t]*#{1,6}[ \t]*`)
	markdownQuotePattern   = regexp.MustCompile(`(?m)^[ \t]*>[ \t]*`)
	markdownListPattern    = regexp.MustCompile(`(?m)^[ \t]*(?:[-+*][ \t]+|\d+[.)][ \t]+)`)
	horizontalRulePattern  = regexp.MustCompile(`(?m)^[ \t]*(?:[-*_]){3,}[ \t]*$`)
	markdownSymbolPattern  = regexp.MustCompile("[*_~`#]")
)

func cleanSpeechText(text string) string {
	text = strings.TrimSpace(text)
	text = codeFencePattern.ReplaceAllString(text, " ")
	text = markdownLinkPattern.ReplaceAllString(text, "$1")
	text = markdownHeadingPattern.ReplaceAllString(text, "")
	text = markdownQuotePattern.ReplaceAllString(text, "")
	text = markdownListPattern.ReplaceAllString(text, "")
	text = horizontalRulePattern.ReplaceAllString(text, " ")

	var cleaned strings.Builder
	for _, character := range text {
		switch {
		case unicode.IsLetter(character),
			unicode.IsDigit(character),
			unicode.IsSpace(character),
			strings.ContainsRune(".,!?;:'\"()-", character):
			cleaned.WriteRune(character)
		}
	}
	text = markdownSymbolPattern.ReplaceAllString(cleaned.String(), "")
	text = strings.Join(strings.Fields(text), " ")
	text = strings.TrimSpace(text)
	if !utf8.ValidString(text) {
		return ""
	}
	return text
}

func NewClient(serverURL, voice string, timeout time.Duration, availableVoices ...string) (*Client, error) {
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
	voices := map[string]struct{}{voice: {}}
	for _, availableVoice := range availableVoices {
		availableVoice = strings.TrimSpace(availableVoice)
		if availableVoice == "" || strings.ContainsAny(availableVoice, "\r\n/\\") {
			return nil, errors.New("Piper voice must be a voice name")
		}
		voices[availableVoice] = struct{}{}
	}
	if timeout <= 0 {
		timeout = defaultRequestTimeout
	}

	return &Client{
		endpoint: strings.TrimRight(serverURL, "/") + "/synthesize",
		voice:    voice,
		voices:   voices,
		httpClient: &http.Client{
			Timeout: timeout,
		},
	}, nil
}

func (client *Client) Synthesize(ctx context.Context, text string) ([]byte, error) {
	return client.SynthesizeVoice(ctx, text, client.voice)
}

func (client *Client) SynthesizeVoice(ctx context.Context, text, voice string) ([]byte, error) {
	text = cleanSpeechText(text)
	if text == "" {
		return nil, errors.New("speech text cannot be empty")
	}
	if len(text) > maximumTextBytes {
		return nil, fmt.Errorf("speech text exceeds the %d-byte limit", maximumTextBytes)
	}
	if _, ok := client.voices[voice]; !ok {
		return nil, fmt.Errorf("Piper voice %q is not available", voice)
	}

	body, err := json.Marshal(struct {
		Text  string `json:"text"`
		Voice string `json:"voice"`
	}{Text: text, Voice: voice})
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
