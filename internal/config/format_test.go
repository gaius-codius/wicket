package config

import (
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"
)

// withStableIDs makes newProfileID deterministic for golden TOML tests.

var profileIDLine = regexp.MustCompile(`(?m)^[ \t]*id = "[^"]*"\r?\n`)

// stripProfileIDs drops backfilled id keys so comment-preservation tests
// still compare the layout they care about.
func stripProfileIDs(s string) string { return profileIDLine.ReplaceAllString(s, "") }

func withStableIDs(t *testing.T) {
	t.Helper()
	n := 0
	newProfileID = func() string {
		n++
		return fmt.Sprintf("00000000-0000-4000-8000-%012d", n)
	}
	t.Cleanup(func() { newProfileID = randomProfileID })
}

var updateGolden = flag.Bool("update", false, "rewrite the golden files in testdata/preserve")

// A save edits config.toml in place: comments, blank lines, key order,
// quoting and alignment outside what changed come out byte for byte as
// they went in. Each case applies one save to hand.toml and compares the
// result with its golden file.
func TestSave_KeepsTheFileAsWritten(t *testing.T) {
	withStableIDs(t)
	// IDs are sequential for goldens; not parallel-safe with withStableIDs.
	cases := []struct {
		name string
		save func(t *testing.T, c *Config)
	}{
		{"edit", func(t *testing.T, c *Config) {
			t.Helper()
			p, _ := c.Profile("work")
			p.User = "alice"
			p.Scale = 180
			upsert(t, c, p, "work")
		}},
		{"edit-keys", func(t *testing.T, c *Config) {
			t.Helper()
			// Clearing domain drops its line; a new size and a non-default
			// setting go after the profile's last key.
			p, _ := c.Profile("work")
			p.Domain = ""
			p.Size = "100%"
			p.ShareHome = true
			upsert(t, c, p, "work")
		}},
		{"rename-lab", func(t *testing.T, c *Config) {
			t.Helper()
			p, _ := c.Profile("lab")
			p.Name = "lab-2"
			upsert(t, c, p, "lab")
		}},
		{"add", func(t *testing.T, c *Config) {
			t.Helper()
			upsert(t, c, Profile{
				Name: "new", Host: "h", User: "u", Client: DefaultClient,
				DynamicResolution: true, Scale: 100, Clipboard: true,
			}, "")
		}},
		{"delete-middle", func(t *testing.T, c *Config) {
			t.Helper()
			remove(t, c, "lab")
		}},
		{"delete-first", func(t *testing.T, c *Config) {
			t.Helper()
			remove(t, c, "work")
		}},
		{"delete-last", func(t *testing.T, c *Config) {
			t.Helper()
			remove(t, c, "spare")
		}},
	}
	src, err := os.ReadFile(filepath.Join("testdata", "preserve", "hand.toml"))
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			path := writeTOML(t, string(src))
			c, err := Open(path)
			if err != nil {
				t.Fatal(err)
			}
			tc.save(t, c)
			if c.Rewrote() {
				t.Fatal("rewrote the file in full")
			}
			got, _ := os.ReadFile(path)
			golden(t, filepath.Join("testdata", "preserve", tc.name+".toml"), got)
		})
	}
}

func upsert(t *testing.T, c *Config, p Profile, except string) {
	t.Helper()
	if err := c.Upsert(p, except); err != nil {
		t.Fatal(err)
	}
}

func remove(t *testing.T, c *Config, name string) {
	t.Helper()
	if err := c.Remove(name); err != nil {
		t.Fatal(err)
	}
}

