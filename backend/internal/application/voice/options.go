package voice

type VoiceOption struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	Style string `json:"style"`
}

const DefaultVoiceID = "en_US-lessac-medium"

var voicePresets = []VoiceOption{
	{ID: DefaultVoiceID, Name: "Lessac", Style: "Masculine-sounding, clear and balanced"},
	{ID: "en_US-amy-medium", Name: "Amy", Style: "Feminine-sounding, warm and relaxed"},
	{ID: "en_US-ryan-medium", Name: "Ryan", Style: "Masculine-sounding, lower and steady"},
}

func AvailableVoices(defaultVoice string) []VoiceOption {
	voices := append([]VoiceOption(nil), voicePresets...)
	for _, voice := range voices {
		if voice.ID == defaultVoice {
			return voices
		}
	}
	if defaultVoice != "" {
		voices = append(voices, VoiceOption{
			ID:    defaultVoice,
			Name:  "Configured default",
			Style: "Server-configured voice",
		})
	}
	return voices
}

func IsAvailableVoice(voices []VoiceOption, id string) bool {
	for _, voice := range voices {
		if voice.ID == id {
			return true
		}
	}
	return false
}
