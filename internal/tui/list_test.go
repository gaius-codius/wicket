package tui

import (
	"fmt"
	"os"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"charm.land/lipgloss/v2"

	"github.com/gaius-codius/wicket/internal/config"
)

func TestList_SelectedCardDetailsAndLastUsed(t *testing.T) {
	h := newHarness(t, fixtureTOML("work", "192.168.1.20", "jdoe"), panicStore{})
	if err := h.m.app.State.Record("work"); err != nil {
		t.Fatal(err)
	}
	h.m.refreshUsed()
	out := screen(h.m)
	for _, want := range []string{"◧ wicket", "work", "192.168.1.20", "jdoe", "just now"} {
		if !strings.Contains(out, want) {
			t.Fatalf("missing %q in:\n%s", want, out)
		}
	}
	if strings.Contains(out, "never") {
		t.Fatalf("recorded last-used still never:\n%s", out)
	}
	// The time is on the row, so the card does not repeat it.
	if !strings.Contains(lineWith(out, "▌ work"), "just now") {
		t.Fatalf("last-used should be on the selected row:\n%s", out)
	}
	if strings.Contains(out, "last used") {
		t.Fatalf("card repeats the row's last-used time:\n%s", out)
	}
}

// lineWith returns the first line of out containing sub.
func lineWith(out, sub string) string {
	for ln := range strings.SplitSeq(out, "\n") {
		if strings.Contains(ln, sub) {
			return ln
		}
	}
	return ""
}

func TestList_NeverWhenAbsent(t *testing.T) {
	h := newHarness(t, fixtureTOML("work", "h", "u"), panicStore{})
	out := screen(h.m)
	if !strings.Contains(out, "never") {
		t.Fatalf("want never:\n%s", out)
	}
}

func TestList_CompactShowsNameAndHost(t *testing.T) {
	h := newHarness(t, fixtureTOML("work", "host1", "u"), panicStore{})
	nm, _ := h.m.Update(teaWin(50, 20))
	h.m = nm.(Model)
	out := screen(h.m)
	if !strings.Contains(out, "work") || !strings.Contains(out, "host1") {
		t.Fatalf("compact selected card:\n%s", out)
	}
	if !strings.Contains(out, "e edit") || !strings.Contains(out, "D delete") {
		t.Fatalf("compact footer missing edit/delete:\n%s", out)
	}
	if strings.Contains(out, "last used") {
		t.Fatalf("compact should not show last-used:\n%s", out)
	}
}

// At compact width an unselected row is its name and nothing else: no host,
// no user and no last-used time, even when it has one to show (UX-001).
func TestList_UnselectedStayCompact(t *testing.T) {
	body := `
[general]
[[profiles]]
name = "work"
host = "host-work"
user = "user-work"
[[profiles]]
name = "lab"
host = "host-lab"
user = "user-lab"
[[profiles]]
name = "home"
host = "host-home"
user = "user-home"
`
	h := newHarness(t, body, panicStore{})
	for _, n := range []string{"work", "lab", "home"} {
		if err := h.m.app.State.Record(n); err != nil {
			t.Fatal(err)
		}
	}
	h.m.refreshUsed()
	nm, _ := h.m.Update(teaWin(50, 20))
	h.m = nm.(Model)
	if lo := h.m.panelLayout(); !lo.Compact || lo.Tiny {
		t.Fatalf("setup: 50 columns is not the compact layout: %+v", lo)
	}
	out := screen(h.m)
	sel, _ := h.m.selected()
	if !strings.Contains(lineWith(out, "▌ "+sel.Name), "just now") {
		t.Fatalf("setup: the selected row should show its last-used time:\n%s", out)
	}
	rows := 0
	for _, n := range []string{"work", "lab", "home"} {
		if n == sel.Name {
			continue
		}
		ln := lineWith(out, " "+n)
		if ln == "" {
			t.Fatalf("row %q not drawn:\n%s", n, out)
		}
		rows++
		if got := strings.Trim(ln, "│ "); got != n {
			t.Errorf("compact unselected row %q shows more than its name: %q\n%s", n, got, out)
		}
	}
	if rows != 2 {
		t.Fatalf("checked %d unselected rows, want 2", rows)
	}
}

