package config

import (
	"strings"
	"testing"
)

func TestLoadVoiceConfigDefaults(t *testing.T) {
	t.Setenv("TTS_URL", "")
	t.Setenv("AUDIO_MAX_SIZE", "")
	t.Setenv("AUDIO_SAMPLE_RATE", "")
	t.Setenv("PIPER_VOICE", "")

	configuration, err := loadVoiceConfig()
	if err != nil {
		t.Fatalf("loadVoiceConfig() error = %v", err)
	}
	if configuration.TTSURL != defaultTTSURL {
		t.Errorf("TTSURL = %q, want %q", configuration.TTSURL, defaultTTSURL)
	}
	if configuration.AudioMaxSize != defaultAudioMaxSize {
		t.Errorf("AudioMaxSize = %d, want %d", configuration.AudioMaxSize, defaultAudioMaxSize)
	}
	if configuration.AudioSampleRate != defaultAudioSampleRate {
		t.Errorf("AudioSampleRate = %d, want %d", configuration.AudioSampleRate, defaultAudioSampleRate)
	}
	if configuration.PiperVoice != defaultPiperVoice {
		t.Errorf("PiperVoice = %q, want %q", configuration.PiperVoice, defaultPiperVoice)
	}
}

func TestLoadVoiceConfigValidatesLimitsAndURLs(t *testing.T) {
	tests := []struct {
		name       string
		ttsURL     string
		maxSize    string
		sampleRate string
		voice      string
		wantError  string
	}{
		{name: "invalid URL", ttsURL: "file:///tmp/piper", wantError: "TTS_URL"},
		{name: "invalid audio size", maxSize: "26214401", wantError: "AUDIO_MAX_SIZE"},
		{name: "invalid sample rate", sampleRate: "48001", wantError: "AUDIO_SAMPLE_RATE"},
		{name: "invalid voice name", voice: "../voice", wantError: "PIPER_VOICE"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Setenv("TTS_URL", test.ttsURL)
			t.Setenv("AUDIO_MAX_SIZE", test.maxSize)
			t.Setenv("AUDIO_SAMPLE_RATE", test.sampleRate)
			t.Setenv("PIPER_VOICE", test.voice)

			_, err := loadVoiceConfig()
			if err == nil || !strings.Contains(err.Error(), test.wantError) {
				t.Fatalf("loadVoiceConfig() error = %v, want %q", err, test.wantError)
			}
		})
	}
}
