package config

// Sound is where a session's sound plays: nowhere, the zero value, on this
// computer, or on the remote machine. In a config file it is
// `sound = "local"` or `sound = "remote"`, and no key is off, which is what
// FreeRDP does unless told otherwise.
type Sound string

// The places sound can play. SoundOff has a config file word too, "off", for
// a hand-written file; a save writes no key for it.
const (
	SoundOff    Sound = ""
	SoundLocal  Sound = "local"
	SoundRemote Sound = "remote"
)

// String is the setting in words, such as "sound played here"; empty when it
// is off.
func (s Sound) String() string {
	switch s {
	case SoundLocal:
		return "sound played here"
	case SoundRemote:
		return "sound played there"
	case SoundOff:
	}
	return ""
}

func assignSound(m map[string]any, dst *Sound) error {
	var s string
	if err := assignString(m, "sound", &s, true); err != nil {
		return err
	}
	if s == "off" {
		s = ""
	}
	*dst = Sound(s)
	return nil
}

func validateSound(s Sound) error {
	switch s {
	case SoundOff, SoundLocal, SoundRemote:
		return nil
	}
	return &FieldError{Field: "sound", Msg: `must be "local", "remote" or "off"`}
}
