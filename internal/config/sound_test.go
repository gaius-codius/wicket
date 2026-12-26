package config

import (
	"errors"
	"os"
	"testing"
)

// Each change edits only its own line, and off leaves no key.
func TestSound_SavesInPlace(t *testing.T) {
	t.Parallel()
	path := writeTOML(t, printerHead)
	for _, step := range []struct {
		sound Sound
		mic   bool
		lines string
	}{
		{SoundOff, false, ""},
		{SoundLocal, false, "sound = \"local\"\n"},
		{SoundRemote, true, "sound = \"remote\"\nmicrophone = true\n"},
		{SoundOff, true, "microphone = true\n"},
		{SoundOff, false, ""},
	} {
		c, err := Open(path)
		if err != nil {
			t.Fatal(err)
		}
		p, _ := c.Profile("work")
		p.Sound, p.Microphone = step.sound, step.mic
		if err := c.Upsert(p, "work"); err != nil {
			t.Fatal(err)
		}
		if raw, _ := os.ReadFile(path); string(raw) != printerHead+step.lines {
			t.Fatalf("%+v wrote:\n%s", step, raw)
		}
		c, err = Open(path)
		if err != nil {
			t.Fatal(err)
		}
		if p, _ := c.Profile("work"); p.Sound != step.sound || p.Microphone != step.mic {
			t.Fatalf("%+v reads back as %q, %v", step, p.Sound, p.Microphone)
		}
	}
}

func TestSound_Load(t *testing.T) {
	t.Parallel()
	for value, want := range map[string]Sound{`"local"`: SoundLocal, `" remote "`: SoundRemote, `"off"`: SoundOff, `""`: SoundOff} {
		c, err := Open(writeTOML(t, printerHead+"sound = "+value+"\n"))
		if err != nil {
			t.Errorf("%s: %v", value, err)
			continue
		}
		if p, _ := c.Profile("work"); p.Sound != want || p.Microphone {
			t.Errorf("%s loads as %q, microphone %v", value, p.Sound, p.Microphone)
		}
	}
	for line, field := range map[string]string{
		`sound = "Local"`: "sound", `sound = "loud"`: "sound", `sound = true`: "sound", `sound = 0`: "sound",
		`microphone = "local"`: "microphone", `microphone = 1`: "microphone",
	} {
		_, err := Open(writeTOML(t, printerHead+line+"\n"))
		if fe, ok := errors.AsType[*FieldError](err); !ok || fe.Field != field {
			t.Errorf("%s: err %v, want one about %s", line, err, field)
		}
	}
}
