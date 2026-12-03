package chat

import (
	"context"
	"testing"

	"ai-chat-box/internal/domain/llm"
	postgresmcpdomain "ai-chat-box/internal/domain/postgresmcp"
)

type fakePostgresMCPAccess struct {
	configuration postgresmcpdomain.Configuration
}

func (access fakePostgresMCPAccess) Get(context.Context, string) (postgresmcpdomain.Configuration, error) {
	return access.configuration, nil
}

func TestPreparePromptEnablesToolsOnlyForConnectedUser(t *testing.T) {
	service := &service{
		systemPrompt: "Be helpful.",
		postgresMCP:  fakePostgresMCPAccess{configuration: postgresmcpdomain.Configuration{Connected: true}},
	}
	prompt, _, err := service.preparePrompt(context.Background(), "user-123", "", llm.Prompt{
		Text:              "Summarize my tables.",
		PostgresMCPUserID: "untrusted-value",
	}, nil)
	if err != nil {
		t.Fatalf("preparePrompt() error = %v", err)
	}
	if prompt.PostgresMCPUserID != "user-123" {
		t.Fatalf("PostgresMCPUserID = %q, want authenticated user ID", prompt.PostgresMCPUserID)
	}
	if prompt.SystemInstruction == "Be helpful." {
		t.Fatal("connected-user instruction did not mention read-only MCP tools")
	}

	service.postgresMCP = fakePostgresMCPAccess{}
	prompt, _, err = service.preparePrompt(context.Background(), "user-123", "", llm.Prompt{
		Text: "Summarize my tables.",
	}, nil)
	if err != nil {
		t.Fatalf("preparePrompt() for disconnected user error = %v", err)
	}
	if prompt.PostgresMCPUserID != "" {
		t.Fatalf("disconnected user received MCP identity %q", prompt.PostgresMCPUserID)
	}
}
