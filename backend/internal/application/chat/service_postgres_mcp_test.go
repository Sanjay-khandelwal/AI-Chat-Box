package chat

import (
	"context"
	"strings"
	"testing"

	googlesheetsdomain "ai-chat-box/internal/domain/googlesheets"
	"ai-chat-box/internal/domain/llm"
	postgresmcpdomain "ai-chat-box/internal/domain/postgresmcp"
)

type fakePostgresMCPAccess struct {
	configuration postgresmcpdomain.Configuration
}

func (access fakePostgresMCPAccess) Get(context.Context, string) (postgresmcpdomain.Configuration, error) {
	return access.configuration, nil
}

type fakeGoogleSheetsMCPAccess struct {
	configuration googlesheetsdomain.Configuration
}

func (access fakeGoogleSheetsMCPAccess) Enabled() bool {
	return true
}

func (access fakeGoogleSheetsMCPAccess) Get(
	context.Context,
	string,
) (googlesheetsdomain.Configuration, error) {
	return access.configuration, nil
}

func TestPreparePromptKeepsLatestUserLanguage(t *testing.T) {
	service := &service{systemPrompt: "Be helpful."}
	prompt, _, err := service.preparePrompt(context.Background(), "", "", llm.Prompt{
		Text: "Explain this in English.",
	}, nil)
	if err != nil {
		t.Fatalf("preparePrompt() error = %v", err)
	}

	for _, guidance := range []string{
		"## Response Language",
		"latest user message",
		"Do not switch languages",
	} {
		if !strings.Contains(prompt.SystemInstruction, guidance) {
			t.Errorf("response-language guidance %q was not added", guidance)
		}
	}
}

func TestPreparePromptEnablesToolsOnlyForConnectedUser(t *testing.T) {
	service := &service{
		systemPrompt: "Be helpful.",
		postgresMCP:  fakePostgresMCPAccess{configuration: postgresmcpdomain.Configuration{Connected: true}},
	}
	prompt, _, err := service.preparePrompt(context.Background(), "user-123", "", llm.Prompt{
		Text:      "Summarize my tables.",
		MCPUserID: "untrusted-value",
	}, nil)
	if err != nil {
		t.Fatalf("preparePrompt() error = %v", err)
	}
	if prompt.MCPUserID != "user-123" {
		t.Fatalf("MCPUserID = %q, want authenticated user ID", prompt.MCPUserID)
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
	if prompt.MCPUserID != "" {
		t.Fatalf("disconnected user received MCP identity %q", prompt.MCPUserID)
	}
}

func TestPreparePromptEnablesSheetsToolsForConnectedUser(t *testing.T) {
	service := &service{
		systemPrompt:    "Be helpful.",
		googleSheetsMCP: fakeGoogleSheetsMCPAccess{configuration: googlesheetsdomain.Configuration{Connected: true}},
	}
	prompt, _, err := service.preparePrompt(context.Background(), "user-123", "", llm.Prompt{
		Text: "Update my budget sheet.",
	}, nil)
	if err != nil {
		t.Fatalf("preparePrompt() error = %v", err)
	}
	if prompt.MCPUserID != "user-123" {
		t.Fatalf("MCPUserID = %q, want authenticated user ID", prompt.MCPUserID)
	}
	for _, guidance := range []string{
		"list_worksheets",
		"Markdown tables",
		"reply exactly CONFIRM",
	} {
		if !strings.Contains(prompt.SystemInstruction, guidance) {
			t.Errorf("Google Sheets guidance %q was not added to the system instruction", guidance)
		}
	}
}

func TestPendingGoogleSheetsWriteRequiresExactConfirmationContext(t *testing.T) {
	arguments := `{"spreadsheet_id":"sheet-1","sheet_name":"Sheet1","range":"A1","values":[["approved"]]}`
	message := "Review this exact change.\n" +
		pendingGoogleSheetsWritePrefix +
		`{"tool":"update_sheet_cells","arguments":` + arguments + "}\n" +
		"Reply exactly CONFIRM to apply."
	history := []llm.Message{
		{Role: llm.AssistantRole, Content: message},
		{Role: llm.UserRole, Content: "Analyze the task statuses"},
		{Role: llm.AssistantRole, Content: "There are four tasks still marked To Do."},
	}
	tool, confirmedArguments := pendingGoogleSheetsWrite(history)
	if tool != "update_sheet_cells" || string(confirmedArguments) != arguments {
		t.Fatalf("pending confirmation after an intervening analysis = %q %s", tool, confirmedArguments)
	}

	newArguments := `{"spreadsheet_id":"sheet-1","sheet_name":"Sheet1","range":"A1","values":[["completed"]]}`
	newMessage := "Review this exact change.\n" +
		pendingGoogleSheetsWritePrefix +
		`{"tool":"update_sheet_cells","arguments":` + newArguments + "}\n"
	history = append(history, llm.Message{Role: llm.AssistantRole, Content: newMessage})
	tool, confirmedArguments = pendingGoogleSheetsWrite(history)
	if tool != "update_sheet_cells" || string(confirmedArguments) != newArguments {
		t.Fatalf("pending confirmation did not select the newest operation: %q %s", tool, confirmedArguments)
	}

	consumedHistory := []llm.Message{
		{Role: llm.AssistantRole, Content: newMessage},
		{Role: llm.UserRole, Content: "CONFIRM"},
		{Role: llm.AssistantRole, Content: "The spreadsheet was updated."},
	}
	if tool, _ := pendingGoogleSheetsWrite(consumedHistory); tool != "" {
		t.Fatalf("pendingGoogleSheetsWrite() reused a confirmed operation %q", tool)
	}

	if tool, _ := pendingGoogleSheetsWrite([]llm.Message{{
		Role: llm.UserRole, Content: message,
	}}); tool != "" {
		t.Fatalf("pendingGoogleSheetsWrite() accepted user-supplied marker with tool %q", tool)
	}
}
