package chat

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"

	conversationdomain "ai-chat-box/internal/domain/conversation"
	"ai-chat-box/internal/domain/document"
	"ai-chat-box/internal/domain/llm"
)

var ErrEmptyMessage = errors.New("message cannot be empty")

type Service interface {
	Send(context.Context, llm.Prompt, []document.Upload) (llm.Response, error)
	Stream(context.Context, llm.Prompt, []document.Upload, func(string) error) (llm.Response, error)
	StreamInConversation(context.Context, string, string, llm.Prompt, []document.Upload, func(string) error) (llm.Response, error)
}

type documentContext interface {
	Process(context.Context, string, string, []document.Upload) ([]document.Source, error)
}

type conversationStore interface {
	Get(context.Context, string, string) (conversationdomain.Conversation, error)
	AddMessage(context.Context, string, string, conversationdomain.Message) error
}

const (
	maxHistoryMessages   = 20
	maxHistoryCharacters = 64_000
)

type service struct {
	responder       llm.Responder
	systemPrompt    string
	documentContext documentContext
	conversations   conversationStore
}

var _ Service = (*service)(nil)

func NewService(
	responder llm.Responder,
	systemPrompt string,
	documentContext documentContext,
	conversations conversationStore,
) Service {
	return &service{
		responder:       responder,
		systemPrompt:    systemPrompt,
		documentContext: documentContext,
		conversations:   conversations,
	}
}

func (service *service) Send(ctx context.Context, prompt llm.Prompt, uploads []document.Upload) (llm.Response, error) {
	prompt, sources, err := service.preparePrompt(ctx, "", prompt, uploads)
	if err != nil {
		return llm.Response{}, err
	}
	return service.generate(ctx, prompt, sources)
}

func (service *service) Stream(
	ctx context.Context,
	prompt llm.Prompt,
	uploads []document.Upload,
	onChunk func(string) error,
) (llm.Response, error) {
	prompt, sources, err := service.preparePrompt(ctx, "", prompt, uploads)
	if err != nil {
		return llm.Response{}, err
	}
	return service.streamPrepared(ctx, prompt, sources, onChunk)
}

func (service *service) StreamInConversation(
	ctx context.Context,
	userID string,
	conversationID string,
	prompt llm.Prompt,
	uploads []document.Upload,
	onChunk func(string) error,
) (llm.Response, error) {
	prompt, sources, message, err := service.prepareConversationPrompt(ctx, userID, conversationID, prompt, uploads)
	if err != nil {
		return llm.Response{}, err
	}
	if err := service.conversations.AddMessage(ctx, userID, conversationID, message); err != nil {
		return llm.Response{}, fmt.Errorf("store user message: %w", err)
	}

	var partial strings.Builder
	response, streamErr := service.streamPrepared(ctx, prompt, sources, func(text string) error {
		partial.WriteString(text)
		return onChunk(text)
	})
	if streamErr != nil {
		if partial.Len() > 0 {
			if storeErr := service.conversations.AddMessage(ctx, userID, conversationID, conversationdomain.Message{
				Role:       conversationdomain.AssistantRole,
				Content:    partial.String(),
				Incomplete: true,
			}); storeErr != nil {
				return llm.Response{}, errors.Join(streamErr, fmt.Errorf("store partial assistant message: %w", storeErr))
			}
		}
		return llm.Response{}, streamErr
	}
	if err := service.conversations.AddMessage(ctx, userID, conversationID, conversationdomain.Message{
		Role:       conversationdomain.AssistantRole,
		Content:    response.Text,
		References: response.References,
	}); err != nil {
		return llm.Response{}, fmt.Errorf("store assistant message: %w", err)
	}
	return response, nil
}

func (service *service) prepareConversationPrompt(
	ctx context.Context,
	userID string,
	conversationID string,
	prompt llm.Prompt,
	uploads []document.Upload,
) (llm.Prompt, []llm.Source, conversationdomain.Message, error) {
	if service.conversations == nil {
		return llm.Prompt{}, nil, conversationdomain.Message{}, errors.New("conversation storage is not configured")
	}
	userMessage := strings.TrimSpace(prompt.Text)
	if userMessage == "" {
		return llm.Prompt{}, nil, conversationdomain.Message{}, ErrEmptyMessage
	}
	conversation, err := service.conversations.Get(ctx, userID, conversationID)
	if err != nil {
		return llm.Prompt{}, nil, conversationdomain.Message{}, fmt.Errorf("load conversation context: %w", err)
	}
	if len(conversation.Messages)+2 > conversationdomain.MaxMessages {
		return llm.Prompt{}, nil, conversationdomain.Message{}, conversationdomain.ErrMessageLimit
	}
	prompt.History = historyFromMessages(conversation.Messages)
	prompt, sources, err := service.preparePrompt(ctx, userID, prompt, uploads)
	if err != nil {
		return llm.Prompt{}, nil, conversationdomain.Message{}, err
	}
	attachments := make([]string, 0, len(uploads))
	for _, upload := range uploads {
		attachments = append(attachments, upload.Name)
	}
	return prompt, sources, conversationdomain.Message{
		Role:        conversationdomain.UserRole,
		Content:     userMessage,
		Attachments: attachments,
	}, nil
}

