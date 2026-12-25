package rdp

import (
	"context"
	"regexp"

	"github.com/gaius-codius/wicket/internal/config"
)

// A FreeRDP built without CUPS takes /printer and connects, then ends the
// session once it finds it has no printer driver. The exit code does not say
// so: it is 0, or 131, "connection failed", from the SDL client before
// FreeRDP 3.33. Its /buildconfig says whether it has CUPS, so the
// client is asked rather than its log read: under wicket connect the log is
// the terminal's, and FreeRDP may be asking about a certificate there.

// withoutCUPS matches the option in /buildconfig's output when it is off, by
// any of the words CMake takes for that.
var withoutCUPS = regexp.MustCompile(`(?i)\bWITH_CUPS=(OFF|0|NO|N|FALSE)(\s|$)`)

const (
	// firstConnectError is where FreeRDP's codes for a connection that never
	// came up begin. Printers are only looked at once it has.
	firstConnectError = 128
	// exitConnFailed is the one of them an SDL client also ends with when a
	// session that did come up is lost for no reason it was told.
	exitConnFailed = 131
)

// LacksPrinting reports whether p shares a printer and its session, which
// ended as o says, was run by a FreeRDP built without printing. It may run
// the client to ask, for up to a few seconds or until ctx is done, so it is
// not for a UI loop.
func (l *Launcher) LacksPrinting(ctx context.Context, p config.Profile, o Outcome) bool {
	if !p.Printer.Shared() || !IsFreeRDP(o.Client) ||
		o.StartErr != nil || o.Signaled || o.Stopped != nil {
		return false
	}
	if o.ExitCode >= firstConnectError && (o.ExitCode != exitConnFailed || !IsSDLClient(o.Client)) {
		return false
	}
	path, err := l.LookupClient(p.Client)
	if err != nil {
		return false
	}
	out, ok := probeClient(ctx, path, "/buildconfig", versionTimeout)
	return ok && withoutCUPS.Match(out)
}
