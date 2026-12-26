package tui

import (
	"fmt"
	"slices"
	"strings"

	"charm.land/lipgloss/v2"

	"github.com/gaius-codius/wicket/internal/config"
)

// choice is one value a choice row offers, and what the row calls it.
type choice[T comparable] struct {
	value T
	label string
}

// scaleChoices are the desktop scales FreeRDP takes.
var scaleChoices = []choice[int]{
	{config.DefaultScale, "100%"},
	{140, "140%"},
	{180, "180%"},
}

// monitorChoice is what the monitors row stands on.
type monitorChoice int

const (
	monitorsOne monitorChoice = iota
	monitorsAll
	// monitorsChosen makes the row a text input for monitor numbers.
	monitorsChosen
)

var monitorChoices = []choice[monitorChoice]{
	{monitorsOne, "one"},
	{monitorsAll, "all"},
	{monitorsChosen, "chosen…"},
}

// printerChoice is what the printer row stands on.
type printerChoice int

const (
	printerOff printerChoice = iota
	printerAll
	// printerNamed makes the row a text input for one printer's name.
	printerNamed
)

var printerChoices = []choice[printerChoice]{
	{printerOff, "off"},
	{printerAll, "all"},
	{printerNamed, "named…"},
}

// gatewayChoices are when a session uses its gateway. The value is
// config.Profile.GatewayDirectFirst.
var gatewayChoices = []choice[bool]{
	{false, "always"},
	{true, "when needed"},
}

// soundChoices are where a session's sound can play.
var soundChoices = []choice[config.Sound]{
	{config.SoundOff, "off"},
	{config.SoundLocal, "play here"},
	{config.SoundRemote, "play there"},
}

func choiceIndex[T comparable](choices []choice[T], cur T) int {
	return slices.IndexFunc(choices, func(c choice[T]) bool { return c.value == cur })
}

// nextChoice is the value after cur, wrapping. A value that is not one of
// the choices goes to the first.
func nextChoice[T comparable](choices []choice[T], cur T) T {
	return choices[(choiceIndex(choices, cur)+1)%len(choices)].value
}

// prevChoice is the value before cur, wrapping. A value that is not one of
// the choices goes to the last.
func prevChoice[T comparable](choices []choice[T], cur T) T {
	i := choiceIndex(choices, cur)
	if i <= 0 {
		i = len(choices)
	}
	return choices[i-1].value
}

// choiceValue draws a choice row's value in width cells: the choices side by
// side with the current one marked, or only the current one when they do not
// all fit. The ●/○ dots match on/off fields so the live value still reads
// without colour. A value that is not one of the choices marks none of them,
// and is shown as it is when they do not fit.
func choiceValue[T comparable](st styles, choices []choice[T], cur T, width int) string {
	at := choiceIndex(choices, cur)
	full := len(choices) - 1
	for _, c := range choices {
		full += lipgloss.Width("● " + c.label)
	}
	if full <= width {
		parts := make([]string, 0, len(choices))
		for i, c := range choices {
			if i == at {
				parts = append(parts, st.onSelection(st.accent.Bold(true)).Render("● "+c.label))
			} else {
				parts = append(parts, st.muted.Render("○ "+c.label))
			}
		}
		return strings.Join(parts, " ")
	}
	if at < 0 {
		return st.muted.Render(truncate(fmt.Sprint(cur), width))
	}
	// Tighter forms of the current choice before any cut: a bare "1…" did
	// not say which scale it was.
	label := choices[at].label
	if s := "● " + label; lipgloss.Width(s) <= width {
		return st.accent.Render(s)
	}
	return st.accent.Render(truncate(label, width))
}
