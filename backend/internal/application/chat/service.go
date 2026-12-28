package chat

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"

	applicationusage "ai-chat-box/internal/application/usage"
	conversationdomain "ai-chat-box/internal/domain/conversation"
	"ai-chat-box/internal/domain/document"
	googlesheetsdomain "ai-chat-box/internal/domain/googlesheets"
	"ai-chat-box/internal/domain/llm"
	postgresmcpdomain "ai-chat-box/internal/domain/postgresmcp"
	settingsdomain "ai-chat-box/internal/domain/settings"
	usagedomain "ai-chat-box/internal/domain/usage"
)

var ErrEmptyMessage = errors.New("message cannot be empty")

type Service interface {
	Send(context.Context, string, llm.Prompt, []document.Upload) (llm.Response, error)
	Stream(context.Context, string, llm.Prompt, []document.Upload, func(string) error) (llm.Response, error)
	StreamInConversation(context.Context, string, string, llm.Prompt, []document.Upload, func(string) error) (llm.Response, error)
}

type documentContext interface {
	Process(context.Context, string, string, string, []document.Upload) ([]document.Source, error)
}

type systemPromptStore interface {
	Get(context.Context, string) (settingsdomain.Configuration, error)
}

type conversationStore interface {
	Get(context.Context, string, string) (conversationdomain.Conversation, error)
	AddMessage(context.Context, string, string, conversationdomain.Message) error
}

type postgresMCPAccess interface {
	Get(context.Context, string) (postgresmcpdomain.Configuration, error)
}

type googleSheetsMCPAccess interface {
	Enabled() bool
	Get(context.Context, string) (googlesheetsdomain.Configuration, error)
}

const (
	maxHistoryMessages             = 20
	maxHistoryCharacters           = 64_000
	pendingGoogleSheetsWritePrefix = "Pending Google Sheets change: "
)

type service struct {
	responder         llm.Responder
	imageGenerator    llm.ImageGenerator
	systemPrompt      string
	documentContext   documentContext
	systemPromptStore systemPromptStore
	conversations     conversationStore
	usage             applicationusage.Service
	tokenCounter      llm.TokenCounter
	postgresMCP       postgresMCPAccess
	googleSheetsMCP   googleSheetsMCPAccess
	documentGenerator llm.DocumentGenerator
	model             string
}

var _ Service = (*service)(nil)

func NewService(
	responder llm.Responder,
	systemPrompt string,
	systemPromptStore systemPromptStore,
	documentContext documentContext,
	conversations conversationStore,
	usageService applicationusage.Service,
	model string,
	postgresAccesses ...postgresMCPAccess,
) Service {
	var postgresAccess postgresMCPAccess
	if len(postgresAccesses) > 0 {
		postgresAccess = postgresAccesses[0]
	}
	return NewServiceWithMCPAccess(
		responder, systemPrompt, systemPromptStore, documentContext, conversations,
		usageService, model, postgresAccess, nil,
	)
}

func NewServiceWithMCPAccess(
	responder llm.Responder,
	systemPrompt string,
	systemPromptStore systemPromptStore,
	documentContext documentContext,
	conversations conversationStore,
	usageService applicationusage.Service,
	model string,
	postgresAccess postgresMCPAccess,
	googleSheetsAccess googleSheetsMCPAccess,
	imageGenerators ...llm.ImageGenerator,
) Service {
	current := &service{
		responder:         responder,
		systemPrompt:      systemPrompt,
		systemPromptStore: systemPromptStore,
		documentContext:   documentContext,
		conversations:     conversations,
		usage:             usageService,
		model:             model,
		postgresMCP:       postgresAccess,
		googleSheetsMCP:   googleSheetsAccess,
	}
	if len(imageGenerators) > 0 {
		current.imageGenerator = imageGenerators[0]
	}
	if counter, ok := responder.(llm.TokenCounter); ok {
		current.tokenCounter = counter
	}
	return current
}

