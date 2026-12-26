package tui

import (
	"slices"
	"strings"
	"testing"

	"charm.land/lipgloss/v2"

	"github.com/gaius-codius/wicket/internal/config"
	"github.com/gaius-codius/wicket/internal/rdp"
	"github.com/gaius-codius/wicket/internal/secret"
)

func monitorsForm(t *testing.T, extra string) *harness {
	t.Helper()
	h := clientHarness(t, fixtureTOML("work", "h", "u")+extra, rdp.ClientSDL, rdp.ClientX11)
	h.m = focusField(t, press(h.m, "e"), fieldMultimon)
	return h
}

func savedMonitors(t *testing.T, h *harness) config.Profile {
	t.Helper()
	h.m = press(h.m, "ctrl+s")
	if h.m.view != viewList {
		t.Fatalf("save failed: %s", h.m.form.err)
	}
	p, _ := h.m.app.Cfg.Profile("work")
	return p
}

func TestForm_MonitorsSavesEachChoice(t *testing.T) {
	h := monitorsForm(t, "")
	h.m = press(h.m, "right")
	if p := savedMonitors(t, h); !p.Multimon || !p.Fullscreen || p.Monitors != nil {
		t.Fatalf("all saved as %+v", p)
	}
	h.m = focusField(t, press(h.m, "e"), fieldMultimon)
	h.m = press(h.m, "right")
	if !h.m.form.textFocused() || !h.m.form.inputs[fieldMultimon].Focused() {
		t.Fatal("chosen… is not a text input")
	}
	h.m = typeInto(h.m, "4, 3")
	if p := savedMonitors(t, h); !p.Multimon || !p.Fullscreen || !slices.Equal(p.Monitors, config.Monitors{4, 3}) {
		t.Fatalf("list saved as %+v", p)
	}
	if out := screen(h.m); !strings.Contains(out, "monitors 4,3") {
		t.Fatalf("the list does not show the choice:\n%s", out)
	}
	h.m = focusField(t, press(h.m, "e"), fieldMultimon)
	if h.m.form.monitorsAt != monitorsChosen || h.m.form.inputs[fieldMultimon].Value() != "4,3" || h.m.form.dirty() {
		t.Fatalf("reopened at %v with %q, dirty %v", h.m.form.monitorsAt, h.m.form.inputs[fieldMultimon].Value(), h.m.form.dirty())
	}
	h.m.form.inputs[fieldMultimon].CursorStart()
	h.m = press(h.m, "left")
	h.m = press(h.m, "left")
	if p := savedMonitors(t, h); p.Multimon || p.Monitors != nil {
		t.Fatalf("one saved as %+v", p)
	}
}

// Going round the choices, or fullscreen off, and back finds the numbers as
// they were left.
func TestForm_MonitorsKeepsTheTypedNumbers(t *testing.T) {
	h := monitorsForm(t, "fullscreen = true\nmultimon = true\nmonitors = [4, 3]\n")
	h.m.form.inputs[fieldMultimon].CursorStart()
	h.m = press(h.m, "left")
	if !h.m.form.p.Multimon || h.m.form.p.Monitors != nil || !h.m.form.dirty() {
		t.Fatalf("← gave %+v", h.m.form.p)
	}
	h.m = focusField(t, h.m, fieldFullscreen)
	h.m = press(h.m, "space")
	if h.m.form.p.Multimon || h.m.form.monitorsAt != monitorsOne {
		t.Fatalf("a window on several monitors: %+v", h.m.form.p)
	}
	h.m = focusField(t, h.m, fieldMultimon)
	h.m = press(h.m, "left")
	if !slices.Equal(h.m.form.p.Monitors, config.Monitors{4, 3}) || h.m.form.dirty() {
		t.Fatalf("back at chosen…: %+v", h.m.form.p)
	}
}

// chosen… with no list a profile could hold is asked about on the row, never
// saved as every monitor, and never dropped as if nothing had changed.
func TestForm_MonitorsProblemsStayOnTheRow(t *testing.T) {
	for _, tc := range []struct{ typed, want string }{
		{"", "type the monitor numbers"},
		{" , ", "type the monitor numbers"},
		{"DP-2", "not a monitor number"},
		{"3,3", "twice"},
		{"70000", "not between"},
	} {
		t.Run(tc.typed, func(t *testing.T) {
			h := monitorsForm(t, "fullscreen = true\nmultimon = true\n")
			h.m = press(h.m, "right")
			h.m = typeInto(h.m, tc.typed)
			if !h.m.form.dirty() {
				t.Fatal("not a change")
			}
			h.m = press(h.m, "tab")
			h.m = press(h.m, "ctrl+s")
			if h.m.view != viewForm || h.m.form.errField != fieldMultimon || h.m.form.field != fieldMultimon || !strings.Contains(h.m.form.err, tc.want) {
				t.Fatalf("view %v, field %d, err %q", h.m.view, h.m.form.field, h.m.form.err)
			}
			h.m = press(h.m, "ctrl+u")
			h.m = typeInto(h.m, "3")
			if p := savedMonitors(t, h); !slices.Equal(p.Monitors, config.Monitors{3}) {
				t.Fatalf("fixed list saved as %+v", p)
			}
		})
	}
}