func golden(t *testing.T, path string, got []byte) {
	t.Helper()
	if *updateGolden {
		if err := os.WriteFile(path, got, 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if stripProfileIDs(string(got)) != stripProfileIDs(string(want)) {
		t.Fatalf("got:\n%s\nwant:\n%s", got, want)
	}
}

// Profiles written as an inline array cannot be patched. The save still
// happens, as a full rewrite, and says so.
func TestSave_FallsBackToARewrite(t *testing.T) {
	t.Parallel()
	path := writeTOML(t, `# gone after the rewrite
profiles = [{ name = "work", host = "h", user = "u" }]

[general]
`)
	c, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	p, _ := c.Profile("work")
	p.User = "u2"
	upsert(t, c, p, "work")
	got, _ := os.ReadFile(path)
	// Inline-array layouts cannot be patched; Open (to add ids) or the save
	// must rewrite into [[profiles]] form and drop the orphan comment.
	if strings.Contains(string(got), "# gone") || !strings.Contains(string(got), "[[profiles]]") {
		t.Fatalf("not a full rewrite:\n%s", got)
	}
	c2, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	if q, _ := c2.Profile("work"); q.User != "u2" {
		t.Fatalf("user %q", q.User)
	}
	// Once rewritten, the file is one a save can patch.
	p.Host = "h2"
	upsert(t, c2, p, "work")
	if c2.Rewrote() {
		t.Fatal("the rewritten file could not be patched")
	}
}

// A file with Windows line endings, or none at the end, keeps them.
func TestSave_LineEndings(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct{ name, src, want string }{
		{
			"crlf",
			"[general]\r\n\r\n[[profiles]]\r\nname = \"work\"\r\nhost = \"h\"\r\nuser = \"u\"\r\n",
			"[general]\r\n\r\n[[profiles]]\r\nname = \"work\"\r\nhost = \"h\"\r\nuser = \"u\"\r\nsize = \"100%\"\r\n" +
				"\r\n[[profiles]]\r\nname = \"new\"\r\nhost = \"h\"\r\nuser = \"u\"\r\nclient = \"sdl-freerdp3\"\r\n" +
				"fullscreen = false\r\ndynamic_resolution = true\r\nscale = 100\r\n",
		},
		{
			"no final newline",
			"[general]\n\n[[profiles]]\nname = \"work\"\nhost = \"h\"\nuser = \"u\"",
			"[general]\n\n[[profiles]]\nname = \"work\"\nhost = \"h\"\nuser = \"u\"\nsize = \"100%\"\n" +
				"\n[[profiles]]\nname = \"new\"\nhost = \"h\"\nuser = \"u\"\nclient = \"sdl-freerdp3\"\n" +
				"fullscreen = false\ndynamic_resolution = true\nscale = 100\n",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			path := writeTOML(t, tc.src)
			c, err := Open(path)
			if err != nil {
				t.Fatal(err)
			}
			p, _ := c.Profile("work")
			p.Size = "100%"
			upsert(t, c, p, "work")
			upsert(t, c, Profile{
				Name: "new", Host: "h", User: "u", Client: DefaultClient,
				DynamicResolution: true, Scale: 100, Clipboard: true,
			}, "")
			if c.Rewrote() {
				t.Fatal("rewrote the file in full")
			}
			got, _ := os.ReadFile(path)
			if stripProfileIDs(string(got)) != stripProfileIDs(tc.want) {
				t.Fatalf("got:\n%q\nwant:\n%q", got, tc.want)
			}
		})
	}
}

// The decoder has the last word on a patch. A secret inside an inline table
// is stripped from the document but is beyond a line-by-line patch, so the
// patched file would still hold it; the save must see that and rewrite the
// file instead.
func TestSave_RewritesWhenAPatchWouldBeWrong(t *testing.T) {
	t.Parallel()
	path := writeTOML(t, `[general]

[[profiles]]
id = "00000000-0000-4000-8000-000000000001"
name = "work"
host = "h"
user = "u"
extra = { password = "hunter2", keep = 1 }
`)
	c, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	p, _ := c.Profile("work")
	p.User = "u2"
	upsert(t, c, p, "work")
	if !c.Rewrote() {
		t.Fatal("Rewrote() = false")
	}
	got, _ := os.ReadFile(path)
	if strings.Contains(string(got), "hunter2") {
		t.Fatalf("secret survived:\n%s", got)
	}
}

// Whatever the file holds, the patch either declines it or produces a file
// that reads back as exactly the document being saved, and never panics.
// render would catch a wrong patch and fall back, so this calls patch
// directly: a patch that only render's check stops is still a bug.
func FuzzSave(f *testing.F) {
	for _, name := range []string{"hand", "edit", "add", "delete-last"} {
		b, err := os.ReadFile(filepath.Join("testdata", "preserve", name+".toml"))
		if err != nil {
			f.Fatal(err)
		}
		f.Add(b, uint8(0))
		f.Add(b, uint8(1))
	}
	f.Add([]byte("profiles = [{ name = \"a\", host = \"h\", user = \"u\" }]\n"), uint8(0))
	f.Add([]byte("[[profiles]]\nname = \"a\"\nhost = \"h\"\nuser = \"u\"\nx = \"\"\"\n[[profiles]]\n\"\"\""), uint8(0))
	f.Add([]byte("[[profiles]]\nname = \"a\"\nhost = \"h\"\nuser = \"u\"\npassword = \"x\""), uint8(0))
	const profile = "[[profiles]]\nname = \"a\"\nhost = \"h\"\nuser = \"u\"\n"
	for _, op := range []uint8{0, 2} {
		f.Add([]byte(profile+"shares = [{ path = \"/srv\", \"a b\" = [1], ro = true }]\n"), op)
		f.Add([]byte(profile+"shares = [{ path = \"/srv\", x = { y = 1.5, z = 07:32:00 }, d = 2026-01-02 }]\n"), op)
		f.Add([]byte(profile+"shares = [{ path = \"/srv\", password = \"x\" }]\n"), op)
	}
	for _, op := range []uint8{0, 4, 8, 12} {
		f.Add([]byte(profile+"monitors = [\n  1, # left\n  0,\n]\nmultimon = true\n"), op)
	}
	for _, op := range []uint8{0, 16, 32} {
		f.Add([]byte(profile+"gateway = \"gw\" # ours\ngateway_direct_first = true\n"), op)
		f.Add([]byte(profile+"gateway = '' # none\ngateway_direct_first = false # yet\n"), op)
	}
	f.Fuzz(func(t *testing.T, src []byte, op uint8) {
		d, err := parseDocument(src)
		if err != nil {
			return
		}
		if _, err := d.typedProfiles(); err != nil {
			return
		}
		switch {
		case op%2 == 1 && len(d.profiles) > 0:
			d.removeProfile(0)
		case len(d.profiles) > 0:
			p, err := profileFromTable(d.profiles[0])
			if err != nil {
				return
			}
			p.User += "x"
			p.Size = "100%"
			if op&2 != 0 {
				p.Shares = append(p.Shares, Share{Path: "/fuzz-new"})
			}
			switch op & 12 {
			case 4:
				p.Multimon, p.Monitors = true, Monitors{3, 2}
			case 8:
				p.Multimon, p.Monitors = false, nil
			}
			switch op & 48 {
			case 16:
				p.Gateway, p.GatewayDirectFirst = "[2001:db8::1]:8443", true
			case 32:
				p.Gateway, p.GatewayDirectFirst = "", false
			}
			d.setProfile(0, applyProfile(d.profiles[0], p))
			fallthrough
		default:
			d.addProfile(applyProfile(nil, Profile{
				Name: "fuzz-new", Host: "h", User: "u",
				Client: DefaultClient, Scale: 100,
			}))
		}
		out, err := d.patch()
		if err == nil && !d.matches(out) {
			// A secret inside an inline value is beyond a line-by-line patch,
			// and render's to catch.
			if got, err := parseDocument(out); err == nil && len(got.warnings) > 0 {
				full, patched, err := d.render()
				if err != nil {
					t.Fatal(err)
				}
				clean, err := parseDocument(full)
				if err != nil || patched || len(clean.warnings) > 0 {
					t.Fatalf("patched %v, %v; secret kept:\n%s", patched, err, full)
				}
				return
			}
			t.Fatalf("patch reads back as something else:\n%s", out)
		}
	})
}

// Cases from review, each once a lost comment, a stray line or a needless
// full rewrite. want is the whole file after the save.
func TestSave_ReviewCases(t *testing.T) {
	t.Parallel()
	prof := func(name string) string {
		return "[[profiles]]\nname = \"" + name + "\"\nhost = \"h\"\nuser = \"u\"\n"
	}
	cases := []struct {
		name, src string
		save      func(t *testing.T, c *Config)
		want      string
	}{
		{
			// A divider separated from the next header by a blank line is
			// about what follows, not about the profile deleted before it.
			name: "delete keeps the next section's divider",
			src:  "[general]\n\n# --- Work ---\n\n" + prof("a") + "\n# --- Home ---\n\n# the NAS\n" + prof("b"),
			save: func(t *testing.T, c *Config) {
				t.Helper()
				remove(t, c, "a")
			},
			want: "[general]\n\n# --- Work ---\n\n# --- Home ---\n\n# the NAS\n" + prof("b"),
		},
		{
			name: "delete keeps a note on the table after it",
			src:  "[general]\n\n" + prof("a") + "\n" + prof("b") + "\n# theme can also come from WICKET_THEME\n\n[ui]\ntheme = \"auto\"\n",
			save: func(t *testing.T, c *Config) {
				t.Helper()
				remove(t, c, "b")
			},
			want: "[general]\n\n" + prof("a") + "\n# theme can also come from WICKET_THEME\n\n[ui]\ntheme = \"auto\"\n",
		},
		{
			name: "delete keeps the file's own header comment",
			src:  "# my wicket config\n" + prof("a") + "\n" + prof("b"),
			save: func(t *testing.T, c *Config) {
				t.Helper()
				remove(t, c, "a")
			},
			want: "# my wicket config\n" + prof("b"),
		},
		{
			// A comment flush between two profiles could be about either,
			// so deleting the second keeps it.
			name: "delete keeps a comment flush under the profile before",
			src:  prof("a") + "# trailing note on a\n" + prof("b"),
			save: func(t *testing.T, c *Config) {
				t.Helper()
				remove(t, c, "b")
			},
			want: prof("a") + "# trailing note on a\n",
		},
		{
			name: "add goes after a comment flush under the last profile",
			src:  prof("a") + "# about a\n\n[ui]\ntheme = \"auto\"\n",
			save: func(t *testing.T, c *Config) {
				t.Helper()
				upsert(t, c, Profile{
					Name: "b", Host: "h", User: "u", Client: DefaultClient,
					DynamicResolution: true, Scale: 100, Clipboard: true,
				}, "")
			},
			want: prof("a") + "# about a\n\n[[profiles]]\nname = \"b\"\nhost = \"h\"\nuser = \"u\"\n" +
				"client = \"sdl-freerdp3\"\nfullscreen = false\ndynamic_resolution = true\nscale = 100\n" +
				"\n[ui]\ntheme = \"auto\"\n",
		},
		{
			// reflect.DeepEqual has NaN unequal to itself, which made every
			// save of this file a full rewrite.
			name: "nan elsewhere",
			src:  "# keep me\nnote = nan\n\n" + prof("a"),
			save: func(t *testing.T, c *Config) {
				t.Helper()
				p, _ := c.Profile("a")
				p.User = "u2"
				upsert(t, c, p, "a")
			},
			want: "# keep me\nnote = nan\n\n" + strings.Replace(prof("a"), `"u"`, `"u2"`, 1),
		},
		{
			name: "quoted key with an escape",
			src:  "# keep me\n\"a\\tb\" = 1\n\n" + prof("a"),
			save: func(t *testing.T, c *Config) {
				t.Helper()
				p, _ := c.Profile("a")
				p.User = "u2"
				upsert(t, c, p, "a")
			},
			want: "# keep me\n\"a\\tb\" = 1\n\n" + strings.Replace(prof("a"), `"u"`, `"u2"`, 1),
		},
		{
			// A \r\n inside a multi-line string says nothing about the
			// file's line endings.
			name: "crlf only inside a string",
			src:  "note = \"\"\"a\r\nb\"\"\"\n\n" + prof("a"),
			save: func(t *testing.T, c *Config) {
				t.Helper()
				p, _ := c.Profile("a")
				p.Size = "100%"
				upsert(t, c, p, "a")
			},
			want: "note = \"\"\"a\r\nb\"\"\"\n\n" + prof("a") + "size = \"100%\"\n",
		},
		{
			// The new key goes after the last line that stays, not after a
			// secret the save removes.
			name: "new key after a removed secret on the last line",
			src:  strings.TrimSuffix(prof("a"), "\n") + "\npassword = \"x\"",
			save: func(t *testing.T, c *Config) {
				t.Helper()
				p, _ := c.Profile("a")
				p.Size = "100%"
				upsert(t, c, p, "a")
			},
			want: prof("a") + "size = \"100%\"\n",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			path := writeTOML(t, tc.src)
			c, err := Open(path)
			if err != nil {
				t.Fatal(err)
			}
			tc.save(t, c)
			if c.Rewrote() {
				t.Fatal("rewrote the file in full")
			}
			got, _ := os.ReadFile(path)
			if stripProfileIDs(string(got)) != stripProfileIDs(tc.want) {
				t.Fatalf("got:\n%q\nwant:\n%q", got, tc.want)
			}
		})
	}
}

