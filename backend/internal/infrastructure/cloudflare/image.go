package cloudflare

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"ai-chat-box/internal/domain/llm"
)

const (
	defaultImageModel           = "@cf/black-forest-labs/flux-1-schnell"
	defaultCloudflareAPIURL     = "https://api.cloudflare.com"
	maxPromptCharacters         = 2048
	maxImageBytes               = 16 << 20
	maxCloudflareResponseBytes  = 24 << 20
	maxCloudflareErrorBodyBytes = 8 << 10
)

type ImageGenerator struct {
	accountID string
	apiToken  string
	model     string
	baseURL   string
	client    *http.Client

	mu     sync.RWMutex
	images map[string]llm.GeneratedImage
	nextID uint64
}

type imageRunResponse struct {
	Success *bool `json:"success"`
	Result  struct {
		Image string `json:"image"`
	} `json:"result"`
	Errors []struct {
		Code    int    `json:"code"`
		Message string `json:"message"`
	} `json:"errors"`
}

var _ llm.ImageGenerator = (*ImageGenerator)(nil)

func NewImageGenerator(accountID, apiToken, model string, timeout time.Duration) *ImageGenerator {
	model = strings.TrimSpace(model)
	if model == "" {
		model = defaultImageModel
	}
	if timeout <= 0 {
		timeout = 30 * time.Second
	}
	return &ImageGenerator{
		accountID: strings.TrimSpace(accountID),
		apiToken:  strings.TrimSpace(apiToken),
		model:     model,
		baseURL:   defaultCloudflareAPIURL,
		client:    &http.Client{Timeout: timeout},
		images:    make(map[string]llm.GeneratedImage),
	}
}

func (generator *ImageGenerator) Generate(
	ctx context.Context,
	prompt string,
) (llm.GeneratedImage, error) {
	if generator.accountID == "" {
		return llm.GeneratedImage{}, errors.New("CLOUDFLARE_ACCOUNT_ID is required for image generation")
	}
	if generator.apiToken == "" {
		return llm.GeneratedImage{}, errors.New("CLOUDFLARE_API_TOKEN is required for image generation")
	}
	if generator.model == "" {
		return llm.GeneratedImage{}, errors.New("CLOUDFLARE_IMAGE_MODEL is required for image generation")
	}
	prompt = strings.TrimSpace(prompt)
	if prompt == "" {
		return llm.GeneratedImage{}, errors.New("image prompt cannot be empty")
	}
	if utf8.RuneCountInString(prompt) > maxPromptCharacters {
		return llm.GeneratedImage{}, fmt.Errorf("image prompt cannot exceed %d characters", maxPromptCharacters)
	}

	requestBody, err := json.Marshal(map[string]string{"prompt": prompt})
	if err != nil {
		return llm.GeneratedImage{}, fmt.Errorf("encode Cloudflare image request: %w", err)
	}
	request, err := http.NewRequestWithContext(
		ctx,
		http.MethodPost,
		generator.endpoint(),
		bytes.NewReader(requestBody),
	)
	if err != nil {
		return llm.GeneratedImage{}, fmt.Errorf("create Cloudflare image request: %w", err)
	}
	request.Header.Set("Authorization", "Bearer "+generator.apiToken)
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Accept", "application/json")

	response, err := generator.client.Do(request)
	if err != nil {
		return llm.GeneratedImage{}, fmt.Errorf("send Cloudflare image request: %w", err)
	}
	defer response.Body.Close()

	body, err := io.ReadAll(io.LimitReader(response.Body, maxCloudflareResponseBytes+1))
	if err != nil {
		return llm.GeneratedImage{}, fmt.Errorf("read Cloudflare image response: %w", err)
	}
	if len(body) > maxCloudflareResponseBytes {
		return llm.GeneratedImage{}, errors.New("Cloudflare image response exceeded the size limit")
	}
	if response.StatusCode < http.StatusOK || response.StatusCode >= http.StatusMultipleChoices {
		return llm.GeneratedImage{}, cloudflareResponseError(response.StatusCode, body)
	}

	var result imageRunResponse
	if err := json.Unmarshal(body, &result); err != nil {
		return llm.GeneratedImage{}, fmt.Errorf("decode Cloudflare image response: %w", err)
	}
	if result.Success != nil && !*result.Success {
		return llm.GeneratedImage{}, cloudflareResponseError(response.StatusCode, body)
	}
	if result.Result.Image == "" {
		return llm.GeneratedImage{}, errors.New("Cloudflare returned an empty image")
	}

	imageData, err := base64.StdEncoding.DecodeString(result.Result.Image)
	if err != nil {
		return llm.GeneratedImage{}, fmt.Errorf("decode Cloudflare base64 image: %w", err)
	}
	if len(imageData) == 0 {
		return llm.GeneratedImage{}, errors.New("Cloudflare returned an empty image")
	}
	if len(imageData) > maxImageBytes {
		return llm.GeneratedImage{}, errors.New("generated image exceeded the size limit")
	}

	generator.mu.Lock()
	generator.nextID++
	id := fmt.Sprintf("%d-%d", time.Now().Unix(), generator.nextID)
	image := llm.GeneratedImage{
		ID:          id,
		ContentType: "image/jpeg",
		Data:        imageData,
	}
	generator.images[id] = image
	generator.mu.Unlock()
	return image, nil
}

func (generator *ImageGenerator) Image(id string) (llm.GeneratedImage, bool) {
	generator.mu.RLock()
	image, ok := generator.images[id]
	generator.mu.RUnlock()
	return image, ok
}

func (generator *ImageGenerator) endpoint() string {
	return strings.TrimRight(generator.baseURL, "/") +
		"/client/v4/accounts/" + url.PathEscape(generator.accountID) +
		"/ai/run/" + escapeModelPath(generator.model)
}

func escapeModelPath(model string) string {
	parts := strings.Split(model, "/")
	for index, part := range parts {
		parts[index] = url.PathEscape(part)
	}
	return strings.Join(parts, "/")
}

func cloudflareResponseError(status int, body []byte) error {
	var response imageRunResponse
	if err := json.Unmarshal(body, &response); err == nil && len(response.Errors) > 0 {
		messages := make([]string, 0, len(response.Errors))
		for _, apiError := range response.Errors {
			message := strings.TrimSpace(apiError.Message)
			if message == "" {
				continue
			}
			if apiError.Code != 0 {
				message = fmt.Sprintf("%d: %s", apiError.Code, message)
			}
			messages = append(messages, message)
		}
		if len(messages) > 0 {
			return fmt.Errorf(
				"Cloudflare Workers AI returned HTTP %d: %s",
				status,
				strings.Join(messages, "; "),
			)
		}
	}

	message := strings.TrimSpace(string(body))
	if len(message) > maxCloudflareErrorBodyBytes {
		message = message[:maxCloudflareErrorBodyBytes]
	}
	if message == "" {
		message = http.StatusText(status)
	}
	return fmt.Errorf("Cloudflare Workers AI returned HTTP %d: %s", status, message)
}