func NewServiceWithDocumentGenerator(
	responder llm.Responder,
	systemPrompt string,
	systemPromptStore systemPromptStore,
	documentContext documentContext,
	conversations conversationStore,
	usageService applicationusage.Service,
	model string,
	postgresAccess postgresMCPAccess,
	googleSheetsAccess googleSheetsMCPAccess,
	imageGenerator llm.ImageGenerator,
	documentGenerator llm.DocumentGenerator,
) Service {
	current := &service{
		responder: responder, systemPrompt: systemPrompt, systemPromptStore: systemPromptStore,
		documentContext: documentContext, conversations: conversations, usage: usageService,
		model: model, postgresMCP: postgresAccess, googleSheetsMCP: googleSheetsAccess,
		imageGenerator: imageGenerator, documentGenerator: documentGenerator,
	}
	if counter, ok := responder.(llm.TokenCounter); ok {
		current.tokenCounter = counter
	}
	return current
}

func (service *service) Send(
	ctx context.Context,
	userID string,
	prompt llm.Prompt,
	uploads []document.Upload,
) (llm.Response, error) {
	prompt, sources, err := service.preparePrompt(ctx, userID, "", prompt, uploads)
	if err != nil {
		return llm.Response{}, err
	}
	return service.generate(ctx, userID, prompt, sources)
}

