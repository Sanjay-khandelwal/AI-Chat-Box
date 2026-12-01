package chat

import (
	"context"
	"errors"
	"strings"
	"testing"

	conversationdomain "ai-chat-box/internal/domain/conversation"
	"ai-chat-box/internal/domain/document"
	"ai-chat-box/internal/domain/llm"
)

type responderStub struct {
	prompt    llm.Prompt
	response  llm.Response
	err       error
	callCount int
}

type documentContextStub struct {
	sources []document.Source
	err     error
}

type conversationStoreStub struct {
	conversation conversationdomain.Conversation
	messages     []conversationdomain.Message
	err          error
}

func (stub *conversationStoreStub) Get(context.Context, string, string) (conversationdomain.Conversation, error) {
	return stub.conversation, stub.err
}

func (stub *conversationStoreStub) AddMessage(
	_ context.Context,
	_, _ string,
	message conversationdomain.Message,
) error {
	if stub.err != nil {
		return stub.err
	}
	stub.messages = append(stub.messages, message)
	return nil
}

func (stub documentContextStub) Process(context.Context, []document.Upload) ([]document.Source, error) {
	return stub.sources, stub.err
}

func (stub *responderStub) Respond(_ context.Context, prompt llm.Prompt) (llm.Response, error) {
	stub.callCount++
	stub.prompt = prompt
	return stub.response, stub.err
}

func (stub *responderStub) Stream(_ context.Context, prompt llm.Prompt, onChunk func(string) error) (llm.Response, error) {
	stub.callCount++
	stub.prompt = prompt
	if stub.response.Text != "" {
		if err := onChunk(stub.response.Text); err != nil {
			return llm.Response{}, err
		}
	}
	return stub.response, stub.err
}

func TestServiceSendTrimsMessage(t *testing.T) {
	responder := &responderStub{response: llm.Response{Text: "hello"}}
	service := NewService(responder, "Be concise.", nil, nil)

	response, err := service.Send(context.Background(), llm.Prompt{Text: "  hi there \n"}, nil)
	if err != nil {
		t.Fatalf("Send() error = %v", err)
	}
	if response.Text != "hello" {
		t.Errorf("Send() = %q, want hello", response.Text)
	}
	if responder.prompt.Text != "hi there" {
		t.Errorf("prompt = %q, want %q", responder.prompt.Text, "hi there")
	}
	if responder.prompt.SystemInstruction != "Be concise." {
		t.Errorf("system instruction = %q, want %q", responder.prompt.SystemInstruction, "Be concise.")
	}
}

func TestServiceSendAddsDocumentContextAndReturnsCitedReferences(t *testing.T) {
	responder := &responderStub{response: llm.Response{Text: "The service uses Go [D1]."}}
	documents := documentContextStub{sources: []document.Source{
		{ID: "D1", Name: "architecture.md", Location: "document", Text: "The service uses Go."},
		{ID: "D2", Name: "api.pdf", Location: "page 2", Text: "The API is versioned."},
	}}
	service := NewService(responder, "Use document context.", documents, nil)

	response, err := service.Send(context.Background(), llm.Prompt{Text: "What language?"}, []document.Upload{
		{Name: "architecture.md", Content: []byte("ignored by the test extractor")},
	})
	if err != nil {
		t.Fatalf("Send() error = %v", err)
	}
	if !strings.Contains(responder.prompt.Text, "The service uses Go.") {
		t.Errorf("prompt text does not include document context: %q", responder.prompt.Text)
	}
	if len(responder.prompt.Sources) != 2 {
		t.Fatalf("prompt sources = %d, want 2", len(responder.prompt.Sources))
	}
	if len(response.References) != 1 || response.References[0].ID != "D1" {
		t.Errorf("references = %#v, want only D1", response.References)
	}
}

func TestServiceStreamReturnsCitationsAfterStreaming(t *testing.T) {
	responder := &responderStub{response: llm.Response{Text: "Design details [D1]."}}
	documents := documentContextStub{sources: []document.Source{
		{ID: "D1", Name: "architecture.md", Location: "document", Text: "Design details."},
	}}
	service := NewService(responder, "Use document context.", documents, nil)
	var streamed strings.Builder

	response, err := service.Stream(
		context.Background(),
		llm.Prompt{Text: "Summarize"},
		[]document.Upload{{Name: "architecture.md"}},
		func(chunk string) error {
			streamed.WriteString(chunk)
			return nil
		},
	)
	if err != nil {
		t.Fatalf("Stream() error = %v", err)
	}
	if streamed.String() != response.Text {
		t.Errorf("streamed text = %q, response text = %q", streamed.String(), response.Text)
	}
	if len(response.References) != 1 || response.References[0].ID != "D1" {
		t.Errorf("references = %#v, want D1", response.References)
	}
}