// The encoder writes a local date or time shifted by the machine's zone, so
// a patch must not be judged against its output: east of UTC that threw the
// correct patch away and wrote 1979-05-26 for 1979-05-27.
func TestSave_KeepsLocalDates(t *testing.T) {
	orig := time.Local
	time.Local = time.FixedZone("AEST", 10*60*60)
	t.Cleanup(func() { time.Local = orig })

	src := "[general]\nd = 1979-05-27\nt = 07:32:00\nldt = 1979-05-27T07:32:00\n\n" +
		"[[profiles]]\nname = \"a\"\nhost = \"h\"\nuser = \"u\"\n"
	path := writeTOML(t, src)
	c, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	p, _ := c.Profile("a")
	p.User = "u2"
	upsert(t, c, p, "a")
	if c.Rewrote() {
		t.Fatal("rewrote the file in full")
	}
	got, _ := os.ReadFile(path)
	if want := strings.Replace(src, `"u"`, `"u2"`, 1); stripProfileIDs(string(got)) != stripProfileIDs(want) {
		t.Fatalf("got:\n%s\nwant:\n%s", got, want)
	}
}

// A full rewrite must keep local dates and times. BurntSushi's encoder
// shifts them by the zone offset on date-local / time-local /
// datetime-local locations; encode wraps those values so they do not drift.
// Locations are built with a +10h offset so the regression shows even when
// the process itself runs in UTC (as CI usually does).
func TestEncode_KeepsLocalDates(t *testing.T) {
	t.Parallel()
	const offset = 10 * 60 * 60
	locDate := time.FixedZone("date-local", offset)
	locTime := time.FixedZone("time-local", offset)
	locDT := time.FixedZone("datetime-local", offset)
	d := &document{
		general: map[string]any{
			"d":   time.Date(1979, time.May, 27, 0, 0, 0, 0, locDate),
			"t":   time.Date(0, time.January, 1, 7, 32, 0, 0, locTime),
			"ldt": time.Date(1979, time.May, 27, 7, 32, 0, 0, locDT),
		},
		extras: map[string]any{},
	}
	first, err := d.encode()
	if err != nil {
		t.Fatal(err)
	}
	body := string(first)
	for _, want := range []string{
		"d = 1979-05-27",
		"t = 07:32:00",
		"ldt = 1979-05-27T07:32:00",
	} {
		if !strings.Contains(body, want) {
			t.Fatalf("missing %q in:\n%s", want, body)
		}
	}
	for _, bad := range []string{
		"1979-05-26",
		"21:32:00",
	} {
		if strings.Contains(body, bad) {
			t.Fatalf("shifted value %q in:\n%s", bad, body)
		}
	}

	// A second full rewrite must not keep drifting.
	again, err := parseDocument(first)
	if err != nil {
		t.Fatal(err)
	}
	second, err := again.encode()
	if err != nil {
		t.Fatal(err)
	}
	if string(second) != body {
		t.Fatalf("second encode drifted:\n%s\nvs\n%s", second, body)
	}
}

