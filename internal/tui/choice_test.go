package tui

import (
	"testing"

	"charm.land/lipgloss/v2"
)

var testChoices = []choice[string]{{"", "default"}, {"local", "here"}, {"off", "off"}}

func TestChoice_NextAndPrevWrap(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct{ name, cur, next, prev string }{
		{"first", "", "local", "off"},
		{"middle", "local", "off", ""},
		{"last", "off", "", "local"},
		{"not a choice", "gone", "", "off"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if got := nextChoice(testChoices, tc.cur); got != tc.next {
				t.Errorf("nextChoice(%q) = %q, want %q", tc.cur, got, tc.next)
			}
			if got := prevChoice(testChoices, tc.cur); got != tc.prev {
				t.Errorf("prevChoice(%q) = %q, want %q", tc.cur, got, tc.prev)
			}
		})
	}
}

func TestChoiceValue(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, cur string
		width     int
		want      string
	}{
		{"all fit exactly", "local", 22, "○ default ● here ○ off"},
		{"one cell short", "local", 21, "● here"},
		{"no room for the mark", "local", 5, "here"},
		{"cut", "", 5, "defa…"},
		{"not a choice", "gone", 22, "○ default ○ here ○ off"},
		{"not a choice, narrow", "elsewhere", 6, "elsew…"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got := stripANSI(choiceValue(terminalStyles(), testChoices, tc.cur, tc.width))
			if got != tc.want {
				t.Errorf("got %q, want %q", got, tc.want)
			}
			if w := lipgloss.Width(got); w > tc.width {
				t.Errorf("%d cells wide, want at most %d", w, tc.width)
			}
		})
	}
}

// A field left out of the table would show an empty label or no help.
func TestFieldSpecs_Complete(t *testing.T) {
	t.Parallel()
	seen := map[string]int{}
	for id, spec := range fieldSpecs {
		if spec.label == "" || spec.help == "" {
			t.Errorf("field %d: label %q, help %q; want both", id, spec.label, spec.help)
		}
		if spec.key == "" {
			if id != fieldForget {
				t.Errorf("%s has no key, so its errors would not show under it", spec.label)
			}
			continue
		}
		if prev, dup := seen[spec.key]; dup {
			t.Errorf("fields %d and %d share the key %q", prev, id, spec.key)
		}
		seen[spec.key] = id
	}
}
