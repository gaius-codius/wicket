package tui

import (
	"fmt"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/gaius-codius/wicket/internal/config"
	"github.com/gaius-codius/wicket/internal/rdp"
	"github.com/gaius-codius/wicket/internal/secret"
)

type retryState struct {
	profile config.Profile
	held    *secret.Password
	useOnce bool
	status  string
	class   rdp.Class
	// outcome is how the client exited, when it started at all.
	outcome rdp.Outcome
	// note is the client's own last word on why, cleaned for the screen.
	note string
	// fullscreen and fullscreenWhy are a hint for a known client failure
	// under fullscreen, or with a shared printer, worked out when the
	// session ended; see fullscreenHint and noPrintingAction.
	fullscreen    string
	fullscreenWhy string
	// certificate marks a FreeRDP client whose TLS connection failed, as it
	// does when it refuses a server certificate it could not ask about; the
	// overlay offers a retry in the terminal, where it can.
	certificate bool
	// certificateAsked marks the same failure in a client that had the
	// terminal, which could ask; see handleTerminalEnded.
	certificateAsked bool
}

func (m Model) beginConnect() (tea.Model, tea.Cmd) {
	p, ok := m.selected()
	if !ok {
		return m, nil
	}
	var typed *secret.Password
	if m.useOnce != nil && m.useOnceName == p.Name {
		typed = m.useOnce
	}
	// A connect from the list is never the retry in the terminal that c
	// asked for and did not get to.
	m.inTerminal = ""
	return m.connectProfile(p, typed)
}

func (m Model) connectProfile(p config.Profile, typed *secret.Password) (tea.Model, tea.Cmd) {
	if p.User == "" {
		return m.askForUser(p)
	}
	return m.checkShares(p, stoppedConnect, func(m Model, checked config.CheckedShares, err error) (tea.Model, tea.Cmd) {
		if err == nil {
			err = m.app.ProbeClient(p, checked)
		}
		if err != nil {
			m.setStatus(err.Error(), statusError)
			m.view = viewList
			return m, nil
		}
		if typed != nil {
			return m.runConnect(p, *typed, true, "", checked)
		}
		// The keyring is asked off the loop: it may be waiting on an unlock
		// prompt, or not answering at all. See keyring.go.
		return m.resolveCredential(p, checked)
	})
}

// stoppedConnect gives up on a connect whose shares were still being read.
func stoppedConnect(m Model, _ string) (tea.Model, tea.Cmd) {
	m.view = viewList
	m.clearUseOnce()
	m.setStatus("Not connected: stopped checking the shared folders.", statusError)
	return m, nil
}

// askForUser opens the form at the user field of a profile that has none, as
// an import of a file with no username leaves it. Connecting would hand
// FreeRDP an empty /u:, and the form will not save until a user is typed.
func (m Model) askForUser(p config.Profile) (tea.Model, tea.Cmd) {
	nm, cmd := m.openForm(p.Name, p)
	out := nm.(Model)
	out.form.focus(fieldUser)
	out.form.err, out.form.errField = noUserMsg, fieldUser
	return out, cmd
}

const noUserMsg = "add a user to connect"

// runConnect starts the client and puts the session view up while it runs.
// Wicket keeps the terminal throughout: see session.go. Starting returns as
// soon as the client is running; recording the last-used time waits on a
// lock another Wicket may hold, so it happens off the update loop, where it
// cannot keep the session from being drawn or stopped. checked is what
// checkShares found for p's shares.
func (m Model) runConnect(p config.Profile, cred rdp.Credential, keepUseOnce bool, extra string, checked config.CheckedShares) (tea.Model, tea.Cmd) {
	inTerminal := m.inTerminal == p.Name
	m.inTerminal = ""
	if inTerminal {
		return m.runInTerminal(p, cred, keepUseOnce, extra, checked)
	}
	s, err := m.app.Start(p, cred, checked)
	if err != nil {
		return m.applyConnect(p, cred, keepUseOnce, extra, startFailed(err))
	}
	m.sessionSeq++
	held, _ := cred.(secret.Password)
	m.session = &sessionState{
		id: m.sessionSeq, s: s, profile: p, held: &held,
		keepUseOnce: keepUseOnce, extra: extra, opened: m.clock(),
	}
	m.view = viewSession
	m.setStatus("", statusInfo)
	id := m.session.id
	return m, tea.Batch(waitSession(m.app, id, s), sessionTick(id), recordUse(m.app, id, p.Name))
}