func TestList_MoveKeys(t *testing.T) {
	body := fixtureTOML("a", "h", "u") + `
[[profiles]]
name = "b"
host = "h2"
user = "u2"
`
	h := newHarness(t, body, panicStore{})
	h.m = press(h.m, "j")
	if h.m.cursor != 1 {
		t.Fatalf("cursor %d", h.m.cursor)
	}
	h.m = press(h.m, "k")
	if h.m.cursor != 0 {
		t.Fatalf("cursor %d", h.m.cursor)
	}
}

func TestList_TinyResize(t *testing.T) {
	h := newHarness(t, fixtureTOML("work", "h", "u"), panicStore{})
	nm, _ := h.m.Update(teaWin(10, 3))
	h.m = nm.(Model)
	out := screen(h.m)
	if !strings.Contains(out, "resize terminal") {
		t.Fatalf("%s", out)
	}
	h.m = press(h.m, "n")
	if h.m.view != viewList {
		t.Fatal("tiny should ignore n")
	}
	h.m = press(h.m, "q")
	if !h.m.quit {
		t.Fatal("q should quit")
	}
}

func TestListWindow(t *testing.T) {
	start, end := listWindow(30, 29, 5, 4)
	if start > 29 || end <= 29 {
		t.Fatalf("selected not in window [%d,%d)", start, end)
	}
	if start == 0 {
		t.Fatal("window should not start at 0 when cursor is last")
	}
	start, end = listWindow(2, 0, 20, 4)
	if start != 0 || end != 2 {
		t.Fatalf("small list [%d,%d)", start, end)
	}
}

func TestList_ViewportKeepsSelectionVisible(t *testing.T) {
	var b strings.Builder
	b.WriteString("[general]\n")
	for i := range 30 {
		fmt.Fprintf(&b, `[[profiles]]
name = "p%02d"
host = "h"
user = "u"
client = "sdl-freerdp3"
dynamic_resolution = true
scale = 100
`, i)
	}
	h := newHarness(t, b.String(), panicStore{})
	nm, _ := h.m.Update(teaWin(80, 12))
	h.m = nm.(Model)
	for range 29 {
		h.m = press(h.m, "j")
	}
	out := screen(h.m)
	if !strings.Contains(out, "p29") {
		t.Fatalf("selected p29 missing:\n%s", out)
	}
	if strings.Contains(out, "p00") {
		t.Fatalf("first profile still visible:\n%s", out)
	}
}

func TestList_EscNoOp(t *testing.T) {
	h := newHarness(t, fixtureTOML("work", "h", "u"), panicStore{})
	h.m = press(h.m, "esc")
	if h.m.view != viewList || h.m.quit {
		t.Fatal("esc should no-op")
	}
}

func TestList_StripKeyWarningOnStatus(t *testing.T) {
	body := `
[general]
[[profiles]]
name = "work"
host = "h"
user = "u"
password = "nope"
`
	h := newHarness(t, body, panicStore{})
	if h.m.status == "" {
		t.Fatal("want strip warning on status")
	}
}

func TestHumanTime(t *testing.T) {
	loc := time.FixedZone("AEST", 10*3600)
	now := time.Date(2026, 9, 20, 15, 0, 0, 0, loc)
	cases := []struct {
		t    time.Time
		want string
	}{
		{now.Add(-20 * time.Second), "just now"},
		{now.Add(-12 * time.Minute), "12 min ago"},
		{time.Date(2026, 9, 20, 9, 5, 0, 0, loc), "today 09:05"},
		{time.Date(2026, 9, 19, 13, 21, 0, 0, loc), "yesterday 13:21"},
		{time.Date(2026, 9, 16, 8, 0, 0, 0, loc), "Wed 08:00"},
		{time.Date(2026, 3, 2, 8, 0, 0, 0, loc), "2 Mar"},
		{time.Date(2025, 12, 31, 8, 0, 0, 0, loc), "31 Dec 2025"},
	}
	for _, c := range cases {
		if got := humanTime(c.t, now); got != c.want {
			t.Errorf("humanTime(%v) = %q, want %q", c.t, got, c.want)
		}
	}
}

func TestDisplayLine(t *testing.T) {
	p := config.Profile{Scale: 100, DynamicResolution: true}
	if got := displayLine(p); got != "window · dynamic resolution · scale 100%" {
		t.Fatalf("got %q", got)
	}
	p = config.Profile{Size: "1920x1080", Fullscreen: true, Scale: 140}
	if got := displayLine(p); got != "1920x1080 · fullscreen · scale 140%" {
		t.Fatalf("got %q", got)
	}
	p = config.Profile{Fullscreen: true, Multimon: true, Scale: 100}
	if got := displayLine(p); got != "fullscreen · all monitors · scale 100%" {
		t.Fatalf("got %q", got)
	}
}

