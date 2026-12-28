package voice

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"unicode"

	"ai-chat-box/internal/domain/document"
	"ai-chat-box/internal/domain/llm"
)

var ErrNoSpeech = errors.New("no speech was detected")

type Transcriber interface {
	Transcribe(context.Context, string, []byte) (string, error)
}

type VoiceSynthesizer interface {
	SynthesizeVoice(context.Context, string, string) ([]byte, error)
}

type Chat interface {
	StreamInConversation(
		context.Context,
		string,
		string,
		llm.Prompt,
		[]document.Upload,
		func(string) error,
	) (llm.Response, error)
}

type Event struct {
	Type            string
	ConversationID  string
	Text            string
	Status          string
	Transcript      string
	Audio           []byte
	References      []llm.Reference
	AudioSampleRate int
	MaxAudioSize    int64
}

type SendEvent func(Event) error

type Service struct {
	transcriber Transcriber
	chat        Chat
	synthesizer VoiceSynthesizer
	maxAudio    int64
}

func NewService(
	transcriber Transcriber,
	chatService Chat,
	synthesizer VoiceSynthesizer,
	maxAudio int64,
) *Service {
	return &Service{
		transcriber: transcriber,
		chat:        chatService,
		synthesizer: synthesizer,
		maxAudio:    maxAudio,
	}
}

func (service *Service) ProcessAudio(
	ctx context.Context,
	userID string,
	conversationID string,
	voice string,
	filename string,
	audio []byte,
	send SendEvent,
) error {
	if int64(len(audio)) > service.maxAudio {
		return fmt.Errorf("audio segment exceeds the %d-byte limit", service.maxAudio)
	}
	if len(audio) == 0 {
		return errors.New("audio segment cannot be empty")
	}
	if err := send(Event{Type: "processing_status", Status: "transcribing"}); err != nil {
		return fmt.Errorf("send transcription status: %w", err)
	}

	transcript, err := service.transcriber.Transcribe(ctx, filename, audio)
	if err != nil {
		return fmt.Errorf("transcribe voice segment: %w", err)
	}
	transcript = strings.TrimSpace(transcript)
	if transcript == "" {
		return ErrNoSpeech
	}
	if err := send(Event{Type: "final_transcript", Transcript: transcript}); err != nil {
		return fmt.Errorf("send transcript: %w", err)
	}
	if err := send(Event{Type: "processing_status", Status: "generating_response"}); err != nil {
		return fmt.Errorf("send response status: %w", err)
	}

	speechQueue := make(chan string, 4)
	speechDone := make(chan error, 1)
	speechContext, cancelSpeech := context.WithCancel(ctx)
	defer cancelSpeech()
	go func() {
		var speechErr error
		for sentence := range speechQueue {
			if speechErr != nil {
				continue
			}
			audio, err := service.synthesizer.SynthesizeVoice(speechContext, sentence, voice)
			if err != nil {
				speechErr = fmt.Errorf("synthesize voice response: %w", err)
				continue
			}
			if err := speechContext.Err(); err != nil {
				speechErr = err
				continue
			}
			if err := send(Event{Type: "audio_response", Audio: audio}); err != nil {
				speechErr = fmt.Errorf("send synthesized audio: %w", err)
			}
		}
		speechDone <- speechErr
	}()

	var speechBuffer strings.Builder
	audioStatusSent := false
	queueSentence := func(sentence string) error {
		if !audioStatusSent {
			if err := send(Event{Type: "processing_status", Status: "generating_audio"}); err != nil {
				return fmt.Errorf("send speech status: %w", err)
			}
			audioStatusSent = true
		}
		select {
		case speechQueue <- sentence:
			return nil
		case <-ctx.Done():
			return ctx.Err()
		}
	}

	response, err := service.chat.StreamInConversation(
		ctx,
		userID,
		conversationID,
		llm.Prompt{Text: transcript},
		nil,
		func(text string) error {
			if err := send(Event{Type: "ai_response_chunk", Text: text}); err != nil {
				return err
			}
			speechBuffer.WriteString(text)
			sentences, remainder := splitSpeechSentences(speechBuffer.String(), false)
			speechBuffer.Reset()
			speechBuffer.WriteString(remainder)
			for _, sentence := range sentences {
				if err := queueSentence(sentence); err != nil {
					return err
				}
			}
			return nil
		},
	)
	if err != nil {
		cancelSpeech()
		close(speechQueue)
		<-speechDone
		return fmt.Errorf("generate voice response: %w", err)
	}
	finalSentences, _ := splitSpeechSentences(speechBuffer.String(), true)
	for _, sentence := range finalSentences {
		if err := queueSentence(sentence); err != nil {
			cancelSpeech()
			close(speechQueue)
			<-speechDone
			return err
		}
	}
	close(speechQueue)
	if err := send(Event{
		Type:       "ai_response_complete",
		References: response.References,
	}); err != nil {
		cancelSpeech()
		<-speechDone
		return fmt.Errorf("send completed response: %w", err)
	}
	if err := <-speechDone; err != nil {
		return err
	}
	if err := send(Event{Type: "processing_status", Status: "complete"}); err != nil {
		return fmt.Errorf("send completed status: %w", err)
	}
	return nil
}

func splitSpeechSentences(text string, flush bool) ([]string, string) {
	runes := []rune(text)
	var sentences []string
	start := 0
	for index, character := range runes {
		if index < start {
			continue
		}
		if character != '.' && character != '!' && character != '?' && character != '।' && character != '\n' {
			continue
		}
		end := index + 1
		if character != '\n' && end < len(runes) && !unicode.IsSpace(runes[end]) {
			continue
		}
		if sentence := strings.TrimSpace(string(runes[start:end])); sentence != "" {
			sentences = append(sentences, sentence)
		}
		start = end
		for start < len(runes) && unicode.IsSpace(runes[start]) {
			start++
		}
	}
	remainder := string(runes[start:])
	if flush {
		if sentence := strings.TrimSpace(remainder); sentence != "" {
			sentences = append(sentences, sentence)
		}
		remainder = ""
	}
	return sentences, remainder
}