func (m Model) applyConnect(p config.Profile, cred rdp.Credential, keepUseOnce bool, extra string, cr ConnectResult) (tea.Model, tea.Cmd) {
	// The client may have started, and recorded the last-used time.
	m.refreshUsed()
	// warn holds messages that are not about how the session ended, so they
	// stay on the status line even when the retry overlay is shown.
	warn := ""
	join := func(s string) {
		if s == "" {
			return
		}
		if warn != "" {
			warn += "; "
		}
		warn += s
	}
	join(cr.Warning)
	inOverlay := cr.Class == rdp.ClassStartError || cr.Class == rdp.ClassShortSession || cr.Class == rdp.ClassFailed
	if cr.NoPrinting && !inOverlay {
		join(cr.Outcome.Client + " has no printing support: turn the printer off")
	}
	join(extra)
	status := cr.Status
	if warn != "" {
		if status != "" {
			status += "; "
		}
		status += warn
	}
	switch cr.Class {
	case rdp.ClassStartError, rdp.ClassShortSession, rdp.ClassFailed:
		if keepUseOnce {
			if pw, ok := cred.(secret.Password); ok {
				cp := pw
				m.useOnce = &cp
				m.useOnceName = p.Name
			}
		} else {
			m.clearUseOnce()
		}
		held, _ := cred.(secret.Password)
		hp := held
		m.retry = retryState{
			profile: p, held: &hp, useOnce: keepUseOnce, status: cr.Status, class: cr.Class, outcome: cr.Outcome,
			note: clientNote(cr.Output, cred),
		}
		m.retry.fullscreen, m.retry.fullscreenWhy = m.app.fullscreenHint(p, cr.Outcome)
		if cr.NoPrinting {
			// The fullscreen hint comes with another exit code, so the two
			// never compete for the slot.
			m.retry.fullscreen, m.retry.fullscreenWhy = noPrintingAction, noPrintingWhy
		}
		m.retry.certificate = cr.Class == rdp.ClassFailed && cr.Outcome.MaybeCertificate()
		m.view = viewRetry
		// The overlay carries the session's own message; only the other
		// warnings stay on the status line.
		kind := statusInfo
		if warn != "" {
			kind = statusError
		}
		m.setStatus(warn, kind)
	default:
		m.retry = retryState{}
		m.view = viewList
		m.clearUseOnce()
		kind := statusInfo
		if cr.IsError || warn != "" {
			kind = statusError
		}
		m.setStatus(status, kind)
	}
	return m, nil
}

func (m Model) handleRetryKey(key string) (tea.Model, tea.Cmd) {
	// Only c asks for the terminal, and only for the connect it starts.
	m.inTerminal = ""
	switch key {
	case "?":
		return m.openHelp()
	case "esc":
		if m.retry.held != nil {
			m.retry.held.Clear()
		}
		m.retry = retryState{}
		m.clearUseOnce()
		m.view = viewList
		return m, nil
	case "n":
		p := m.retry.profile
		if m.retry.held != nil {
			m.retry.held.Clear()
		}
		m.retry = retryState{}
		m.clearUseOnce()
		// Leave the overlay, as enter does: the check may take a while,
		// and the overlay would be drawn with its message cleared.
		m.view = viewList
		// A new password is a new connect, so its shares are read again,
		// and a refusal comes before the prompt, as it does from the list.
		return m.checkShares(p, stoppedConnect, func(m Model, checked config.CheckedShares, err error) (tea.Model, tea.Cmd) {
			if err != nil {
				m.setStatus(err.Error(), statusError)
				m.view = viewList
				return m, nil
			}
			return m.openModal(p, nil, true, checked)
		})
	case "c":
		if !m.retry.certificate {
			return m, nil
		}
		m.inTerminal = m.retry.profile.Name
		return m.retryConnect()
	case "enter":
		return m.retryConnect()
	default:
		return m, nil
	}
}

