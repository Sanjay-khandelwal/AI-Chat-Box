package voice

import "testing"

func TestAvailableVoicesIncludesConfiguredDefaultAndSelectablePresets(t *testing.T) {
	voices := AvailableVoices("custom-local-voice")
	for _, id := range []string{
		DefaultVoiceID,
		"en_US-amy-medium",
		"en_US-ryan-medium",
		"custom-local-voice",
	} {
		if !IsAvailableVoice(voices, id) {
			t.Errorf("available voices do not include %q", id)
		}
	}
	if IsAvailableVoice(voices, "../voice") {
		t.Fatal("available voices accepted an unlisted model")
	}
}