// Adding a profile and deleting it again gives back the file as it was
// after any backfilled profile ids have been written. A first save may add
// `id` keys to legacy profiles; the add/delete round-trip is measured from
// that baseline so the test still checks the patch, not the id migration.
func TestSave_AddThenDeleteIsANoOp(t *testing.T) {
	withStableIDs(t)
	hand, err := os.ReadFile(filepath.Join("testdata", "preserve", "hand.toml"))
	if err != nil {
		t.Fatal(err)
	}
	prof := "[[profiles]]\nname = \"a\"\nhost = \"h\"\nuser = \"u\"\n"
	for name, src := range map[string]string{
		"hand":             strings.Replace(string(hand), "  password = \"hunter2\"   # never do this\n", "", 1),
		"flush tail":       prof + "# tail\n",
		"table after":      prof + "# about a\n\n[ui]\ntheme = \"auto\"\n",
		"no final newline": strings.TrimSuffix(prof, "\n"),
		"no profiles":      "# just a comment\n[general]\n",
	} {
		t.Run(name, func(t *testing.T) {
			path := writeTOML(t, src)
			c, err := Open(path)
			if err != nil {
				t.Fatal(err)
			}
			if ps := c.Profiles(); len(ps) > 0 {
				upsert(t, c, ps[0], ps[0].Name)
			}
			want, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			upsert(t, c, Profile{
				Name: "new", Host: "h", User: "u", Client: DefaultClient,
				DynamicResolution: true, Scale: 100, Clipboard: true,
			}, "")
			remove(t, c, "new")
			if c.Rewrote() {
				t.Fatal("rewrote the file in full")
			}
			got, _ := os.ReadFile(path)
			if stripProfileIDs(string(got)) != stripProfileIDs(string(want)) {
				t.Fatalf("got:\n%q\nwant:\n%q", got, want)
			}
		})
	}
}