func TestSharingLine(t *testing.T) {
	home, err := os.UserHomeDir()
	if err != nil {
		t.Fatal(err)
	}
	tildeName := config.ShareNameFromPath(home)
	for _, c := range []struct {
		p    config.Profile
		want string
	}{
		{config.Profile{Clipboard: true}, "clipboard"},
		{config.Profile{Clipboard: true, ShareHome: true}, "clipboard · home folder"},
		{config.Profile{ShareHome: true}, "home folder"},
		{config.Profile{Clipboard: true, Printer: config.Printer{All: true}, ShareHome: true}, "clipboard · all printers · home folder"},
		{config.Profile{Printer: config.Printer{Name: "Office"}}, "printer Office"},
		{config.Profile{Clipboard: true, Sound: config.SoundLocal, Microphone: true, ShareHome: true}, "microphone · clipboard · sound played here · home folder"},
		{config.Profile{Sound: config.SoundRemote}, "sound played there"},
		{config.Profile{Shares: []config.Share{{Path: "/tmp/docs", Name: "docs"}}}, "docs"},
		{config.Profile{Clipboard: true, Shares: []config.Share{{Path: "/tmp/docs"}}}, "clipboard · docs"},
		{config.Profile{Shares: []config.Share{{Path: "~"}}}, tildeName},
		{config.Profile{}, "nothing"},
	} {
		if got := sharingLine(c.p); got != c.want {
			t.Errorf("sharingLine(%+v) = %q, want %q", c.p, got, c.want)
		}
	}
}

func twoProfiles() string {
	return fixtureTOML("work", "p-host-1", "u1") + `
[[profiles]]
name = "lab"
host = "p-host-2"
user = "u2"
`
}

func TestList_NormalShowsHostOnEveryRow(t *testing.T) {
	h := newHarness(t, twoProfiles(), panicStore{})
	nm, _ := h.m.Update(teaWin(80, 24))
	h.m = nm.(Model)
	out := screen(h.m)
	if !strings.Contains(out, "p-host-2") {
		t.Fatalf("unselected row should show host:\n%s", out)
	}
	if strings.Count(out, "user ") != 1 {
		t.Fatalf("only the selected row expands:\n%s", out)
	}
}

func TestList_WideTwoPane(t *testing.T) {
	h := newHarness(t, twoProfiles(), panicStore{})
	nm, _ := h.m.Update(teaWin(140, 30))
	h.m = nm.(Model)
	h.m = press(h.m, "j")
	out := screen(h.m)
	var detail string
	for ln := range strings.SplitSeq(out, "\n") {
		if strings.Contains(ln, "work") && strings.Contains(ln, "│") {
			detail = ln
		}
	}
	if detail == "" {
		t.Fatalf("want list and details side by side:\n%s", out)
	}
	for _, want := range []string{"host", "p-host-2", "u2", "display", "from a shell  wicket connect lab"} {
		if !strings.Contains(out, want) {
			t.Fatalf("details pane missing %q:\n%s", want, out)
		}
	}
	if !strings.Contains(lineWith(out, "work  p-host-1"), "never") || strings.Contains(out, "last used") {
		t.Fatalf("wide rows should carry last-used, and the pane not repeat it:\n%s", out)
	}
	for ln := range strings.SplitSeq(out, "\n") {
		if w := lipgloss.Width(ln); w > 140 {
			t.Fatalf("line wider than terminal (%d):\n%s", w, ln)
		}
	}
}

func TestList_PanelCappedAndCentered(t *testing.T) {
	h := newHarness(t, fixtureTOML("work", "h", "u"), panicStore{})
	nm, _ := h.m.Update(teaWin(90, 30))
	h.m = nm.(Model)
	lines := strings.Split(screen(h.m), "\n")
	if len(lines) != 30 {
		t.Fatalf("want full-height canvas, got %d lines", len(lines))
	}
	var top string
	for _, ln := range lines {
		if strings.Contains(ln, "╭") {
			top = ln
			break
		}
	}
	left := strings.Index(top, "╭")
	if left <= 0 || lipgloss.Width(strings.TrimSpace(top)) != panelNormal {
		t.Fatalf("panel should be %d wide and centered:\n%q", panelNormal, top)
	}
}

