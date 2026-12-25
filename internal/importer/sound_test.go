package importer

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/gaius-codius/wicket/internal/config"
)

// left lists the settings an import says it left off.
func left(imp config.Import) string {
	var s []string
	for _, d := range imp.Refused {
		s = append(s, d.Setting)
	}
	return strings.Join(s, ",")
}

// A file that does not say where the sound plays imports with it off, and a
// note. Only a clear 1 turns the microphone on.
func TestParseRDP_Sound(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		lines string
		sound config.Sound
		mic   bool
		left  string
	}{
		{"", config.SoundOff, false, "sound"},
		{"audiomode:i:0\n", config.SoundLocal, false, ""},
		{"audiomode:i:1\n", config.SoundRemote, false, ""},
		{"audiomode:i:2\n", config.SoundOff, false, ""},
		{"audiomode:i:7\n", config.SoundOff, false, ""},
		{"audiomode:i:-1\n", config.SoundOff, false, "sound"},
		{"audiomode:i:\n", config.SoundOff, false, "sound"},
		{"audiomode:s:loud\n", config.SoundOff, false, "sound"},
		{"audiomode:i:2\naudiocapturemode:i:1\n", config.SoundOff, true, ""},
		{"audiomode:i:0\naudiocapturemode:i:0\n", config.SoundLocal, false, ""},
		{"audiomode:i:0\naudiocapturemode:i:-1\n", config.SoundLocal, false, ""},
		{"audiomode:i:0\naudiocapturemode:i:2\n", config.SoundLocal, false, "microphone"},
		{"audiocapturemode:i:1\n", config.SoundOff, true, "sound"},
		// The wrong type is no setting, and overrides none.
		{"audiomode:i:2\naudiocapturemode:I:1\naudiocapturemode: i :1\n", config.SoundOff, false, ""},
		{"audiomode:i:2\naudiocapturemode:s:1\n", config.SoundOff, false, ""},
		{"audiomode:i:1\naudiomode:s:0\naudiocapturemode:i:0\naudiocapturemode:b:1\n", config.SoundRemote, false, ""},
	} {
		p, _, err := ParseRDP([]byte("full address:s:h\nusername:s:u\n"+tc.lines), "work")
		if err != nil {
			t.Fatal(err)
		}
		if p.Sound != tc.sound || p.Microphone != tc.mic || left(p) != tc.left {
			t.Errorf("%q: sound %q, microphone %v, left off %q", tc.lines, p.Sound, p.Microphone, left(p))
		}
	}
}

// Remmina's local sound opens the microphone in newer versions. The import
// leaves it off unless the file's own microphone setting is on, and says so.
func TestParseRemmina_Sound(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		lines string
		sound config.Sound
		mic   bool
		left  string
	}{
		{"", config.SoundOff, false, ""},
		{"sound=off\n", config.SoundOff, false, ""},
		{"sound=remote\n", config.SoundRemote, false, ""},
		{"sound=local\n", config.SoundLocal, false, "microphone"},
		{"sound=local\nmicrophone=0\n", config.SoundLocal, false, "microphone"},
		{"sound=local,22050,2\n", config.SoundLocal, false, "microphone"},
		{"sound=local\nmicrophone=1\n", config.SoundLocal, true, ""},
		{"sound=loud\n", config.SoundOff, false, ""},
		{"microphone= \n", config.SoundOff, false, ""},
		{"microphone=false\n", config.SoundOff, false, ""},
		{"microphone=1\n", config.SoundOff, true, ""},
		{"microphone=0\n[REMMINA]\nmicrophone=1\nsound=local\n", config.SoundOff, false, ""},
		{"microphone=sys:alsa,dev:hw:2\n", config.SoundOff, false, "microphone"},
		{"sound=local\nmicrophone=sys:alsa\n", config.SoundLocal, false, "microphone"},
	} {
		p, _, err := ParseRemmina([]byte("[remmina]\nprotocol=RDP\nserver=h\nusername=u\n"+tc.lines), "work.remmina")
		if err != nil {
			t.Fatal(err)
		}
		if p.Sound != tc.sound || p.Microphone != tc.mic || left(p) != tc.left {
			t.Errorf("%q: sound %q, microphone %v, left off %q", tc.lines, p.Sound, p.Microphone, left(p))
		}
	}
}

func TestImport_SoundFixtures(t *testing.T) {
	t.Parallel()
	for name, want := range map[string]struct {
		sound config.Sound
		mic   bool
	}{
		"sound-local.rdp":          {config.SoundLocal, false},
		"sound-remote.rdp":         {config.SoundRemote, false},
		"plain.rdp":                {config.SoundOff, false},
		"microphone.rdp":           {config.SoundOff, true},
		"sound-local.remmina":      {config.SoundLocal, true},
		"sound-local-only.remmina": {config.SoundLocal, false},
		"sound-remote.remmina":     {config.SoundRemote, false},
		"windowed.remmina":         {config.SoundOff, false},
		"microphone.remmina":       {config.SoundOff, true},
	} {
		parse := ParseRDPFile
		if filepath.Ext(name) == ".remmina" {
			parse = ParseRemminaFile
		}
		p, _, err := parse(filepath.Join("testdata", name))
		if err != nil {
			t.Fatal(err)
		}
		if p.Sound != want.sound || p.Microphone != want.mic {
			t.Errorf("%s: sound %q, microphone %v", name, p.Sound, p.Microphone)
		}
	}
}

func TestWriteSummary_Sound(t *testing.T) {
	t.Parallel()
	silent, _, err := ParseRDP([]byte("full address:s:h\nusername:s:u\naudiocapturemode:i:1\n"), "silent")
	if err != nil {
		t.Fatal(err)
	}
	local, _, err := ParseRemminaFile(filepath.Join("testdata", "sound-local-only.remmina"))
	if err != nil {
		t.Fatal(err)
	}
	accepted, skipped, dropped := config.PlanProfiles(nil, []config.Import{silent, local}, false)
	var b strings.Builder
	WriteSummary(&b, accepted, dropped, skipped)
	for _, want := range []string{
		"silent (u; microphone on)", "sound-local-only (alice; sound played here)",
		"\nsilent: sound left off: ", "\nsound-local-only: microphone left off: ",
	} {
		if !strings.Contains(b.String(), want) {
			t.Errorf("summary lacks %q:\n%s", want, b.String())
		}
	}
}
