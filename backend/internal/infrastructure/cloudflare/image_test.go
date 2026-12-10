package cloudflare

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestGenerateImage(t *testing.T) {
	wantImage := []byte("mock jpeg image")
	encodedImage := base64.StdEncoding.EncodeToString(wantImage)
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		if request.Method != http.MethodPost {
			t.Errorf("method = %q, want POST", request.Method)
		}
		if request.URL.Path != "/client/v4/accounts/test-account/ai/run/@cf/black-forest-labs/flux-1-schnell" {
			t.Errorf("path = %q", request.URL.Path)
		}
		if request.Header.Get("Authorization") != "Bearer test-token" {
			t.Errorf("authorization header = %q, want bearer token", request.Header.Get("Authorization"))
		}
		if request.Header.Get("Content-Type") != "application/json" {
			t.Errorf("content type = %q, want application/json", request.Header.Get("Content-Type"))
		}

		var payload map[string]string
		if err := json.NewDecoder(request.Body).Decode(&payload); err != nil {
			t.Fatalf("decode request: %v", err)
		}
		if payload["prompt"] != "a red fox" {
			t.Errorf("prompt = %q, want a red fox", payload["prompt"])
		}

		writer.Header().Set("Content-Type", "application/json")
		_, _ = fmt.Fprintf(writer, `{"result":{"image":%q},"success":true,"errors":[]}`, encodedImage)
	}))
	defer server.Close()

	generator := newTestGenerator(server, "test-account", "test-token")
	image, err := generator.Generate(context.Background(), " a red fox ")
	if err != nil {
		t.Fatalf("Generate() error = %v", err)
	}
	if image.ContentType != "image/jpeg" {
		t.Errorf("content type = %q, want image/jpeg", image.ContentType)
	}
	if string(image.Data) != string(wantImage) {
		t.Errorf("image data = %q, want %q", image.Data, wantImage)
	}
	stored, ok := generator.Image(image.ID)
	if !ok || string(stored.Data) != string(wantImage) {
		t.Fatalf("Image(%q) = (%+v, %t), want generated image", image.ID, stored, ok)
	}
}

func TestGenerateImageProviderErrors(t *testing.T) {
	tests := []struct {
		name       string
		status     int
		apiMessage string
	}{
		{name: "invalid request", status: http.StatusBadRequest, apiMessage: "Invalid prompt"},
		{name: "authentication failure", status: http.StatusUnauthorized, apiMessage: "Invalid API token"},
		{name: "permission denied", status: http.StatusForbidden, apiMessage: "Workers AI permission required"},
		{name: "rate limited", status: http.StatusTooManyRequests, apiMessage: "Rate limit exceeded"},
		{name: "server failure", status: http.StatusInternalServerError, apiMessage: "Workers AI unavailable"},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, _ *http.Request) {
				writer.Header().Set("Content-Type", "application/json")
				writer.WriteHeader(test.status)
				_, _ = fmt.Fprintf(
					writer,
					`{"success":false,"errors":[{"code":%d,"message":%q}]}`,
					test.status,
					test.apiMessage,
				)
			}))
			defer server.Close()

			generator := newTestGenerator(server, "test-account", "test-token")
			_, err := generator.Generate(context.Background(), "a red fox")
			if err == nil || !strings.Contains(err.Error(), test.apiMessage) {
				t.Fatalf("Generate() error = %v, want %q", err, test.apiMessage)
			}
			if !strings.Contains(err.Error(), fmt.Sprintf("HTTP %d", test.status)) {
				t.Errorf("Generate() error = %v, want HTTP status %d", err, test.status)
			}
		})
	}
}

func TestGenerateImageRejectsEmptyOrInvalidImage(t *testing.T) {
	tests := []struct {
		name  string
		image string
		want  string
	}{
		{name: "empty", image: "", want: "empty image"},
		{name: "invalid base64", image: "%%%", want: "decode Cloudflare base64 image"},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, _ *http.Request) {
				writer.Header().Set("Content-Type", "application/json")
				_, _ = fmt.Fprintf(writer, `{"result":{"image":%q},"success":true}`, test.image)
			}))
			defer server.Close()

			generator := newTestGenerator(server, "test-account", "test-token")
			_, err := generator.Generate(context.Background(), "a red fox")
			if err == nil || !strings.Contains(err.Error(), test.want) {
				t.Fatalf("Generate() error = %v, want %q", err, test.want)
			}
		})
	}
}

func TestGenerateImageRequiresConfiguration(t *testing.T) {
	tests := []struct {
		name      string
		accountID string
		apiToken  string
		want      string
	}{
		{name: "missing account ID", apiToken: "test-token", want: "CLOUDFLARE_ACCOUNT_ID"},
		{name: "missing API token", accountID: "test-account", want: "CLOUDFLARE_API_TOKEN"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			generator := NewImageGenerator(test.accountID, test.apiToken, defaultImageModel, time.Second)
			_, err := generator.Generate(context.Background(), "a red fox")
			if err == nil || !strings.Contains(err.Error(), test.want) {
				t.Fatalf("Generate() error = %v, want %q", err, test.want)
			}
		})
	}
}

func TestGenerateImageRejectsEmptyPrompt(t *testing.T) {
	generator := NewImageGenerator("test-account", "test-token", defaultImageModel, time.Second)
	if _, err := generator.Generate(context.Background(), "  "); err == nil ||
		!strings.Contains(err.Error(), "prompt cannot be empty") {
		t.Fatalf("Generate() error = %v, want empty-prompt error", err)
	}
}

func TestGenerateImageHonorsContextTimeout(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, _ *http.Request) {
		time.Sleep(100 * time.Millisecond)
	}))
	defer server.Close()

	generator := newTestGenerator(server, "test-account", "test-token")
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	_, err := generator.Generate(ctx, "a red fox")
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("Generate() error = %v, want context deadline exceeded", err)
	}
}

func TestGenerateImageHonorsContextCancellation(t *testing.T) {
	generator := NewImageGenerator("test-account", "test-token", defaultImageModel, time.Second)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, err := generator.Generate(ctx, "a red fox")
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("Generate() error = %v, want context canceled", err)
	}
}

func newTestGenerator(server *httptest.Server, accountID, apiToken string) *ImageGenerator {
	generator := NewImageGenerator(accountID, apiToken, defaultImageModel, time.Second)
	generator.baseURL = server.URL
	generator.client = server.Client()
	return generator
}