func TestList_SelectedRowUsesSelectionBackground(t *testing.T) {
	t.Setenv("WICKET_THEME", "wicket-dark")
	h := newHarness(t, fixtureTOML("work", "h", "u"), panicStore{})
	raw := h.m.View().Content
	if !strings.Contains(raw, "48;") {
		t.Fatal("selected row should carry a background color")
	}
}

// With the background unknown, no colour of Wicket's choosing can be trusted
// to read on it, so the selected row is reverse video instead.
func TestList_TerminalModeSelectsWithReverseVideo(t *testing.T) {
	t.Setenv("WICKET_THEME", "terminal")
	h := newHarness(t, fixtureTOML("work", "h", "u"), panicStore{})
	raw := h.m.View().Content
	if strings.Contains(raw, "48;") {
		t.Fatalf("terminal mode must not paint a background:\n%q", raw)
	}
	if !regexp.MustCompile(`\x1b\[(?:[0-9;]*;)?7(?:;[0-9;]*)?m[^\x1b]*work`).MatchString(raw) {
		t.Fatalf("selected row should be reverse video:\n%q", raw)
	}
	if strings.Contains(raw, "38;2;") {
		t.Fatalf("terminal mode must not use RGB colours:\n%q", raw)
	}
}

func TestList_FitsShortTerminal(t *testing.T) {
	var b strings.Builder
	b.WriteString("[general]\n")
	for i := range 30 {
		fmt.Fprintf(&b, "[[profiles]]\nname = \"p%02d\"\nhost = \"h\"\nuser = \"u\"\nscale = 100\n", i)
	}
	for _, size := range [][2]int{{50, 10}, {80, 12}, {140, 12}} {
		h := newHarness(t, b.String(), panicStore{})
		nm, _ := h.m.Update(teaWin(size[0], size[1]))
		h.m = nm.(Model)
		h.m.setStatus("session ended", statusInfo)
		out := screen(h.m)
		if n := len(strings.Split(out, "\n")); n > size[1] {
			t.Fatalf("%dx%d: %d lines:\n%s", size[0], size[1], n, out)
		}
		if !strings.Contains(out, "p00") || !strings.Contains(out, "session ended") || !strings.Contains(out, "quit") {
			t.Fatalf("%dx%d: selection, status, or footer missing:\n%s", size[0], size[1], out)
		}
	}
}

// The session line shows only a profile that asks for the admin session.
func TestDetails_SessionOnlyWhenAdmin(t *testing.T) {
	h := newHarness(t, "", nil)
	for _, admin := range []bool{false, true} {
		p := config.Profile{Name: "n", Host: "h", User: "u", Client: config.DefaultClient, Scale: 100, Clipboard: true, Admin: admin}
		ds := h.m.details(p, true, true)
		// It comes after the password, so a short card keeps that line.
		want := "password"
		if admin {
			want = "session"
		}
		if last := ds[len(ds)-1]; last.key != want || admin && (last.value != "admin" || ds[len(ds)-2].key != "password") {
			t.Errorf("admin %v: details %v", admin, ds)
		}
	}
}

// The sharing line shows only a profile that changed what it shares, and
// comes after the password line, so a card that fitted before this setting
// existed still shows the password.
func TestDetails_SharingOnlyWhenChanged(t *testing.T) {
	h := newHarness(t, "", nil)
	keys := func(p config.Profile) []string {
		var out []string
		for _, d := range h.m.details(p, true, true) {
			out = append(out, d.key)
		}
		return out
	}
	p := config.Profile{Name: "n", Host: "h", User: "u", Client: config.DefaultClient, Scale: 100, Clipboard: true}
	if got := keys(p); slices.Contains(got, "sharing") || got[len(got)-1] != "password" {
		t.Fatalf("default sharing: %v", got)
	}
	for _, changed := range []config.Profile{
		func() config.Profile { q := p; q.Clipboard = false; return q }(),
		func() config.Profile { q := p; q.ShareHome = true; return q }(),
		func() config.Profile { q := p; q.Printer.All = true; return q }(),
		func() config.Profile { q := p; q.Sound = config.SoundRemote; return q }(),
		func() config.Profile { q := p; q.Microphone = true; return q }(),
		func() config.Profile { q := p; q.Shares = []config.Share{{Path: "/tmp/x"}}; return q }(),
	} {
		got := keys(changed)
		if got[len(got)-1] != "sharing" || got[len(got)-2] != "password" {
			t.Fatalf("clipboard %v share home %v: %v", changed.Clipboard, changed.ShareHome, got)
		}
	}
}