// retryConnect connects to the retry overlay's profile again, with the
// password it was given when that was a use-once one.
func (m Model) retryConnect() (tea.Model, tea.Cmd) {
	p := m.retry.profile
	held := m.retry.held
	useOnce := m.retry.useOnce
	m.retry = retryState{}
	// Leave the overlay before starting the client. Connecting is
	// asynchronous in production, so staying here would draw the retry
	// box with its message already cleared.
	m.view = viewList
	if useOnce && held != nil && !held.Empty() {
		cp := *held
		m.useOnce = &cp
		m.useOnceName = p.Name
		return m.connectProfile(p, &cp)
	}
	return m.connectProfile(p, nil)
}

// retryHint does not claim the password was wrong: a session also ends
// early when the host is unreachable or the window is closed. It is offered
// only when the password may be to blame (see rdp.Outcome.MaybeCredentials):
// under "could not connect" or a logoff it pointed at the wrong culprit.
const retryHint = "If the password may be wrong, press n for a new password."

// noPrintingAction and noPrintingWhy are the retry overlay's hint after a
// session that shared a printer through a FreeRDP that cannot print; see
// rdp.Launcher.LacksPrinting.
const (
	noPrintingAction = "Turn the printer off, or install a FreeRDP with printing (CUPS)."
	noPrintingWhy    = "This FreeRDP was built without printing, which probably ended the session."
)

// fullscreenHint is for FreeRDP's SDL client giving up before it connects
// with fullscreen on. On a fractionally scaled Wayland monitor it can misread
// the monitor's size (a 3840x2160 output at 1.6 as 102x102) and fail in
// pre-connect, exit 136, where the X11 client with /f works. That is a
// FreeRDP bug, so the hint offers ways round it: an X11 client when one is
// installed (xfreerdp3, or an unsuffixed xfreerdp that is FreeRDP 3), and
// fullscreen off either way. It searches PATH and may run a client to ask
// its version, so it is asked once, as the session ends, not as the overlay
// draws.
//
// It comes back in two parts. The first is what to do, and is drawn like a
// key hint rather than like the muted lines it used to sit between, where it
// read as more of the same report and was missed. The second is why, which
// is the first of the two to go when the overlay is short.
//
// With monitors chosen by number the likelier cause is a number that is not
// there now, which both clients end the same way, and another client would
// number them differently.
func (a *App) fullscreenHint(p config.Profile, o rdp.Outcome) (action, why string) {
	if len(p.Monitors) > 0 && o.PreConnectFailed() {
		return "Check the monitor numbers with " + o.Client + " /list:monitor, or use all monitors.",
			"A chosen monitor may not be there: the numbers can change with your screens."
	}
	if !p.Fullscreen || !rdp.IsSDLClient(o.Client) || !o.PreConnectFailed() {
		return "", ""
	}
	why = "FreeRDP's SDL client can fail fullscreen on a scaled monitor."
	if x11 := a.installedX11Client(); x11 != "" {
		return "Try the " + x11 + " client, or turn fullscreen off.", why
	}
	return "Try turning fullscreen off.", why
}

// installedX11Client is the first known X11 client on PATH, in the same
// preference order as the form and held to the same FreeRDP 3 rule: an
// unsuffixed xfreerdp that is FreeRDP 2 is not offered. Empty when none is
// installed.
func (a *App) installedX11Client() string {
	for _, c := range a.InstalledClients() {
		if rdp.IsX11Client(c.Name) {
			return c.Name
		}
	}
	return ""
}

