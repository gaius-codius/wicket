package tui

import (
	"strings"
	"testing"

	"github.com/gaius-codius/wicket/internal/config"
	"github.com/gaius-codius/wicket/internal/secret"
)

// The sound row goes round its choices either way, and never moves the
// microphone, which has a switch of its own.
func TestForm_SoundAndMicrophoneSave(t *testing.T) {
	h := newHarness(t, fixtureTOML("work", "h", "u"), secret.NewMemory())
	for _, step := range []struct {
		field int
		key   string
		sound config.Sound
		mic   bool
	}{
		{fieldSound, "right", config.SoundLocal, false},
		{fieldSound, "l", config.SoundRemote, false},
		{fieldMicrophone, "space", config.SoundRemote, true},
		{fieldSound, "space", config.SoundOff, true},
		{fieldSound, "left", config.SoundRemote, true},
		{fieldMicrophone, "enter", config.SoundRemote, false},
		{fieldSound, "h", config.SoundLocal, false},
	} {
		h.m = focusField(t, press(h.m, "e"), step.field)
		h.m = press(h.m, step.key)
		h.m = press(h.m, "ctrl+s")
		if h.m.view != viewList {
			t.Fatalf("save failed: %s", h.m.form.err)
		}
		if p, _ := h.m.app.Cfg.Profile("work"); p.Sound != step.sound || p.Microphone != step.mic {
			t.Fatalf("%+v saved sound %q, microphone %v", step, p.Sound, p.Microphone)
		}
	}
}

// The microphone shows in the details however much else is shared, in
// every layout with room for details.
func TestDetails_MicrophoneIsNotCutOff(t *testing.T) {
	cfg := fixtureTOML("work", "h", "u") + "printer = true\nsound = \"local\"\nmicrophone = true\nshare_home = true\n"
	for _, width := range []int{120, 100, 80, 60} {
		out := stripANSI(sized(t, cfg, width, 30).render())
		if !strings.Contains(out, "microphone") {
			t.Errorf("width %d:\n%s", width, out)
		}
	}
}
