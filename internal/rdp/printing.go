package rdp

import (
	"context"
	"regexp"

	"github.com/gaius-codius/wicket/internal/config"
)

// A FreeRDP built without CUPS takes /printer and connects, then ends the
// session once it finds it has no printer driver, with an exit code that
// says nothing went wrong. Its /buildconfig says whether it has CUPS, so the
// client is asked rather than its log read: under wicket connect the log is
// the terminal's, and FreeRDP may be asking about a certificate there.

// withoutCUPS matches the option in /buildconfig's output when it is off, by
// any of the words CMake takes for that.
var withoutCUPS = regexp.MustCompile(`(?i)\bWITH_CUPS=(OFF|0|NO|N|FALSE)(\s|$)`)

// firstConnectError is where FreeRDP's codes for a connection that never
// came up begin. Printers are only looked at once it has.
const firstConnectError = 128

// LacksPrinting reports whether p shares a printer and its session, which
// ended as o says, was run by a FreeRDP built without printing. It may run
// the client to ask, for up to a few seconds, so it is not for a UI loop.
func (l *Launcher) LacksPrinting(p config.Profile, o Outcome) bool {
	if !p.Printer.Shared() || !IsFreeRDP(o.Client) ||
		o.StartErr != nil || o.Signaled || o.Stopped != nil || o.ExitCode >= firstConnectError {
		return false
	}
	path, err := l.LookupClient(p.Client)
	if err != nil {
		return false
	}
	out, ok := probeClient(context.Background(), path, "/buildconfig", versionTimeout)
	return ok && withoutCUPS.Match(out)
}
