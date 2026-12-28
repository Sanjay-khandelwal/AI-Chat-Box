package image

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"

	"ai-chat-box/internal/domain/llm"
)

const toolName = "generate_image"

type Tool struct {
	generator llm.ImageGenerator
}

var _ llm.ToolProvider = (*Tool)(nil)

func NewTool(generator llm.ImageGenerator) (*Tool, error) {
	if generator == nil {
		return nil, errors.New("image generator is required")
	}
	return &Tool{generator: generator}, nil
}

func (tool *Tool) ListTools(_ context.Context, userID string) ([]llm.Tool, error) {
	if strings.TrimSpace(userID) == "" {
		return nil, nil
	}
	return []llm.Tool{{
		Name:        toolName,
		Description: "Generate an image from a detailed prompt using Cloudflare Workers AI.",
		InputSchema: json.RawMessage(`{
			"type":"object",
			"properties":{
				"prompt":{"type":"string","description":"Detailed visual description of the image to generate"}
			},
			"required":["prompt"]
		}`),
	}}, nil
}

func (tool *Tool) CallTool(
	ctx context.Context,
	userID string,
	name string,
	arguments json.RawMessage,
) (llm.ToolResult, error) {
	if name != toolName {
		return llm.ToolResult{}, fmt.Errorf("unsupported image tool %q", name)
	}
	if strings.TrimSpace(userID) == "" {
		return toolError("authenticated account ID is missing"), nil
	}
	var input struct {
		Prompt string `json:"prompt"`
	}
	decoder := json.NewDecoder(bytes.NewReader(arguments))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&input); err != nil {
		return toolError("invalid image tool arguments"), nil
	}
	var trailing any
	if err := decoder.Decode(&trailing); err != io.EOF {
		return toolError("image tool arguments must contain one JSON object"), nil
	}
	if strings.TrimSpace(input.Prompt) == "" {
		return toolError("image prompt cannot be empty"), nil
	}
	image, err := tool.generator.Generate(ctx, input.Prompt)
	if err != nil {
		return toolError(err.Error()), nil
	}
	response, err := json.Marshal(map[string]string{
		"imageUrl": "/images/" + image.ID,
	})
	if err != nil {
		return llm.ToolResult{}, fmt.Errorf("encode image tool response: %w", err)
	}
	return llm.ToolResult{Response: response}, nil
}

func toolError(message string) llm.ToolResult {
	response, _ := json.Marshal(map[string]string{"error": message})
	return llm.ToolResult{Response: response, IsError: true}
}