func TestServiceSendRejectsEmptyMessageWithoutCallingResponder(t *testing.T) {
	responder := &responderStub{}
	service := NewService(responder, "", nil, nil)

	_, err := service.Send(context.Background(), llm.Prompt{Text: " \t "}, nil)
	if !errors.Is(err, ErrEmptyMessage) {
		t.Fatalf("Send() error = %v, want ErrEmptyMessage", err)
	}
	if responder.callCount != 0 {
		t.Errorf("responder calls = %d, want 0", responder.callCount)
	}
}

func TestServiceStreamInConversationUsesStoredHistoryAndAppendsBothMessages(t *testing.T) {
	responder := &responderStub{response: llm.Response{Text: "Here is the follow-up."}}
	store := &conversationStoreStub{conversation: conversationdomain.Conversation{
		ID: "conversation-1",
		Messages: []conversationdomain.Message{
			{Role: conversationdomain.UserRole, Content: "First question"},
			{Role: conversationdomain.AssistantRole, Content: "First answer"},
			{Role: conversationdomain.AssistantRole, Content: "unfinished", Incomplete: true},
		},
	}}
	service := NewService(responder, "", nil, store)

	response, err := service.StreamInConversation(
		context.Background(),
		"user-1",
		"conversation-1",
		llm.Prompt{Text: "Follow-up"},
		nil,
		func(string) error { return nil },
	)
	if err != nil {
		t.Fatalf("StreamInConversation() error = %v", err)
	}
	if response.Text != "Here is the follow-up." {
		t.Errorf("response text = %q", response.Text)
	}
	if len(responder.prompt.History) != 2 ||
		responder.prompt.History[0].Content != "First question" ||
		responder.prompt.History[1].Content != "First answer" {
		t.Errorf("prompt history = %#v", responder.prompt.History)
	}
	if len(store.messages) != 2 ||
		store.messages[0].Role != conversationdomain.UserRole ||
		store.messages[0].Content != "Follow-up" ||
		store.messages[1].Role != conversationdomain.AssistantRole ||
		store.messages[1].Content != response.Text {
		t.Errorf("stored messages = %#v", store.messages)
	}
}

func TestServiceStreamInConversationStoresPartialAssistantResponse(t *testing.T) {
	responder := &responderStub{
		response: llm.Response{Text: "partial reply"},
		err:      errors.New("upstream disconnected"),
	}
	store := &conversationStoreStub{conversation: conversationdomain.Conversation{ID: "conversation-1"}}
	service := NewService(responder, "", nil, store)

	_, err := service.StreamInConversation(
		context.Background(),
		"user-1",
		"conversation-1",
		llm.Prompt{Text: "Question"},
		nil,
		func(string) error { return nil },
	)
	if err == nil {
		t.Fatal("StreamInConversation() error = nil, want upstream error")
	}
	if len(store.messages) != 2 ||
		store.messages[0].Role != conversationdomain.UserRole ||
		store.messages[1].Role != conversationdomain.AssistantRole ||
		!store.messages[1].Incomplete ||
		store.messages[1].Content != "partial reply" {
		t.Errorf("stored messages = %#v, want user and partial assistant messages", store.messages)
	}
}

func TestServiceRejectsConversationThatCannotFitBothMessages(t *testing.T) {
	responder := &responderStub{}
	store := &conversationStoreStub{
		conversation: conversationdomain.Conversation{
			ID:       "conversation-1",
			Messages: make([]conversationdomain.Message, conversationdomain.MaxMessages-1),
		},
	}
	service := NewService(responder, "", nil, store)

	_, err := service.StreamInConversation(
		context.Background(),
		"user-1",
		"conversation-1",
		llm.Prompt{Text: "Question"},
		nil,
		func(string) error { return nil },
	)
	if !errors.Is(err, conversationdomain.ErrMessageLimit) {
		t.Fatalf("StreamInConversation() error = %v, want ErrMessageLimit", err)
	}
	if responder.callCount != 0 || len(store.messages) != 0 {
		t.Errorf("responder calls = %d, stored messages = %d; want no side effects", responder.callCount, len(store.messages))
	}
}