// retryBlocks are the overlay's parts in reading order: what happened, what
// to do about a fullscreen failure, how the client exited, why that hint is
// there, what the client last said, and the password hint. The way out comes
// before the exit status because it is the line the user acts on; viewRetry
// ranks them separately, where the explanation goes before the client's own
// line does.
func (m Model) retryBlocks(lo layout) (msg, fullscreen, detail, why, note, hint []string) {
	wrap := lipgloss.NewStyle().Width(max(lo.Inner-2, 1))
	msg = strings.Split(wrap.Render(m.retry.status), "\n")
	for i := range msg {
		msg[i] = strings.TrimRight(msg[i], " ")
	}
	// Every line under the headline sits on the same two-column rail, the
	// wrapped ones included, so the overlay reads as one block with its
	// markers down the left rather than as ragged paragraphs.
	block := func(text string) []string {
		wrapped := strings.Split(lipgloss.NewStyle().Width(max(lo.Inner-2, 1)).Render(text), "\n")
		out := make([]string, 0, len(wrapped))
		for _, ln := range wrapped {
			out = append(out, "  "+m.styles.muted.Render(strings.TrimRight(ln, " ")))
		}
		return out
	}
	if d := retryDetail(m.retry); d != "" {
		detail = block(d)
	}
	action, actionWhy := m.retry.fullscreen, m.retry.fullscreenWhy
	if m.retry.certificate {
		// A certificate refusal ends in exit 143 and the fullscreen
		// failure in 136, so the two never compete for the slot.
		action, actionWhy = certificateAction, certificateWhy
	}
	if action != "" {
		// The arrow and the accent are what set this apart from the muted
		// report around it; the words alone carry it where there is no
		// colour.
		wrapped := strings.Split(lipgloss.NewStyle().Width(max(lo.Inner-2, 1)).Render(action), "\n")
		for i, ln := range wrapped {
			prefix := m.styles.accent.Render("→ ")
			if i > 0 {
				prefix = "  "
			}
			fullscreen = append(fullscreen, prefix+m.styles.primary.Render(strings.TrimRight(ln, " ")))
		}
	}
	if m.retry.certificateAsked {
		actionWhy = certificateAskedWhy
	}
	if actionWhy != "" {
		why = block(actionWhy)
	}
	if m.retry.note != "" {
		// One line only: a client's log line can be long, and the hint
		// below it matters more than its tail.
		note = block(truncate("client: "+m.retry.note, max(lo.Inner-2, 1)))
	}
	if m.retry.class != rdp.ClassStartError && (m.retry.outcome.MaybeCredentials() || m.retry.profile.Gateway != "" && m.retry.outcome.GatewayRefused()) {
		hint = block(retryHint)
	}
	return msg, fullscreen, detail, why, note, hint
}

// viewRetry renders the overlay in at most room lines. The message is what
// happened and always stays; how the client exited comes next, since it is
// a fact the user cannot see anywhere else, then the fullscreen hint, which
// says what to do about a failure the rest only describe, then what the
// client itself last said; the password hint repeats a footer key and goes
// first.
func (m Model) viewRetry(lo layout, room int) []string {
	room = max(room, 1)
	msg, fullscreen, detail, why, note, hint := m.retryBlocks(lo)
	if len(msg) > room {
		// Cut the message itself rather than let clipLines swap its last
		// line for a bare "…": at one line that took the ▲ marker and every
		// word of the status with it.
		rest := strings.Join(msg[room-1:], " ")
		msg = append(msg[:room-1], truncate(rest, max(lo.Inner-2, 1)))
	}
	lines := make([]string, 0, room)
	for i, ln := range msg {
		prefix := "  "
		if i == 0 {
			prefix = m.styles.warning.Render("▲ ")
		}
		lines = append(lines, prefix+m.styles.primary.Bold(true).Render(ln))
	}
	// What to keep is decided by rank, and only then drawn in reading
	// order. A block that does not fit does not let a shorter one behind it
	// in: the overlay used to hand the last line to whichever block was
	// small enough, so a one-line "client:" note could take the line from
	// the way out that had just been raised above it.
	room -= len(lines)
	keep := map[int][]string{}
	for i, block := range [][]string{fullscreen, detail, note, why, hint} {
		if len(block) == 0 {
			continue
		}
		if room < len(block) {
			break
		}
		room -= len(block)
		keep[i] = block
	}
	for _, i := range []int{0, 1, 3, 2, 4} {
		lines = append(lines, keep[i]...)
	}
	return lines
}

// retryDetail says how long the session lasted and how the client exited,
// when the client ran at all. A start error has no outcome to report.
func retryDetail(r retryState) string {
	if r.class != rdp.ClassShortSession && r.class != rdp.ClassFailed {
		return ""
	}
	o := r.outcome
	d := "after " + o.Duration.Round(100*time.Millisecond).String()
	switch {
	case o.Duration < time.Second:
		// Rounded, the shortest runs read "after 0s", as if the client had
		// not run at all.
		d = "within a second"
	case o.Duration >= time.Minute:
		d = "after " + o.Duration.Round(time.Second).String()
	}
	if o.Signaled {
		return fmt.Sprintf("The client was stopped by signal %d %s.", o.ExitCode-128, d)
	}
	return fmt.Sprintf("The client exited with status %d %s.", o.ExitCode, d)
}