func historyFromMessages(messages []conversationdomain.Message) []llm.Message {
	history := make([]llm.Message, 0, maxHistoryMessages)
	totalCharacters := 0
	for index := len(messages) - 1; index >= 0 && len(history) < maxHistoryMessages; index-- {
		message := messages[index]
		if message.Incomplete || strings.TrimSpace(message.Content) == "" || len(message.Content) > maxHistoryCharacters {
			continue
		}
		if totalCharacters+len(message.Content) > maxHistoryCharacters {
			break
		}
		role := llm.Role(message.Role)
		if role != llm.UserRole && role != llm.AssistantRole {
			continue
		}
		history = append(history, llm.Message{Role: role, Content: message.Content})
		totalCharacters += len(message.Content)
	}
	for left, right := 0, len(history)-1; left < right; left, right = left+1, right-1 {
		history[left], history[right] = history[right], history[left]
	}
	return history
}

func (service *service) generate(ctx context.Context, prompt llm.Prompt, sources []llm.Source) (llm.Response, error) {
	response, err := service.responder.Respond(ctx, prompt)
	if err != nil {
		return llm.Response{}, fmt.Errorf("generate chat reply: %w", err)
	}
	response.References = citedReferences(response.Text, sources)
	return response, nil
}

func (service *service) streamPrepared(
	ctx context.Context,
	prompt llm.Prompt,
	sources []llm.Source,
	onChunk func(string) error,
) (llm.Response, error) {
	streamer, ok := service.responder.(llm.Streamer)
	if !ok {
		return llm.Response{}, errors.New("LLM provider does not support streaming")
	}
	response, err := streamer.Stream(ctx, prompt, onChunk)
	if err != nil {
		return llm.Response{}, fmt.Errorf("stream chat reply: %w", err)
	}
	response.References = citedReferences(response.Text, sources)
	return response, nil
}

func (service *service) preparePrompt(
	ctx context.Context,
	userID string,
	prompt llm.Prompt,
	uploads []document.Upload,
) (llm.Prompt, []llm.Source, error) {
	prompt.Text = strings.TrimSpace(prompt.Text)
	if prompt.Text == "" {
		return llm.Prompt{}, nil, ErrEmptyMessage
	}
	prompt.SystemInstruction = service.systemPrompt

	var sources []llm.Source
	if len(uploads) > 0 || userID != "" {
		if ragDebugEnabled() {
			uploadBytes := 0
			for _, upload := range uploads {
				uploadBytes += len(upload.Content)
			}
			fmt.Printf("[RAG DEBUG] before retrieval: question_bytes=%d uploads=%d uploaded_file_bytes=%d\n",
				len(prompt.Text), len(uploads), uploadBytes)
		}
		if service.documentContext == nil {
			if len(uploads) > 0 {
				return llm.Prompt{}, nil, errors.New("document context service is not configured")
			}
		} else {
			documentSources, err := service.documentContext.Process(
				ctx,
				userID,
				prompt.Text,
				uploads,
			)
			if err != nil {
				return llm.Prompt{}, nil, fmt.Errorf("process document context: %w", err)
			}
			sources = make([]llm.Source, 0, len(documentSources))
			for _, source := range documentSources {
				sources = append(sources, llm.Source{
					ID:       source.ID,
					Name:     source.Name,
					Location: source.Location,
					Text:     source.Text,
				})
			}
			if len(sources) > 0 {
				prompt.Sources = sources
				prompt.Text = addDocumentContext(prompt.Text, sources)
			}
			if ragDebugEnabled() {
				contextBytes := 0
				for _, source := range sources {
					contextBytes += len(source.Text)
				}
				fmt.Printf("[RAG DEBUG] after retrieval: sources=%d retrieved_context_bytes=%d prompt_text_bytes=%d\n",
					len(sources), contextBytes, len(prompt.Text))
			}
		}
	}
	return prompt, sources, nil
}

func ragDebugEnabled() bool {
	return os.Getenv("RAG_DEBUG") == "true"
}

func citedReferences(reply string, sources []llm.Source) []llm.Reference {
	var references []llm.Reference
	for _, source := range sources {
		if strings.Contains(reply, "["+source.ID+"]") {
			references = append(references, llm.Reference{
				ID:       source.ID,
				Name:     source.Name,
				Location: source.Location,
			})
		}
	}
	return references
}
