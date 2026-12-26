package config

import (
	"os"
	"slices"
	"strings"
	"testing"
)

const monitorsHead = "[[profiles]]\nid = \"11111111-1111-4111-8111-111111111111\"\nname = \"work\"\nhost = \"h\"\nuser = \"u\"\n"

func TestMonitors_Load(t *testing.T) {
	sixteen := "0, 1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 15"
	for _, tc := range []struct {
		value string
		want  Monitors
		err   string
	}{
		{"[1, 0]", Monitors{1, 0}, ""},
		{"[65535]", Monitors{65535}, ""},
		{"[" + sixteen + "]", Monitors{0, 1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 15}, ""},
		{"[]", nil, ""},
		{"[" + sixteen + ", 16]", nil, "at most 16"},
		{"[65536]", nil, "not between 0 and 65535"},
		{"[-1]", nil, "not between 0 and 65535"},
		{"[1, 0, 1]", nil, "1 is there twice"},
		{`["1"]`, nil, "list of monitor numbers"},
		{"[1.0]", nil, "list of monitor numbers"},
		{"1", nil, "list of monitor numbers"},
		{`"0,1"`, nil, "list of monitor numbers"},
	} {
		t.Run(tc.value, func(t *testing.T) {
			c, err := Open(writeTOML(t, monitorsHead+"monitors = "+tc.value+"\n"))
			if tc.err != "" {
				if err == nil || !strings.Contains(err.Error(), "monitors") || !strings.Contains(err.Error(), tc.err) {
					t.Fatalf("err %v, want %q", err, tc.err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			p, _ := c.Profile("work")
			if !slices.Equal(p.Monitors, tc.want) {
				t.Fatalf("loaded %v, want %v", p.Monitors, tc.want)
			}
			// A list means those monitors, full screen, without the other keys.
			if on := len(tc.want) > 0; p.Multimon != on || p.Fullscreen != on {
				t.Fatalf("multimon %v fullscreen %v, want both %v", p.Multimon, p.Fullscreen, on)
			}
		})
	}
}

func TestParseMonitors(t *testing.T) {
	for _, tc := range []struct {
		in   string
		want Monitors
		bad  bool
	}{
		{"3,4", Monitors{3, 4}, false},
		{" 4 , 3 ", Monitors{4, 3}, false},
		{"1 0", Monitors{1, 0}, false},
		{"", nil, false},
		{" , ", nil, false},
		{"a", nil, true},
		{"1;2", nil, true},
		{"-1", nil, true},
		{"2,2", nil, true},
		{"65536", nil, true},
		{"99999999999999999999", nil, true},
	} {
		got, err := ParseMonitors(tc.in)
		if (err != nil) != tc.bad || !slices.Equal(got, tc.want) {
			t.Errorf("%q: %v, %v", tc.in, got, err)
		}
	}
}

// A save writes the list beside multimon, changes it in place, and takes it
// away, with the rest of the file as it was.
func TestMonitors_Save(t *testing.T) {
	path := writeTOML(t, monitorsHead+"admin = true # keep\n")
	save := func(edit func(*Profile)) string {
		t.Helper()
		c, err := Open(path)
		if err != nil {
			t.Fatal(err)
		}
		p, _ := c.Profile("work")
		edit(&p)
		if err := c.Upsert(p, "work"); err != nil {
			t.Fatal(err)
		}
		return readMonitorsFile(t, path)
	}
	got := save(func(p *Profile) { p.Multimon, p.Fullscreen, p.Monitors = true, true, Monitors{1, 0} })
	if !strings.Contains(got, "monitors = [1, 0]\n") || !strings.Contains(got, "multimon = true\n") {
		t.Fatalf("list not saved:\n%s", got)
	}
	if again := save(func(*Profile) {}); again != got {
		t.Fatalf("an unchanged save rewrote:\n%s", again)
	}
	got = save(func(p *Profile) { p.Monitors = Monitors{0} })
	if !strings.Contains(got, "monitors = [0]\n") {
		t.Fatalf("list not changed:\n%s", got)
	}
	got = save(func(p *Profile) { p.Multimon, p.Monitors = false, nil })
	if strings.Contains(got, "monitors") || strings.Contains(got, "multimon") || !strings.Contains(got, "admin = true # keep\n") {
		t.Fatalf("list not taken away:\n%s", got)
	}
}

// Comments inside the list stay while it does, and losing one is told.
func TestMonitors_CommentsInTheList(t *testing.T) {
	list := "monitors = [\n  1, # left\n  0,\n]\n"
	for _, tc := range []struct {
		name string
		edit func(*Profile)
		kept bool
	}{
		{"another setting", func(p *Profile) { p.Admin = true }, true},
		{"the list", func(p *Profile) { p.Monitors = Monitors{1} }, false},
		{"no list", func(p *Profile) { p.Monitors = nil }, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			path := writeTOML(t, monitorsHead+"fullscreen = true\nmultimon = true\n"+list)
			c, err := Open(path)
			if err != nil {
				t.Fatal(err)
			}
			p, _ := c.Profile("work")
			tc.edit(&p)
			if err := c.Upsert(p, "work"); err != nil {
				t.Fatal(err)
			}
			if got := strings.Contains(readMonitorsFile(t, path), list); got != tc.kept || c.LostComments() == tc.kept {
				t.Fatalf("kept %v, lost %v:\n%s", got, c.LostComments(), readMonitorsFile(t, path))
			}
		})
	}
}

// An empty list someone wrote is not a change to make on their behalf.
func TestMonitors_EmptyListStays(t *testing.T) {
	path := writeTOML(t, monitorsHead+"monitors = [] # all\n")
	c, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	p, _ := c.Profile("work")
	p.Admin = true
	if err := c.Upsert(p, "work"); err != nil {
		t.Fatal(err)
	}
	if got := readMonitorsFile(t, path); !strings.Contains(got, "monitors = [] # all\n") {
		t.Fatalf("got:\n%s", got)
	}
}

func TestMonitors_SaveRefusesBadLists(t *testing.T) {
	for _, m := range []Monitors{{-1}, {65536}, {2, 2}, make(Monitors, 17)} {
		p := DefaultProfile()
		p.Name, p.Host, p.User, p.Monitors = "work", "h", "u", m
		if err := ValidateProfile(p); err == nil || !strings.Contains(err.Error(), "monitors") {
			t.Errorf("%v: %v", m, err)
		}
	}
}

func TestMonitors_CloneIsItsOwn(t *testing.T) {
	p := Profile{Monitors: Monitors{1, 0}}
	q := p.Clone()
	q.Monitors[0] = 9
	if p.Monitors[0] != 1 {
		t.Fatal("a clone's list is the original's")
	}
}

func readMonitorsFile(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}