// Another kind of client numbers monitors differently, so the numbers stay
// and the form says to check them, until they are typed again or the client
// goes back.
func TestForm_MonitorsWarnWhenTheClientChanges(t *testing.T) {
	h := monitorsForm(t, "fullscreen = true\nmultimon = true\nmonitors = [3]\n")
	if out := screen(h.m); strings.Contains(out, staleMonitors) || !strings.Contains(out, "Main first, from sdl-freerdp3 /list:monitor. ← from the start goes back.") {
		t.Fatalf("before any change:\n%s", out)
	}
	h.m = focusField(t, h.m, fieldClient)
	h.m = press(h.m, "right")
	if h.m.form.p.Client != rdp.ClientX11 || !slices.Equal(h.m.form.p.Monitors, config.Monitors{3}) {
		t.Fatalf("client %q, monitors %v", h.m.form.p.Client, h.m.form.p.Monitors)
	}
	if out := screen(h.m); !strings.Contains(out, "check the monitors row") {
		t.Fatalf("no warning:\n%s", out)
	}
	h.m = focusField(t, h.m, fieldMultimon)
	if out := screen(h.m); !strings.Contains(out, staleMonitors) || !strings.Contains(out, "xfreerdp3 /list:monitor") {
		t.Fatalf("the help is not for the new client:\n%s", out)
	}
	h.m = typeInto(h.m, " ")
	if out := screen(h.m); !strings.Contains(out, staleMonitors) {
		t.Fatalf("a space answered the warning:\n%s", out)
	}
	h.m = press(h.m, "ctrl+u")
	h.m = typeInto(h.m, "0")
	if out := screen(h.m); strings.Contains(out, staleMonitors) {
		t.Fatalf("still warns about retyped numbers:\n%s", out)
	}
	if p := savedMonitors(t, h); p.Client != rdp.ClientX11 || !slices.Equal(p.Monitors, config.Monitors{0}) {
		t.Fatalf("saved %+v", p)
	}
}

// The numbers, with and without the warning, stay inside the panel at every
// width; TestForm_RowsNeverWrap sweeps the form without them.
func TestForm_MonitorsNeverWrap(t *testing.T) {
	for _, list := range []string{"[3]", "[65535, 65534, 65533, 65532, 65531, 65530, 65529, 65528]"} {
		h := monitorsForm(t, "monitors = "+list+"\n")
		stale := h.m
		stale = press(focusField(t, stale, fieldClient), "right")
		if !stale.form.monitorsStale() {
			t.Fatal("no warning to draw")
		}
		for _, opened := range []Model{h.m, stale} {
			for _, w := range span(widthTiny, panelNormal, breakpoints...) {
				// Tall enough to draw every row at once.
				nm, _ := opened.Update(teaWin(w, 50))
				m := nm.(Model)
				for _, id := range []int{fieldMultimon, fieldClient} {
					m = focusField(t, m, id)
					lo := m.panelLayout()
					m.fitChrome(&lo)
					for ln := range strings.SplitSeq(m.viewForm(lo), "\n") {
						if got := lipgloss.Width(ln); got > lo.Inner {
							t.Fatalf("%d wide: %d cells in a %d-cell panel: %q", w, got, lo.Inner, stripANSI(ln))
						}
					}
				}
			}
		}
	}
}

// Text typed on an empty row is for the client chosen now, whatever it says.
func TestForm_MonitorsFirstTypedForTheNewClient(t *testing.T) {
	h := monitorsForm(t, "")
	h.m = press(focusField(t, h.m, fieldClient), "right")
	h.m = press(focusField(t, h.m, fieldMultimon), "left")
	h.m = typeInto(h.m, "DP")
	if h.m.form.monitorsStale() {
		t.Fatalf("warns that %q was for another client", h.m.form.monitorText)
	}
}

func TestSameNumbering(t *testing.T) {
	for _, tc := range []struct {
		a, b string
		want bool
	}{
		{rdp.ClientSDL, rdp.ClientSDLHomebrew, true},
		{rdp.ClientX11, rdp.ClientX11Homebrew, true},
		{rdp.ClientSDL, rdp.ClientX11, false},
		{"mine", "mine", true},
		{"mine", rdp.ClientSDL, false},
	} {
		if got := sameNumbering(tc.a, tc.b); got != tc.want {
			t.Errorf("%s, %s: %v", tc.a, tc.b, got)
		}
	}
}

// A client that gives up before connecting is most likely missing a chosen
// monitor, so the hint is to check the numbers with the same client, not to
// try another, which numbers them differently.
func TestRetry_ChosenMonitorsHint(t *testing.T) {
	for _, client := range []string{rdp.ClientSDL, rdp.ClientX11} {
		h := newHarness(t, fixtureTOML("work", "h", "u")+"monitors = [7]\n", secret.NewMemory())
		p, _ := h.m.app.Cfg.Profile("work")
		action, why := h.m.app.fullscreenHint(p, failed(client, 136).Outcome)
		if !strings.Contains(action, client+" /list:monitor") || why == "" {
			t.Errorf("%s: %q, %q", client, action, why)
		}
		nm, _ := h.m.applyConnect(p, secret.Password{}, false, "", failed(client, 136))
		if out := strings.Join(strings.Fields(screen(nm.(Model))), " "); !strings.Contains(out, client+" /list:monitor") {
			t.Errorf("%s: the overlay does not say how to list them:\n%s", client, screen(nm.(Model)))
		}
		if action, _ := h.m.app.fullscreenHint(p, failed(client, 131).Outcome); action != "" {
			t.Errorf("%s: another failure blames the monitors: %q", client, action)
		}
	}
}