// The lists and shares a save sets go in place, leaving the rest of the file
// as written. No profile field is an []int yet, so this sets one on the
// document, as applyProfile will.
func TestPatch_IntegerList(t *testing.T) {
	t.Parallel()
	const head = "# mine\n[[profiles]]\nname = \"work\" # why\nhost = \"h\"\nuser = \"u\"\n"
	for _, tc := range []struct {
		name, src, want string
		set             []int
	}{
		{"added", head, head + "monitors = [0, 2]\n", []int{0, 2}},
		{"changed", head + "monitors = [1] # left\n", head + "monitors = [0, 2] # left\n", []int{0, 2}},
		{"unchanged", head + "monitors = [\n  0, # left\n  2,\n]\n", head + "monitors = [\n  0, # left\n  2,\n]\n", []int{0, 2}},
		{"emptied", head + "monitors = [1]\n", head + "monitors = []\n", []int{}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			d, err := parseDocument([]byte(tc.src))
			if err != nil {
				t.Fatal(err)
			}
			table := cloneMap(d.profiles[0])
			table["monitors"] = tc.set
			d.setProfile(0, table)
			got, patched, err := d.render()
			if err != nil {
				t.Fatal(err)
			}
			if !patched || string(got) != tc.want {
				t.Fatalf("patched %v, got:\n%s\nwant:\n%s", patched, got, tc.want)
			}
		})
	}
}

