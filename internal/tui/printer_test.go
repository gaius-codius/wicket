package tui

import (
	"strings"
	"testing"
	"time"

	"github.com/gaius-codius/wicket/internal/config"
	"github.com/gaius-codius/wicket/internal/rdp"
	"github.com/gaius-codius/wicket/internal/secret"
)

func printerForm(t *testing.T, extra string) *harness {
	t.Helper()
	h := newHarness(t, fixtureTOML("work", "h", "u")+extra, secret.NewMemory())
	h.m = focusField(t, press(h.m, "e"), fieldPrinter)
	return h
}

func savedPrinter(t *testing.T, h *harness) config.Printer {
	t.Helper()
	h.m = press(h.m, "ctrl+s")
	if h.m.view != viewList {
		t.Fatalf("save failed: %s", h.m.form.err)
	}
	p, _ := h.m.app.Cfg.Profile("work")
	return p.Printer
}

func TestForm_PrinterSavesEachChoice(t *testing.T) {
	h := printerForm(t, "")
	h.m = press(h.m, "right")
	if got := savedPrinter(t, h); got != (config.Printer{All: true}) {
		t.Fatalf("all saved as %+v", got)
	}
	h.m = focusField(t, press(h.m, "e"), fieldPrinter)
	h.m = press(h.m, "right")
	if !h.m.form.textFocused() || !h.m.form.inputs[fieldPrinter].Focused() {
		t.Fatal("named… is not a text input")
	}
	// h, l, space and ? are text here, not keys.
	h.m = typeInto(h.m, " hl ? ")
	if got := savedPrinter(t, h); got != (config.Printer{Name: "hl ?"}) {
		t.Fatalf("name saved as %+v", got)
	}
	h.m = focusField(t, press(h.m, "e"), fieldPrinter)
	if h.m.form.printerAt != printerNamed || h.m.form.inputs[fieldPrinter].Value() != "hl ?" || h.m.form.dirty() {
		t.Fatalf("reopened at %v with %q, dirty %v", h.m.form.printerAt, h.m.form.inputs[fieldPrinter].Value(), h.m.form.dirty())
	}
	h.m.form.inputs[fieldPrinter].CursorStart()
	h.m = press(h.m, "left")
	h.m = press(h.m, "left")
	if got := savedPrinter(t, h); got != (config.Printer{}) {
		t.Fatalf("off saved as %+v", got)
	}
}

// Going round the choices and back finds the name as it was left.
func TestForm_PrinterKeepsTheTypedName(t *testing.T) {
	h := printerForm(t, "printer = \"Office\"\n")
	h.m.form.inputs[fieldPrinter].CursorStart()
	h.m = press(h.m, "left")
	if h.m.form.p.Printer != (config.Printer{All: true}) || !h.m.form.dirty() {
		t.Fatalf("← gave %+v", h.m.form.p.Printer)
	}
	h.m = press(h.m, "space")
	if h.m.form.p.Printer != (config.Printer{Name: "Office"}) || h.m.form.dirty() {
		t.Fatalf("back at named…: %+v", h.m.form.p.Printer)
	}
}

// named… with no name is asked about, never saved as off or as all, and a
// name FreeRDP would split is refused on the row.
func TestForm_PrinterNameProblemsStayOnTheRow(t *testing.T) {
	for name, want := range map[string]string{"": "type the printer's name", "  ": "type the printer's name", "a,b": "comma"} {
		h := printerForm(t, "printer = true\n")
		h.m = press(h.m, "right")
		h.m = typeInto(h.m, name)
		h.m = press(h.m, "tab")
		h.m = press(h.m, "ctrl+s")
		if h.m.view != viewForm || h.m.form.errField != fieldPrinter || h.m.form.field != fieldPrinter || !strings.Contains(h.m.form.err, want) {
			t.Fatalf("%q: view %v, field %d, err %q", name, h.m.view, h.m.form.field, h.m.form.err)
		}
		if p, _ := h.m.app.Cfg.Profile("work"); p.Printer != (config.Printer{All: true}) {
			t.Fatalf("%q saved %+v", name, p.Printer)
		}
		// The row still takes the fix.
		h.m = press(h.m, "ctrl+u")
		h.m = typeInto(h.m, "Office")
		if got := savedPrinter(t, h); got != (config.Printer{Name: "Office"}) {
			t.Fatalf("fixed name saved as %+v", got)
		}
	}
}

// A client that cannot print is named with the printer: in the overlay after
// a session too short to have happened, on the status line after a longer one.
func TestConnect_NoPrintingSupport(t *testing.T) {
	for _, tc := range []struct {
		name, printer, build string
		exit                 string
		secs                 int64
		view                 view
		want                 string
	}{
		{"short", "printer = true\n", "WITH_CUPS=OFF", "0", 1, viewRetry, noPrintingAction},
		{"long", "printer = \"Office\"\n", "WITH_CUPS=OFF", "0", 9, viewList, "has no printing support: turn the printer off"},
		{"long, before 3.33", "printer = true\n", "WITH_CUPS=OFF", "131", 9, viewRetry, noPrintingAction},
		{"short, can print", "printer = true\n", "WITH_CUPS=ON", "0", 1, viewRetry, ""},
		{"long, no printer", "", "WITH_CUPS=OFF", "0", 9, viewList, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_ = withFakeRDP(t)
			t.Setenv("FAKERDP_BUILDCONFIG", tc.build)
			t.Setenv("FAKERDP_EXIT", tc.exit)
			store := secret.NewMemory()
			h := newHarness(t, fixtureTOML("work", "h", "u")+tc.printer, store)
			p, _ := h.m.app.Cfg.Profile("work")
			_ = store.Upsert(bg, secret.IdentityFor(h.m.app.Cfg.Path(), p), mustPassword(t, sentinel))
			h.m.app.Launcher.Clock = &jumpClock{times: []time.Time{time.Unix(0, 0), time.Unix(tc.secs, 0)}}
			h.m = press(h.m, "enter")
			if h.m.view != tc.view {
				t.Fatalf("view %v, status %q", h.m.view, h.m.status)
			}
			said := h.m.retry.fullscreen + h.m.status
			if tc.want == "" && strings.Contains(said, "print") || !strings.Contains(said, tc.want) {
				t.Fatalf("said %q, want %q", said, tc.want)
			}
			if tc.view == viewList && tc.want != "" && h.m.statusKind != statusError {
				t.Error("the status line does not mark it as a problem")
			}
		})
	}
}

// A session the user stopped did not end because of the printer.
func TestConnect_StoppedSessionDoesNotBlameThePrinter(t *testing.T) {
	h := newHarness(t, fixtureTOML("work", "h", "u")+"printer = true\n", secret.NewMemory())
	p, _ := h.m.app.Cfg.Profile("work")
	pw := mustPassword(t, sentinel)
	h.m.session = &sessionState{id: 1, profile: p, held: &pw, stopping: 1}
	h.m.view = viewSession
	h.m, _ = act(h.m, sessionEndedMsg{id: 1, cr: ConnectResult{Class: rdp.ClassEnded, NoPrinting: true}})
	if h.m.view != viewList || !strings.Contains(h.m.status, "session stopped") || strings.Contains(h.m.status, "print") {
		t.Fatalf("view %v, status %q", h.m.view, h.m.status)
	}
}
