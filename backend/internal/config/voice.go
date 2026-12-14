package config

import (
	"fmt"
	"net/url"
	"os"
	"strconv"
	"strings"
)

const (
	defaultTTSURL          = "http://127.0.0.1:5111"
	defaultAudioMaxSize    = int64(25 << 20)
	maximumAudioMaxSize    = int64(25 << 20)
	defaultAudioSampleRate = 16_000
	minimumAudioSampleRate = 8_000
	maximumAudioSampleRate = 48_000
	defaultPiperVoice      = "en_US-lessac-medium"
)

type VoiceConfig struct {
	TTSURL          string
	PiperVoice      string
	AudioMaxSize    int64
	AudioSampleRate int
}

func loadVoiceConfig() (VoiceConfig, error) {
	ttsURL := strings.TrimSpace(os.Getenv("TTS_URL"))
	if ttsURL == "" {
		ttsURL = defaultTTSURL
	}
	parsedURL, err := url.Parse(ttsURL)
	if err != nil ||
		(parsedURL.Scheme != "http" && parsedURL.Scheme != "https") ||
		parsedURL.Host == "" ||
		parsedURL.User != nil ||
		parsedURL.RawQuery != "" ||
		parsedURL.Fragment != "" {
		return VoiceConfig{}, fmt.Errorf("TTS_URL must be an HTTP(S) URL without credentials or query parameters")
	}

	maxSize := defaultAudioMaxSize
	if value := strings.TrimSpace(os.Getenv("AUDIO_MAX_SIZE")); value != "" {
		maxSize, err = strconv.ParseInt(value, 10, 64)
		if err != nil || maxSize < 1 || maxSize > maximumAudioMaxSize {
			return VoiceConfig{}, fmt.Errorf("AUDIO_MAX_SIZE must be a number from 1 to %d bytes", maximumAudioMaxSize)
		}
	}

	sampleRate := defaultAudioSampleRate
	if value := strings.TrimSpace(os.Getenv("AUDIO_SAMPLE_RATE")); value != "" {
		sampleRate, err = strconv.Atoi(value)
		if err != nil || sampleRate < minimumAudioSampleRate || sampleRate > maximumAudioSampleRate {
			return VoiceConfig{}, fmt.Errorf("AUDIO_SAMPLE_RATE must be a number from %d to %d", minimumAudioSampleRate, maximumAudioSampleRate)
		}
	}

	piperVoice := strings.TrimSpace(os.Getenv("PIPER_VOICE"))
	if piperVoice == "" {
		piperVoice = defaultPiperVoice
	}
	if strings.ContainsAny(piperVoice, "\r\n/\\") {
		return VoiceConfig{}, fmt.Errorf("PIPER_VOICE must be a voice name")
	}

	return VoiceConfig{
		TTSURL:          strings.TrimRight(ttsURL, "/"),
		PiperVoice:      piperVoice,
		AudioMaxSize:    maxSize,
		AudioSampleRate: sampleRate,
	}, nil
}
