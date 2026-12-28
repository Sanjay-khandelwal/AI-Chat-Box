package image

import (
	"context"
	"encoding/json"
	"testing"

	"ai-chat-box/internal/domain/llm"
)

type fakeImageGenerator struct {
	prompt string
}

func (generator *fakeImageGenerator) Generate(_ context.Context, prompt string) (llm.GeneratedImage, error) {
	generator.prompt = prompt
	return llm.GeneratedImage{ID: "image-123", ContentType: "image/jpeg", Data: []byte{1}}, nil
}

func (*fakeImageGenerator) Image(string) (llm.GeneratedImage, bool) {
	return llm.GeneratedImage{}, false
}

func TestToolCallsCloudflareThroughStructuredPrompt(t *testing.T) {
	generator := &fakeImageGenerator{}
	tool, err := NewTool(generator)
	if err != nil {
		t.Fatalf("NewTool() error = %v", err)
	}
	result, err := tool.CallTool(
		context.Background(),
		"user-1",
		toolName,
		json.RawMessage(`{"prompt":"A blue mountain at sunrise"}`),
	)
	if err != nil {
		t.Fatalf("CallTool() error = %v", err)
	}
	if result.IsError {
		t.Fatalf("CallTool() returned error result: %s", result.Response)
	}
	if generator.prompt != "A blue mountain at sunrise" {
		t.Fatalf("image prompt = %q", generator.prompt)
	}
	if string(result.Response) != `{"imageUrl":"/images/image-123"}` {
		t.Fatalf("tool response = %s", result.Response)
	}
}
