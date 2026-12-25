package config

import (
	"errors"
	"os"
	"strings"
	"testing"
)

const printerHead = "# mine\n[[profiles]]\nid = \"00000000-0000-4000-8000-000000000001\"\nname = \"work\" # why\nhost = \"h\"\nuser = \"u\"\n"

// Each change of the setting, between its two types included, edits only its
// own line, and off leaves no key.
func TestPrinter_SavesInPlace(t *testing.T) {
	t.Parallel()
	path := writeTOML(t, printerHead)
	all, named := Printer{All: true}, Printer{Name: "Front desk"}
	for _, step := range []struct {
		printer Printer
		line    string
	}{
		{Printer{}, ""},
		{all, "printer = true\n"},
		{named, "printer = \"Front desk\"\n"},
		{named, "printer = \"Front desk\"\n"},
		{all, "printer = true\n"},
		{Printer{}, ""},
		// A printer called "true" is a name, not the switch.
		{Printer{Name: "true"}, "printer = \"true\"\n"},
	} {
		c, err := Open(path)
		if err != nil {
			t.Fatal(err)
		}
		p, _ := c.Profile("work")
		p.Printer = step.printer
		if err := c.Upsert(p, "work"); err != nil {
			t.Fatal(err)
		}
		if raw, _ := os.ReadFile(path); string(raw) != printerHead+step.line {
			t.Fatalf("%+v wrote:\n%s\nwant:\n%s", step.printer, raw, printerHead+step.line)
		}
		c, err = Open(path)
		if err != nil {
			t.Fatal(err)
		}
		if p, _ := c.Profile("work"); p.Printer != step.printer {
			t.Fatalf("reads back %+v, want %+v", p.Printer, step.printer)
		}
	}
}

func TestPrinter_Load(t *testing.T) {
	t.Parallel()
	for value, want := range map[string]Printer{
		`false`:      {},
		`""`:         {},
		`"  "`:       {},
		`true`:       {All: true},
		`" Office "`: {Name: "Office"},
		`"a b/c:d"`:  {Name: "a b/c:d"},
	} {
		c, err := Open(writeTOML(t, printerHead+"printer = "+value+"\n"))
		if err != nil {
			t.Errorf("%s: %v", value, err)
			continue
		}
		if p, _ := c.Profile("work"); p.Printer != want {
			t.Errorf("%s loads as %+v, want %+v", value, p.Printer, want)
		}
	}
	for _, value := range []string{`1`, `["Office"]`, `{ name = "Office" }`, `"a,b"`, `"Bob's"`, `'a"b'`, `"a\nb"`} {
		_, err := Open(writeTOML(t, printerHead+"printer = "+value+"\n"))
		if fe, ok := errors.AsType[*FieldError](err); !ok || fe.Field != "printer" {
			t.Errorf("%s: err %v, want one about printer", value, err)
		}
	}
}

// What a file cannot say, a caller must not either.
func TestValidateProfile_Printer(t *testing.T) {
	t.Parallel()
	for _, pr := range []Printer{{All: true, Name: "Office"}, {Name: " Office"}, {Name: " "}} {
		p := validProfile()
		p.Printer = pr
		if err := ValidateProfile(p); err == nil || !strings.HasPrefix(err.Error(), "printer: ") {
			t.Errorf("%+v: err %v", pr, err)
		}
	}
}
