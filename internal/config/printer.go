package config

import "strings"

// Printer is which local printers a profile shares with the remote machine:
// none, the zero value, all of them, or one by name. In a config file it is
// `printer = true` for all and `printer = "NAME"` for one, so no printer's
// name is taken by a word that means something else.
type Printer struct {
	All bool
	// Name is the one printer shared, as CUPS names it. It is empty when All
	// is set.
	Name string
}

// Shared reports whether any printer is shared.
func (p Printer) Shared() bool { return p.All || p.Name != "" }

// String is the setting in words, such as "all printers"; empty when no
// printer is shared.
func (p Printer) String() string {
	switch {
	case p.All:
		return "all printers"
	case p.Name != "":
		return "printer " + p.Name
	}
	return ""
}

// tomlValue is what a profile's printer key holds, or nil for no key.
func (p Printer) tomlValue() any {
	switch {
	case p.All:
		return true
	case p.Name != "":
		return p.Name
	}
	return nil
}

func assignPrinter(m map[string]any, dst *Printer) error {
	v, ok := m["printer"]
	if !ok {
		return nil
	}
	switch v := v.(type) {
	case bool:
		*dst = Printer{All: v}
	case string:
		*dst = Printer{Name: strings.TrimSpace(v)}
	default:
		return &FieldError{Field: "printer", Msg: "must be true, false or a printer's name"}
	}
	return nil
}

// validatePrinter refuses a name FreeRDP would not read back as it is: it
// splits /printer at commas, into a name and a driver, and takes quotes as
// its own.
func validatePrinter(p Printer) error {
	switch {
	case p.All && p.Name != "":
		return &FieldError{Field: "printer", Msg: "must be all printers or one, not both"}
	case p.Name != strings.TrimSpace(p.Name):
		return &FieldError{Field: "printer", Msg: "must not have leading or trailing whitespace"}
	case hasControl(p.Name):
		return &FieldError{Field: "printer", Msg: "must not contain control characters"}
	case strings.ContainsAny(p.Name, `,"'`):
		return &FieldError{Field: "printer", Msg: "must not contain a comma or a quote"}
	}
	return nil
}
