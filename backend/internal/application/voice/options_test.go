package voice

import "testing"

func TestAvailableVoicesIncludesConfiguredDefaultAndSelectablePresets(t *testing.T) {
	voices := AvailableVoices("custom-local-voice")
	expectedAvatars := map[string]string{
		DefaultVoiceID:            "lessac",
		"en_US-amy-medium":        "amy",
		"en_US-ryan-medium":       "ryan",
		"en_US-hfc_female-medium": "ava",
		"en_US-hfc_male-medium":   "ethan",
	}
	for _, id := range []string{
		DefaultVoiceID,
		"en_US-amy-medium",
		"en_US-ryan-medium",
		"en_US-hfc_female-medium",
		"en_US-hfc_male-medium",
		"custom-local-voice",
	} {
		if !IsAvailableVoice(voices, id) {
			t.Errorf("available voices do not include %q", id)
		}
	}
	for _, voice := range voices {
		if expectedAvatar, ok := expectedAvatars[voice.ID]; ok && voice.Avatar != expectedAvatar {
			t.Errorf("voice %q avatar = %q, want %q", voice.ID, voice.Avatar, expectedAvatar)
		}
	}
	if IsAvailableVoice(voices, "../voice") {
		t.Fatal("available voices accepted an unlisted model")
	}
}
