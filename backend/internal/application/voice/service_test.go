package voice

import (
	"context"
	"errors"
	"reflect"
	"sync"
	"testing"
	"time"

	"ai-chat-box/internal/domain/document"
	"ai-chat-box/internal/domain/llm"
)

type mockTranscriber struct {
	transcript string
}

func (transcriber mockTranscriber) Transcribe(context.Context, string, []byte) (string, error) {
	return transcriber.transcript, nil
}

type mockChat struct {
	prompt string
}

func (chat *mockChat) StreamInConversation(
	_ context.Context,
	_, _ string,
	prompt llm.Prompt,
	_ []document.Upload,
	onChunk func(string) error,
) (llm.Response, error) {
	chat.prompt = prompt.Text
	if err := onChunk("Hello "); err != nil {
		return llm.Response{}, err
	}
	if err := onChunk("there."); err != nil {
		return llm.Response{}, err
	}
	return llm.Response{Text: "Hello there."}, nil
}

type mockSynthesizer struct {
	text  string
	voice string
}

func (synthesizer *mockSynthesizer) SynthesizeVoice(
	_ context.Context,
	text string,
	voice string,
) ([]byte, error) {
	synthesizer.text = text
	synthesizer.voice = voice
	return []byte("wav bytes"), nil
}

type streamingMockChat struct {
	release  chan struct{}
	returned chan struct{}
}

func (chat *streamingMockChat) StreamInConversation(
	_ context.Context,
	_, _ string,
	_ llm.Prompt,
	_ []document.Upload,
	onChunk func(string) error,
) (llm.Response, error) {
	if err := onChunk("First sentence. "); err != nil {
		return llm.Response{}, err
	}
	<-chat.release
	if err := onChunk("Second sentence."); err != nil {
		return llm.Response{}, err
	}
	close(chat.returned)
	return llm.Response{Text: "First sentence. Second sentence."}, nil
}

type blockingMockSynthesizer struct {
	started chan struct{}
	release chan struct{}
}

func (synthesizer *blockingMockSynthesizer) SynthesizeVoice(context.Context, string, string) ([]byte, error) {
	synthesizer.started <- struct{}{}
	<-synthesizer.release
	return []byte("first sentence wav"), nil
}

func TestSplitSpeechSentencesPreservesStreamedWhitespaceAndGujaratiPunctuation(t *testing.T) {
	sentences, remainder := splitSpeechSentences("Hello ", false)
	if len(sentences) != 0 || remainder != "Hello " {
		t.Fatalf("first split = (%q, %q), want no sentences and preserved trailing space", sentences, remainder)
	}

	sentences, remainder = splitSpeechSentences(remainder+"there. How are", false)
	if !reflect.DeepEqual(sentences, []string{"Hello there."}) || remainder != "How are" {
		t.Fatalf("second split = (%q, %q), want first sentence and partial remainder", sentences, remainder)
	}

	sentences, remainder = splitSpeechSentences(remainder+" you? ગુજરાતી।", true)
	if !reflect.DeepEqual(sentences, []string{"How are you?", "ગુજરાતી।"}) || remainder != "" {
		t.Fatalf("final split = (%q, %q), want complete English and Gujarati sentences", sentences, remainder)
	}
}

func TestSplitSpeechSentencesHandlesNewlineAfterSentenceTerminator(t *testing.T) {
	sentences, remainder := splitSpeechSentences("What is your goal?\n\nTry again.", true)
	want := []string{"What is your goal?", "Try again."}
	if !reflect.DeepEqual(sentences, want) || remainder != "" {
		t.Fatalf("split = (%q, %q), want (%q, empty remainder)", sentences, remainder, want)
	}
}