func (service *service) Stream(
	ctx context.Context,
	userID string,
	prompt llm.Prompt,
	uploads []document.Upload,
	onChunk func(string) error,
) (llm.Response, error) {
	prompt, sources, err := service.preparePrompt(ctx, userID, "", prompt, uploads)
	if err != nil {
		return llm.Response{}, err
	}
	return service.stream(ctx, userID, prompt, sources, onChunk)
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
	reservation, inputTokens, err := service.reserveGeneration(ctx, userID, prompt)
	if err != nil {
		return llm.Response{}, err
	}
	prompt = service.withUsageBudget(prompt, reservation, inputTokens)
	if err := service.conversations.AddMessage(ctx, userID, conversationID, message); err != nil {
		if releaseErr := service.releaseReservation(ctx, reservation); releaseErr != nil {
			return llm.Response{}, errors.Join(fmt.Errorf("store user message: %w", err), releaseErr)
		}
		return llm.Response{}, fmt.Errorf("store user message: %w", err)
	}

	response, partial, streamErr := service.streamReserved(
		ctx, reservation, inputTokens, prompt, sources, onChunk,
	)
	if streamErr != nil {
		if partial != "" {
			if storeErr := service.conversations.AddMessage(ctx, userID, conversationID, conversationdomain.Message{
				Role:       conversationdomain.AssistantRole,
				Content:    partial,
				Incomplete: true,
			}); storeErr != nil {
				return llm.Response{}, errors.Join(streamErr, fmt.Errorf("store partial assistant message: %w", storeErr))
			}
		}
		return llm.Response{}, streamErr
	}
	documents := make([]conversationdomain.Document, 0, len(response.Documents))
	for _, document := range response.Documents {
		documents = append(documents, conversationdomain.Document{
			ID: document.ID, ConversationID: document.ConversationID,
			Name: document.Name, Format: document.Format,
		})
	}
	if err := service.conversations.AddMessage(ctx, userID, conversationID, conversationdomain.Message{
		Role:       conversationdomain.AssistantRole,
		Content:    response.Text,
		References: response.References,
		Documents:  documents,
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
	prompt, sources, err := service.preparePrompt(ctx, userID, conversationID, prompt, uploads)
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

func (service *service) generate(
	ctx context.Context,
	userID string,
	prompt llm.Prompt,
	sources []llm.Source,
) (llm.Response, error) {
	reservation, inputTokens, err := service.reserveGeneration(ctx, userID, prompt)
	if err != nil {
		return llm.Response{}, err
	}
	prompt = service.withUsageBudget(prompt, reservation, inputTokens)
	response, err := service.responder.Respond(ctx, prompt)
	if err != nil {
		if response.Usage.InputTokens > 0 || response.Usage.OutputTokens > 0 {
			if settleErr := service.settleGeneration(ctx, reservation, inputTokens, response.Usage); settleErr != nil {
				return llm.Response{}, errors.Join(fmt.Errorf("generate chat reply: %w", err), settleErr)
			}
			return llm.Response{}, fmt.Errorf("generate chat reply: %w", err)
		}
		if releaseErr := service.releaseReservation(ctx, reservation); releaseErr != nil {
			return llm.Response{}, errors.Join(fmt.Errorf("generate chat reply: %w", err), releaseErr)
		}
		return llm.Response{}, fmt.Errorf("generate chat reply: %w", err)
	}
	response.References = citedReferences(response.Text, sources)
	if err := service.settleGeneration(ctx, reservation, inputTokens, response.Usage); err != nil {
		return llm.Response{}, err
	}
	return response, nil
}

func (service *service) stream(
	ctx context.Context,
	userID string,
	prompt llm.Prompt,
	sources []llm.Source,
	onChunk func(string) error,
) (llm.Response, error) {
	reservation, inputTokens, err := service.reserveGeneration(ctx, userID, prompt)
	if err != nil {
		return llm.Response{}, err
	}
	prompt = service.withUsageBudget(prompt, reservation, inputTokens)
	response, _, err := service.streamReserved(
		ctx, reservation, inputTokens, prompt, sources, onChunk,
	)
	return response, err
}

func (service *service) streamReserved(
	ctx context.Context,
	reservation usagedomain.Reservation,
	inputTokens int64,
	prompt llm.Prompt,
	sources []llm.Source,
	onChunk func(string) error,
) (llm.Response, string, error) {
	var partial strings.Builder
	response, streamErr := service.streamPrepared(ctx, prompt, sources, func(text string) error {
		partial.WriteString(text)
		return onChunk(text)
	})
	if streamErr != nil {
		if partial.Len() == 0 {
			if response.Usage.InputTokens > 0 || response.Usage.OutputTokens > 0 {
				if settleErr := service.settleGeneration(ctx, reservation, inputTokens, response.Usage); settleErr != nil {
					streamErr = errors.Join(streamErr, settleErr)
				}
			} else if releaseErr := service.releaseReservation(ctx, reservation); releaseErr != nil {
				streamErr = errors.Join(streamErr, releaseErr)
			}
		} else if settleErr := service.settleGeneration(
			ctx, reservation, inputTokens, response.Usage,
		); settleErr != nil {
			streamErr = errors.Join(streamErr, settleErr)
		}
		return llm.Response{}, partial.String(), streamErr
	}
	if err := service.settleGeneration(ctx, reservation, inputTokens, response.Usage); err != nil {
		return llm.Response{}, partial.String(), err
	}
	return response, partial.String(), nil
}

func (service *service) reserveGeneration(
	ctx context.Context,
	userID string,
	prompt llm.Prompt,
) (usagedomain.Reservation, int64, error) {
	if userID == "" || service.usage == nil {
		return usagedomain.Reservation{}, 0, nil
	}
	if service.tokenCounter == nil {
		return usagedomain.Reservation{}, 0, errors.New("Gemini token counting is not configured")
	}
	inputTokens, err := service.tokenCounter.CountPromptTokens(ctx, prompt)
	if err != nil {
		return usagedomain.Reservation{}, 0, fmt.Errorf("count Gemini prompt tokens: %w", err)
	}
	reservation, err := service.usage.Reserve(ctx, userID, inputTokens, usagedomain.MaxOutputTokens)
	if err != nil {
		return usagedomain.Reservation{}, 0, err
	}
	return reservation, inputTokens, nil
}

func (service *service) settleGeneration(
	ctx context.Context,
	reservation usagedomain.Reservation,
	inputTokens int64,
	reported llm.TokenUsage,
) error {
	if reservation.ID == "" {
		return nil
	}
	if reported.InputTokens > 0 {
		inputTokens = reported.InputTokens
	}
	outputTokens := reported.OutputTokens
	if err := service.usage.Settle(ctx, reservation, inputTokens, outputTokens, service.model); err != nil {
		if releaseErr := service.releaseReservation(ctx, reservation); releaseErr != nil {
			return errors.Join(err, releaseErr)
		}
		return err
	}
	return nil
}

func (service *service) releaseReservation(ctx context.Context, reservation usagedomain.Reservation) error {
	if reservation.ID == "" {
		return nil
	}
	return service.usage.Release(ctx, reservation)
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
	conversationID string,
	prompt llm.Prompt,
	uploads []document.Upload,
) (llm.Prompt, []llm.Source, error) {
	prompt.Text = strings.TrimSpace(prompt.Text)
	if prompt.Text == "" {
		return llm.Prompt{}, nil, ErrEmptyMessage
	}
	prompt.SystemInstruction = service.systemPrompt
	prompt.MCPUserID = ""
	prompt.ImageUserID = ""
	prompt.MCPWriteConfirmedTool = ""
	prompt.MCPWriteConfirmedArgs = nil
	prompt.DocumentUserID = ""
	prompt.DocumentConversationID = conversationID
	prompt.EnsureUsageBudget = nil
	if userID != "" && service.documentGenerator != nil {
		prompt.DocumentUserID = userID
		prompt.SystemInstruction += "\n\nFor document-generation requests, call the generate_document tool exactly once. Create polished, task-specific content in Markdown with a clear title, a concise executive summary when appropriate, logical sections, numbered actionable steps for procedures, and a conclusion or next steps when useful. Do not provide only an outline, short list, or fragments: explain the context and key concepts before recommendations, explain why steps matter and their expected outcomes, define acronyms and technical terms on first use, and use complete sentences with examples where helpful. Cover the user's requested scope fully; for a roadmap, include useful phases, topic areas, practice, checkpoints, and example questions when relevant, without inventing unsupported timelines. Include assumptions, limitations, and references only when relevant; never invent facts or add boilerplate sections that do not fit. Make the content complete enough to stand on its own. Choose a clear title and the requested docx, pdf, or md format. For ordinary PDF/DOCX documents, set documentType to document, choose a style matching the subject and audience, and write a concise subtitle paragraph so the themed cover panel has useful front-page context. Choose technical for engineering or architecture, editorial for guides and learning material, minimal for short memos, and professional for business reports and proposals. Use one consistent theme throughout. Add a diagram only when the user asks or it materially clarifies a workflow or architecture; represent it as a top-to-bottom Mermaid flowchart with at most eight concise sequential nodes in a fenced mermaid block, without branches or edge labels, so it renders as a visual diagram in PDF and DOCX. Do not add decorative filler diagrams. Never copy internal attachment markers such as #attachment:Pasted Image into a document; use relevant visible image information as prose instead of printing the marker. For a resume or CV, set documentType to resume and use the requested PDF or DOCX format; structure it as a concise, single-column, ATS-readable professional resume with the candidate name and contact line, a targeted summary, skills, experience, education, and relevant projects or certifications when supported by the user's information. Format the Markdown with the candidate name as the first heading, one contact-details paragraph separated by vertical bars, section headings, company names as subheadings followed by role/location/date lines, and concise achievement bullets; group skills by category. Use strong accomplishment-focused bullets and role-relevant keywords; for Amazon-targeted roles, reflect Leadership Principles only where supported by real examples. Never invent employers, dates, credentials, contact details, skills, or metrics; use clear placeholders for missing facts rather than fabricating them. Do not add an extra cover page, graphics, tables, or columns to a resume. After the tool succeeds, briefly confirm completion and include its exact documentUrl as a Markdown link using the returned filename."
		prompt.SystemInstruction += "\n\nFor resume documents, remove internal source citations such as [D1] and [D2]; preserve real user-provided links."
	}
	if userID != "" && service.imageGenerator != nil {
		prompt.ImageUserID = userID
		prompt.SystemInstruction += "\n\nFor image-generation requests, call the generate_image tool exactly once with a detailed prompt. After the tool returns, reply with the exact image URL as Markdown: ![Generated image](imageUrl). Do not describe the image as generated before the tool succeeds."
	}
	if userID != "" && service.postgresMCP != nil {
		configuration, err := service.postgresMCP.Get(ctx, userID)
		if err != nil {
			return llm.Prompt{}, nil, fmt.Errorf("load PostgreSQL MCP settings: %w", err)
		}
		if configuration.Connected {
			prompt.MCPUserID = userID
			prompt.SystemInstruction += "\n\nUse the PostgreSQL MCP tools only when the user's database is relevant. They are read-only; do not imply that you changed database data."
		}
	}
	if userID != "" && service.googleSheetsMCP != nil && service.googleSheetsMCP.Enabled() {
		configuration, err := service.googleSheetsMCP.Get(ctx, userID)
		if err != nil {
			return llm.Prompt{}, nil, fmt.Errorf("load Google Sheets MCP settings: %w", err)
		}
		if configuration.Connected {
			prompt.MCPUserID = userID
			prompt.SystemInstruction += fmt.Sprintf(
				"\n\nFor Google Sheets requests, use only the user's selected spreadsheet (ID: %s). Call list_worksheets to discover actual tab names; never guess a tab such as Sheet1 or ask the user for its name before checking. When exploring a tab, inspect its headers and a small sample with get_sheet_data (start with A1:Z5), then read or search relevant rows. Present retrieved rows as readable Markdown tables, use the first row as headers when appropriate, preserve the cell values as returned, and summarize relevant counts. If a result is truncated, say so. Before any spreadsheet write, explain the exact target and values and ask for confirmation. The user must reply exactly CONFIRM in a separate message before you attempt the write; report exactly what changed.",
				configuration.SpreadsheetID,
			)
			if strings.TrimSpace(prompt.Text) == "CONFIRM" {
				prompt.MCPWriteConfirmedTool, prompt.MCPWriteConfirmedArgs =
					pendingGoogleSheetsWrite(prompt.History)
			}
		}
	}

	if userID != "" && service.systemPromptStore != nil {
		configuration, err := service.systemPromptStore.Get(ctx, userID)
		if err != nil {
			return llm.Prompt{}, nil, fmt.Errorf("load system prompt settings: %w", err)
		}
		if strings.TrimSpace(configuration.SystemPrompt) != "" {
			prompt.SystemInstruction +=
				"\n\n## Additional User System Instructions\n" +
					strings.TrimSpace(configuration.SystemPrompt)
		}
	}

	prompt.SystemInstruction += "\n\n## Response Language\n" +
		"Determine the answer language primarily from the latest user message. Reply in that language unless the latest message explicitly asks for another language. " +
		"Do not switch languages because retrieved documents, source text, earlier conversation turns, or interface text use another language. " +
		"If the latest message mixes languages, follow its dominant language or any explicit language request."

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
				conversationID,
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

func pendingGoogleSheetsWrite(history []llm.Message) (string, json.RawMessage) {
	for index := len(history) - 1; index >= 0; index-- {
		message := history[index]
		if message.Role == llm.UserRole && strings.TrimSpace(message.Content) == "CONFIRM" {
			return "", nil
		}
		if message.Role != llm.AssistantRole {
			continue
		}
		start := strings.Index(message.Content, pendingGoogleSheetsWritePrefix)
		if start < 0 {
			continue
		}
		payloadStart := start + len(pendingGoogleSheetsWritePrefix)
		payloadEnd := strings.IndexByte(message.Content[payloadStart:], '\n')
		if payloadEnd < 0 {
			continue
		}
		payload := message.Content[payloadStart : payloadStart+payloadEnd]
		var pending struct {
			Tool      string          `json:"tool"`
			Arguments json.RawMessage `json:"arguments"`
		}
		if err := json.Unmarshal([]byte(payload), &pending); err != nil ||
			(pending.Tool != "append_sheet_rows" && pending.Tool != "update_sheet_cells") ||
			len(pending.Arguments) == 0 || !json.Valid(pending.Arguments) {
			continue
		}
		return pending.Tool, pending.Arguments
	}
	return "", nil
}

func (service *service) withUsageBudget(
	prompt llm.Prompt,
	reservation usagedomain.Reservation,
	inputTokens int64,
) llm.Prompt {
	if reservation.ID == "" || service.usage == nil {
		return prompt
	}
	reservedInput := inputTokens
	reservedOutput := int64(usagedomain.MaxOutputTokens)
	prompt.EnsureUsageBudget = func(ctx context.Context, requiredInput, requiredOutput int64) error {
		additionalInput := requiredInput - reservedInput
		if additionalInput < 0 {
			additionalInput = 0
		}
		additionalOutput := requiredOutput - reservedOutput
		if additionalOutput < 0 {
			additionalOutput = 0
		}
		if additionalInput == 0 && additionalOutput == 0 {
			return nil
		}
		if err := service.usage.Extend(ctx, reservation, additionalInput, additionalOutput); err != nil {
			return fmt.Errorf("extend chat token reservation: %w", err)
		}
		reservedInput += additionalInput
		reservedOutput += additionalOutput
		return nil
	}
	return prompt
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
