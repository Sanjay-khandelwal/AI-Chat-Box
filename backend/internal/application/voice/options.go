package voice

type VoiceOption struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Style  string `json:"style"`
	Avatar string `json:"avatar"`
}

const DefaultVoiceID = "en_US-lessac-medium"

var voicePresets = []VoiceOption{
	{ID: DefaultVoiceID, Name: "Lessac", Style: "Clear and balanced", Avatar: "lessac"},
	{ID: "en_US-amy-medium", Name: "Amy", Style: "Warm and relaxed", Avatar: "amy"},
	{ID: "en_US-ryan-medium", Name: "Ryan", Style: "Low-pitched and steady", Avatar: "ryan"},
	{ID: "en_US-hfc_female-medium", Name: "Ava", Style: "Soft and expressive", Avatar: "ava"},
	{ID: "en_US-hfc_male-medium", Name: "Ethan", Style: "Confident and natural", Avatar: "ethan"},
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
			ID:     defaultVoice,
			Name:   "Configured default",
			Style:  "Server-configured voice",
			Avatar: "configured",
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