func TestProcessAudioTranscribesStreamsAndSynthesizesResponse(t *testing.T) {
	chat := &mockChat{}
	synthesizer := &mockSynthesizer{}
	service := NewService(mockTranscriber{transcript: "  How are you?  "}, chat, synthesizer, 100)
	var events []Event
	var eventsMu sync.Mutex

	err := service.ProcessAudio(
		context.Background(),
		"user-1",
		"conversation-1",
		DefaultVoiceID,
		"speech.wav",
		[]byte("audio"),
		func(event Event) error {
			eventsMu.Lock()
			defer eventsMu.Unlock()
			events = append(events, event)
			return nil
		},
	)
	if err != nil {
		t.Fatalf("ProcessAudio() error = %v", err)
	}
	if chat.prompt != "How are you?" {
		t.Errorf("chat prompt = %q, want trimmed transcript", chat.prompt)
	}
	if synthesizer.text != "Hello there." {
		t.Errorf("synthesized text = %q, want completed sentence", synthesizer.text)
	}
	if synthesizer.voice != DefaultVoiceID {
		t.Errorf("synthesized voice = %q, want %q", synthesizer.voice, DefaultVoiceID)
	}
	eventsMu.Lock()
	events = append([]Event(nil), events...)
	eventsMu.Unlock()
	indices := make(map[string]int)
	for index, event := range events {
		key := event.Type
		if event.Type == "processing_status" {
			key = event.Status
		}
		if _, exists := indices[key]; !exists {
			indices[key] = index
		}
	}
	for _, eventType := range []string{
		"final_transcript", "ai_response_chunk", "generating_audio", "audio_response", "ai_response_complete", "complete",
	} {
		found := false
		_, found = indices[eventType]
		if !found {
			t.Errorf("events %v do not include %q", events, eventType)
		}
	}
	if indices["ai_response_chunk"] >= indices["audio_response"] {
		t.Errorf("audio was sent before streamed response text: %v", events)
	}
	if events[1].Transcript != "How are you?" {
		t.Errorf("final transcript = %q, want trimmed transcript", events[1].Transcript)
	}
	if events[indices["audio_response"]].Type != "audio_response" ||
		string(events[indices["audio_response"]].Audio) != "wav bytes" {
		t.Errorf("audio response = %+v, want synthesized WAV bytes", events[indices["audio_response"]])
	}
	if indices["complete"] < indices["audio_response"] ||
		indices["complete"] < indices["ai_response_complete"] {
		t.Errorf("completion was reported before text/audio completed: %v", events)
	}
}

func TestProcessAudioSynthesizesWhileResponseIsStillStreaming(t *testing.T) {
	chat := &streamingMockChat{
		release:  make(chan struct{}),
		returned: make(chan struct{}),
	}
	synthesizer := &blockingMockSynthesizer{
		started: make(chan struct{}, 1),
		release: make(chan struct{}),
	}
	service := NewService(mockTranscriber{transcript: "question"}, chat, synthesizer, 100)
	events := make(chan Event, 16)
	done := make(chan error, 1)
	go func() {
		done <- service.ProcessAudio(
			context.Background(),
			"user-1",
			"conversation-1",
			DefaultVoiceID,
			"speech.wav",
			[]byte("audio"),
			func(event Event) error {
				events <- event
				return nil
			},
		)
	}()

	select {
	case <-synthesizer.started:
	case <-time.After(2 * time.Second):
		t.Fatal("sentence synthesis did not start while the response was streaming")
	}
	select {
	case <-chat.returned:
		t.Fatal("LLM stream completed before the first sentence was synthesized")
	default:
	}
	close(synthesizer.release)
	for {
		select {
		case event := <-events:
			if event.Type == "audio_response" {
				select {
				case <-chat.returned:
					t.Fatal("audio was not sent until after the LLM stream completed")
				default:
				}
				close(chat.release)
				if err := <-done; err != nil {
					t.Fatalf("ProcessAudio() error = %v", err)
				}
				return
			}
		case <-time.After(2 * time.Second):
			t.Fatal("first audio segment was not sent while the response was streaming")
		}
	}
}

func TestProcessAudioRejectsEmptyTranscriptBeforeChat(t *testing.T) {
	service := NewService(mockTranscriber{}, &mockChat{}, &mockSynthesizer{}, 100)
	err := service.ProcessAudio(
		context.Background(),
		"user-1",
		"conversation-1",
		DefaultVoiceID,
		"speech.wav",
		[]byte("audio"),
		func(Event) error { return nil },
	)
	if !errors.Is(err, ErrNoSpeech) {
		t.Fatalf("ProcessAudio() error = %v, want ErrNoSpeech", err)
	}
}

func TestProcessAudioEnforcesConfiguredAudioLimit(t *testing.T) {
	service := NewService(mockTranscriber{}, &mockChat{}, &mockSynthesizer{}, 4)
	err := service.ProcessAudio(
		context.Background(),
		"user-1",
		"conversation-1",
		DefaultVoiceID,
		"speech.wav",
		[]byte("12345"),
		func(Event) error { return nil },
	)
	if err == nil {
		t.Fatal("ProcessAudio() accepted audio above the configured limit")
	}
}