// Keys Wicket does not know stay on the shares a save leaves alone, and the
// save does not rewrite the file.
func TestSave_SharesInPlace(t *testing.T) {
	t.Parallel()
	const (
		head = "# mine\n[[profiles]]\nid = \"00000000-0000-4000-8000-000000000001\"\nname = \"work\" # why\nhost = \"h\"\n"
		a    = `{ path = "/srv/a", readonly = true, "my key" = [1, 2] }`
		b    = `{ name = "bee", path = "/srv/b", note = "x" }`
	)
	for _, tc := range []struct {
		name, shares, want string
		edit               func(p *Profile)
	}{
		{
			"another field", "shares = [\n  " + a + ", # keep\n]\n", "shares = [\n  " + a + ", # keep\n]\n",
			func(p *Profile) {},
		},
		{
			"first share", "", "shares = [{ path = \"/srv/c\" }]\n",
			func(p *Profile) { p.Shares = []Share{{Path: "/srv/c"}} },
		},
		{
			"share added", "shares = [" + a + ", " + b + "] # keep\n", "shares = [" + a + ", " + b + ", { path = \"/srv/c\" }] # keep\n",
			func(p *Profile) { p.Shares = append(p.Shares, Share{Path: "/srv/c"}) },
		},
		{
			"renamed beside a comment",
			"shares = [\n  " + a + ",  # keep\n  " + b + ",\n]\n",
			"shares = [\n  " + a + ",  # keep\n  { name = \"cee\", path = \"/srv/b\", note = \"x\" },\n]\n",
			func(p *Profile) { p.Shares[1].Name = "cee" },
		},
		{
			"share removed", "shares = [" + a + ", " + b + "]\n", "shares = [" + b + "]\n",
			func(p *Profile) { p.Shares = p.Shares[1:] },
		},
		{
			"share renamed", "shares = [" + b + "]\n", "shares = [{ name = \"cee\", path = \"/srv/b\", note = \"x\" }]\n",
			func(p *Profile) { p.Shares[0].Name = "cee" },
		},
		{
			"name cleared", "shares = [" + b + "]\n", "shares = [{ path = \"/srv/b\", note = \"x\" }]\n",
			func(p *Profile) { p.Shares[0].Name = "" },
		},
		{
			"another folder", "shares = [" + b + "]\n", "shares = [{ name = \"bee\", path = \"/srv/c\" }]\n",
			func(p *Profile) { p.Shares[0].Path = "/srv/c" },
		},
		{
			"renamed, folder shared twice",
			"shares = [" + b + ", { name = \"sea\", path = \"/srv/b\", note = \"y\" }]\n",
			"shares = [{ name = \"cee\", path = \"/srv/b\" }, { name = \"sea\", path = \"/srv/b\", note = \"y\" }]\n",
			func(p *Profile) { p.Shares[0].Name = "cee" },
		},
		{
			"every kind of value kept",
			"shares = [{ path = \"/srv/a\", d = 2026-01-02, e = {}, f = 1.5, l = 07:32:00, o = 2026-01-02T03:04:05+10:00, t = { z = [{ y = 1 }] } }]\n",
			"shares = [{ path = \"/srv/a\", d = 2026-01-02, e = {}, f = 1.5, l = 07:32:00, o = 2026-01-02T03:04:05+10:00, t = { z = [{ y = 1 }] } }, { path = \"/srv/c\" }]\n",
			func(p *Profile) { p.Shares = append(p.Shares, Share{Path: "/srv/c"}) },
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			d, err := parseDocument([]byte(head + "user = \"u\"\n" + tc.shares))
			if err != nil {
				t.Fatal(err)
			}
			p, err := profileFromTable(d.profiles[0])
			if err != nil {
				t.Fatal(err)
			}
			p.User = "u2"
			tc.edit(&p)
			d.setProfile(0, applyProfile(d.profiles[0], p))
			got, patched, err := d.render()
			if err != nil {
				t.Fatal(err)
			}
			if want := head + "user = \"u2\"\n" + tc.want; !patched || string(got) != want {
				t.Fatalf("patched %v, got:\n%s\nwant:\n%s", patched, got, want)
			}
		})
	}
}
