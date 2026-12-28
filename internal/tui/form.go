package tui

import (
	"errors"
	"reflect"
	"slices"

	"charm.land/bubbles/v2/key"
	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"

	"github.com/gaius-codius/wicket/internal/config"
	"github.com/gaius-codius/wicket/internal/rdp"
	"github.com/gaius-codius/wicket/internal/secret"
)

// Field ids run in the order the form shows them, which is also tab order.
const (
	fieldName = iota
	fieldHost
	fieldUser
	fieldDomain
	fieldSize
	fieldFullscreen
	fieldMultimon
	fieldDynamic
	fieldScale
	fieldClipboard
	fieldPrinter
	fieldSound
	fieldMicrophone
	fieldShareHome
	fieldShareAdd
	fieldPassword
	fieldForget
	fieldClient
	fieldGateway
	fieldGatewayUse
	fieldAdmin
	fieldCount
)

// fieldNone marks an error that belongs to no row.
const fieldNone = -1

// fieldSpec is what the form knows about a field besides its value.
type fieldSpec struct {
	// label is what the form calls the field. It is for people, not for
	// matching: a config key and a label differ ("dynamic_resolution" and
	// "dynamic resolution"), and matching errors by label once left the
	// error for that field unattached to it.
	label string
	// key is the name validation errors use for the field: the config key,
	// or "password", which SaveProfile uses for the keyring. "forget
	// password" has none; nothing can be wrong with it.
	key string
	// help says what the field is for. Text between backquotes is a key.
	help string
}

// fieldSpecs describes each field, indexed by its id.
var fieldSpecs = [fieldCount]fieldSpec{
	fieldName: {
		label: "name",
		key:   "name",
		help:  "What the list and wicket connect call it.",
	},
	fieldHost: {
		label: "host",
		key:   "host",
		help:  "IP address or hostname of the machine, with an optional :port.",
	},
	fieldUser: {
		label: "user",
		key:   "user",
		help:  "The account to sign in as.",
	},
	fieldDomain: {
		label: "domain",
		key:   "domain",
		help:  "The Windows domain of the account, if it has one.",
	},
	fieldSize: {
		label: "size",
		key:   "size",
		help:  "WIDTHxHEIGHT or N%. Empty uses the client default.",
	},
	fieldFullscreen: {
		label: "fullscreen",
		key:   "fullscreen",
		help:  "Start the session full screen. `space` switches.",
	},
	fieldMultimon: {
		label: "monitors",
		key:   "monitors",
		help:  "All, or those you choose, are full screen. `←/→` to choose.",
	},
	fieldDynamic: {
		label: "dynamic resolution",
		key:   "dynamic_resolution",
		help:  "Resize the remote desktop with the window. `space` switches.",
	},
	fieldScale: {
		label: "scale",
		key:   "scale",
		help:  "`←/→` to choose.",
	},
	fieldClipboard: {
		label: "clipboard",
		key:   "clipboard",
		help:  "Copy and paste between here and there. `space` switches.",
	},
	fieldPrinter: {
		label: "printer",
		key:   "printer",
		help:  "Let the remote machine see and use printers here. `←/→` to choose.",
	},
	fieldSound: {
		label: "sound",
		key:   "sound",
		help:  "Play it here, on the remote machine, or not at all. `←/→` to choose.",
	},
	fieldMicrophone: {
		label: "microphone",
		key:   "microphone",
		help:  "Lets the remote machine record from here at any time. `space` switches.",
	},
	fieldShareHome: {
		label: "home folder",
		key:   "share_home",
		help:  "Home, read-write, and wherever its links lead, / included. `space` switches.",
	},
	fieldShareAdd: {
		label: "add folder",
		key:   "shares",
		help:  "Share another local folder as a drive. `enter` adds one.",
	},
	fieldPassword: {
		label: "password",
		key:   "password",
		help:  "Saved in the keyring on `ctrl+s`. Empty keeps what is stored.",
	},
	fieldForget: {
		label: "forget password",
		help:  "Deletes the stored password on save. `space` switches.",
	},
	fieldClient: {
		label: "client",
		key:   "client",
		help:  "`←/→` to choose.",
	},
	fieldGateway: {
		label: "gateway",
		key:   "gateway",
		help:  "A Remote Desktop Gateway. It gets this profile's user and password.",
	},
	fieldGatewayUse: {
		label: "use gateway",
		key:   "gateway_direct_first",
		help:  "When needed tries the host directly first. `←/→` to choose.",
	},
	fieldAdmin: {
		label: "admin session",
		key:   "admin",
		help:  "The server's admin (console) session. `space` switches.",
	},
}

// fieldForKey returns the field a validation error names.
func fieldForKey(key string) (int, bool) {
	for id, spec := range fieldSpecs {
		if spec.key != "" && spec.key == key {
			return id, true
		}
	}
	return fieldNone, false
}

// formSection is a titled group of rows.
type formSection struct {
	title  string
	fields []int
}

// formSections groups the rows. The order here is the order on screen and
// the order tab walks them.
var formSections = []formSection{
	{"CONNECTION", []int{fieldName, fieldHost, fieldUser, fieldDomain}},
	{"DISPLAY", []int{fieldSize, fieldFullscreen, fieldMultimon, fieldDynamic, fieldScale}},
	{"SHARING", []int{fieldClipboard, fieldPrinter, fieldSound, fieldMicrophone, fieldShareHome, fieldShareAdd}},
	{"PASSWORD", []int{fieldPassword, fieldForget}},
	{"ADVANCED", []int{fieldClient, fieldGateway, fieldGatewayUse, fieldAdmin}},
}

type formState struct {
	oldName  string
	p        config.Profile
	field    int
	password string
	forget   bool
	// err is the message on screen, and errField the row it belongs to,
	// or fieldNone for one shown below the form.
	err      string
	errField int

	// inputs holds a text input for each text field, indexed by field.
	inputs [fieldCount]textinput.Model
	// orig is the profile as opened, for detecting unsaved changes.
	orig config.Profile
	// confirmDiscard is set while asking whether to drop unsaved changes.
	confirmDiscard bool
	// quitOnDiscard is set when ctrl+c raised the question, so a yes quits
	// Wicket, as the ctrl+c meant, rather than going back to the list.
	quitOnDiscard bool
	// nameSelected is set while the name's whole text is selected, as it is
	// when a copy opens, so typing replaces the suggested name. The text
	// input has no selection of its own; see takeSelection.
	nameSelected bool

	// clients are the choices the client row cycles through, "custom…"
	// aside: the known FreeRDP clients found on PATH when the form opened,
	// in order of preference, then the configured client if it is not one
	// of them, so that opening and saving a profile never changes it.
	// clientAt is the current choice; len(clients) is "custom…", where the
	// row is a text input. With no known client installed that is the
	// only choice.
	clients  []string
	clientAt int
	// detected is how many of clients were found on PATH.
	detected int
	// clientMissing is the configured client when PATH did not have it as
	// the form opened. PATH is searched once, then, rather than per frame.
	clientMissing string

	// monitorsAt is the monitors row's current choice. On monitorsChosen the
	// row is a text input, and monitorText is what is typed there. p.Monitors
	// is what that says, or nil while it says no list a profile could hold;
	// saveForm asks for one rather than save that as every monitor.
	monitorsAt  monitorChoice
	monitorText string
	// monitorsFor is the client the numbers were loaded or last typed for.
	monitorsFor string

	// printerAt is the printer row's current choice. On printerNamed the row
	// is a text input, whose name may still be empty; p.Printer then shares
	// nothing, and saveForm asks for the name rather than save it as off.
	printerAt printerChoice

	// shareEdit is the Shares index being typed into, or -1. sharePart is
	// "path" or "name". shareInput holds that edit; share rows do not use
	// the inputs table.
	shareEdit  int
	sharePart  string
	shareInput textinput.Model
}

// The methods that only read the form take a pointer too: it holds a text
// input per field, about 170 KB, and copying it for each call was most of the
// cost of drawing the form.

// clientCustom reports whether the client row is the free-text input.
func (f *formState) clientCustom() bool { return f.clientAt >= len(f.clients) }

// setClientChoice moves the client row to choice at, wrapping, and takes
// the value that choice stands for. The custom text is kept while another
// choice is shown, so coming back to "custom…" finds it as it was left.
func (f *formState) setClientChoice(at int) {
	n := len(f.clients) + 1
	at = (at%n + n) % n
	wasCustom := f.clientCustom()
	f.clientAt = at
	focused := f.field == fieldClient
	if f.clientCustom() {
		f.p.Client = f.inputs[fieldClient].Value()
		if focused && !wasCustom {
			f.inputs[fieldClient].Focus()
			f.inputs[fieldClient].CursorEnd()
		}
		return
	}
	if focused && wasCustom {
		f.inputs[fieldClient].Blur()
	}
	f.p.Client = f.clients[at]
}

// setMonitorChoice moves the monitors row to choice at. The numbers typed are
// kept while another choice is shown, as the client row keeps its own.
// Several monitors are full screen on each of them, so those choices turn
// fullscreen on.
func (f *formState) setMonitorChoice(at monitorChoice) {
	f.monitorsAt = at
	in := &f.inputs[fieldMultimon]
	in.Blur()
	f.p.Multimon = at != monitorsOne
	if f.p.Multimon {
		f.p.Fullscreen = true
	}
	f.p.Monitors, _ = f.typedMonitors()
	if at == monitorsChosen && f.field == fieldMultimon {
		in.Focus()
		in.CursorEnd()
	}
	if f.errField == fieldMultimon {
		f.clearError()
	}
}

// typedMonitors is the list the monitors row holds: none but on
// monitorsChosen, where having none is an error.
func (f *formState) typedMonitors() (config.Monitors, error) {
	if f.monitorsAt != monitorsChosen {
		return nil, nil
	}
	list, err := config.ParseMonitors(f.monitorText)
	if err == nil && len(list) == 0 {
		err = &config.FieldError{Field: fieldSpecs[fieldMultimon].key, Msg: "type the monitor numbers, or choose one or all"}
	}
	return list, err
}

// monitorsStale reports whether the row's numbers were given for a client
// that numbers monitors in another way than the one now chosen.
func (f *formState) monitorsStale() bool {
	return f.monitorsAt == monitorsChosen && f.monitorText != "" && !sameNumbering(f.monitorsFor, f.p.Client)
}

// sameNumbering reports whether clients a and b number monitors alike: the
// same client, or one kind of FreeRDP client under two names.
func sameNumbering(a, b string) bool {
	return a == b || rdp.IsSDLClient(a) && rdp.IsSDLClient(b) || rdp.IsX11Client(a) && rdp.IsX11Client(b)
}

// setPrinterChoice moves the printer row to choice at. The name typed is
// kept while another choice is shown, as the client row keeps its own.
func (f *formState) setPrinterChoice(at printerChoice) {
	f.printerAt = at
	in := &f.inputs[fieldPrinter]
	in.Blur()
	switch at {
	case printerOff:
		f.p.Printer = config.Printer{}
	case printerAll:
		f.p.Printer = config.Printer{All: true}
	case printerNamed:
		f.p.Printer = config.Printer{Name: in.Value()}
		if f.field == fieldPrinter {
			in.Focus()
			in.CursorEnd()
		}
	}
	if f.errField == fieldPrinter {
		f.clearError()
	}
}

// leavesText reports whether key takes a row that is both choices and a text
// input back to its choices: ← with the cursor already at the start, where it
// would otherwise do nothing. Everywhere else ← moves in the text.
func (f *formState) leavesText(key string) bool {
	switch {
	case f.field == fieldClient && f.clientCustom() && len(f.clients) > 0,
		f.field == fieldMultimon && f.monitorsAt == monitorsChosen,
		f.field == fieldPrinter && f.printerAt == printerNamed:
		return key == "left" && f.inputs[f.field].Position() == 0
	}
	return false
}

// textValue returns a pointer to the string a text field edits.
func (f *formState) textValue(id int) *string {
	switch id {
	case fieldName:
		return &f.p.Name
	case fieldHost:
		return &f.p.Host
	case fieldUser:
		return &f.p.User
	case fieldDomain:
		return &f.p.Domain
	case fieldClient:
		// Only "custom…" is typed; the other choices are picked.
		if f.clientCustom() {
			return &f.p.Client
		}
	case fieldMultimon:
		if f.monitorsAt == monitorsChosen {
			return &f.monitorText
		}
	case fieldPrinter:
		if f.printerAt == printerNamed {
			return &f.p.Printer.Name
		}
	case fieldSize:
		return &f.p.Size
	case fieldGateway:
		return &f.p.Gateway
	case fieldPassword:
		return &f.password
	}
	return nil
}

// sections lists the groups this form shows, holding only the rows it shows.
// "forget password" only appears on an edit: a profile being added has no
// stored password to delete, so the row would be inert and would still mark
// the form dirty.
func (f *formState) sections() []formSection {
	out := make([]formSection, 0, len(formSections))
	for _, sec := range formSections {
		ids := make([]int, 0, len(sec.fields)+len(f.p.Shares))
		for _, id := range sec.fields {
			if id == fieldForget && f.oldName == "" {
				continue
			}
			if id == fieldShareAdd {
				for i := range f.p.Shares {
					ids = append(ids, shareRow(i))
				}
			}
			ids = append(ids, id)
		}
		out = append(out, formSection{sec.title, ids})
	}
	return out
}

// fields lists the rows this form shows, in order.
func (f *formState) fields() []int {
	ids := make([]int, 0, fieldCount)
	for _, sec := range f.sections() {
		ids = append(ids, sec.fields...)
	}
	return ids
}

// shows reports whether field id is one of this form's rows.
func (f *formState) shows(id int) bool {
	return slices.Contains(f.fields(), id)
}

// setError shows err, under the field it names when it names one this form
// shows. The field's own row already says which field it is, so only the
// message goes under it.
func (f *formState) setError(err error) {
	f.err, f.errField = err.Error(), fieldNone
	var fe *config.FieldError
	if !errors.As(err, &fe) {
		return
	}
	if id, ok := shareErrorField(*f, fe); ok {
		f.err, f.errField = fe.Msg, id
		return
	}
	if id, ok := fieldForKey(fe.Field); ok && f.shows(id) {
		f.err, f.errField = fe.Msg, id
	}
}

func (f *formState) clearError() { f.err, f.errField = "", fieldNone }

// fieldIndex is the focused field's position among the visible rows, which is
// not its id once a row is hidden.
func (f *formState) fieldIndex() int {
	for i, id := range f.fields() {
		if id == f.field {
			return i
		}
	}
	return 0
}

// step moves focus by delta over the visible rows. tab wraps; arrows stop at
// the first and last row.
func (f *formState) step(delta int, wrap bool) {
	ids := f.fields()
	i := f.fieldIndex() + delta
	if wrap {
		i = (i + len(ids)) % len(ids)
	} else {
		i = min(max(i, 0), len(ids)-1)
	}
	f.focus(ids[i])
}

// dirty reports whether anything differs from the profile as opened.
func (f *formState) dirty() bool {
	// Numbers that make no list leave p as every monitor would.
	if _, err := f.typedMonitors(); err != nil {
		return true
	}
	return !reflect.DeepEqual(f.p, f.orig) || f.password != "" || f.forget
}

func (m Model) openForm(oldName string, p config.Profile) (tea.Model, tea.Cmd) {
	// One PATH search per form: the row's choices, a new profile's client
	// and the "not found" marker all come from it.
	installed := m.app.InstalledClients()
	if p.Client == "" {
		p.Client = rdp.PreferredClient(installed)
	}
	if p.Scale == 0 {
		p.Scale = config.DefaultScale
	}
	// Two clones: the working copy and the dirty snapshot must not share
	// Shares with each other or with the loaded config.
	p = p.Clone()
	if oldName == "" {
		// New and duplicate profiles get a fresh id before any keyring call.
		p = config.FreshID(p)
	}
	f := formState{oldName: oldName, p: p, orig: p.Clone(), errField: fieldNone, shareEdit: -1, shareInput: newShareInput()}
	for _, c := range installed {
		f.clients = append(f.clients, c.Name)
	}
	f.detected = len(f.clients)
	custom := ""
	if at := slices.Index(f.clients, p.Client); at >= 0 {
		f.clientAt = at
	} else {
		if !m.app.Installed(p.Client) {
			f.clientMissing = p.Client
		}
		// Something no choice stands for is shown as it is: as a choice of
		// its own beside the installed clients, or in the text input when
		// there are none.
		custom = p.Client
		if f.detected > 0 {
			f.clients = append(f.clients, p.Client)
			f.clientAt = f.detected
		} else {
			f.clientAt = len(f.clients)
		}
	}
	f.monitorText, f.monitorsFor = p.Monitors.String(), p.Client
	switch {
	case len(p.Monitors) > 0:
		f.monitorsAt = monitorsChosen
	case p.Multimon:
		f.monitorsAt = monitorsAll
	}
	switch {
	case p.Printer.All:
		f.printerAt = printerAll
	case p.Printer.Name != "":
		f.printerAt = printerNamed
	}
	for id := range fieldCount {
		v := f.textValue(id)
		if id == fieldClient {
			// The input exists whatever the choice, for "custom…".
			v = &custom
		}
		if id == fieldMultimon {
			v = &f.monitorText
		}
		if id == fieldPrinter {
			v = &p.Printer.Name
		}
		if v != nil {
			f.inputs[id] = m.newInput(*v, id == fieldPassword)
			f.inputs[id].Placeholder = f.emptyHint(id)
		}
	}
	f.focus(fieldName)
	m.form = f
	m.view = viewForm
	// A stale note is cleared by Update as the form opens; a warning stays.
	return m, nil
}

func (f *formState) textFocused() bool {
	if _, ok := shareIndex(f.field); ok && f.shareEdit >= 0 {
		return true
	}
	switch f.field {
	case fieldName, fieldHost, fieldUser, fieldDomain, fieldSize, fieldPassword, fieldGateway:
		return true
	case fieldClient:
		return f.clientCustom()
	case fieldMultimon:
		return f.monitorsAt == monitorsChosen
	case fieldPrinter:
		return f.printerAt == printerNamed
	default:
		return false
	}
}

func (m Model) handleFormKey(msg tea.Msg, key string) (tea.Model, tea.Cmd) {
	f := m.form
	if f.confirmDiscard {
		switch key {
		case "y", "Y":
			if f.quitOnDiscard {
				return m.interrupt()
			}
			return m.cancelForm()
		case "n", "N", "esc":
			f.confirmDiscard, f.quitOnDiscard = false, false
		}
		m.form = f
		return m, nil
	}
	switch key {
	case "esc":
		if f.shareEdit >= 0 {
			f.endShareEdit(false)
			m.form = f
			return m, nil
		}
		if f.dirty() {
			f.confirmDiscard = true
			m.form = f
			return m, nil
		}
		return m.cancelForm()
	case "ctrl+s":
		if f.shareEdit >= 0 {
			f.endShareEdit(true)
		}
		m.form = f
		return m.saveForm()
	case "tab":
		f.step(1, true)
	case "shift+tab":
		f.step(-1, true)
	case "up":
		f.step(-1, false)
	case "down":
		f.step(1, false)
	default:
		if f.leavesText(key) {
			f.prevChoice()
			break
		}
		if f.textFocused() {
			if _, ok := shareIndex(f.field); ok && f.shareEdit >= 0 {
				if key == "enter" {
					f.endShareEdit(true)
					break
				}
				f.editShareText(msg)
				break
			}
			if key == "enter" {
				f.step(1, true)
				break
			}
			f.editText(msg)
			break
		}
		switch key {
		case "?":
			return m.openHelp()
		case "enter", "space":
			m.toggleFormField(&f)
		case "n":
			if i, ok := shareIndex(f.field); ok {
				f.beginShareEdit(i, "name")
			}
		case "d":
			if i, ok := shareIndex(f.field); ok {
				f.removeShare(i)
			}
		case "left", "h":
			f.prevChoice()
		case "right", "l":
			f.nextChoice()
		}
	}
	m.form = f
	return m, nil
}

// prevChoice moves the focused row to its previous choice, if it has choices.
func (f *formState) prevChoice() {
	switch f.field {
	case fieldMultimon:
		f.setMonitorChoice(prevChoice(monitorChoices, f.monitorsAt))
	case fieldScale:
		f.p.Scale = prevChoice(scaleChoices, f.p.Scale)
	case fieldSound:
		f.p.Sound = prevChoice(soundChoices, f.p.Sound)
	case fieldClient:
		f.setClientChoice(f.clientAt - 1)
	case fieldGatewayUse:
		f.p.GatewayDirectFirst = prevChoice(gatewayChoices, f.p.GatewayDirectFirst)
	case fieldPrinter:
		f.setPrinterChoice(prevChoice(printerChoices, f.printerAt))
	}
}

// nextChoice moves the focused row to its next choice, if it has choices.
func (f *formState) nextChoice() {
	switch f.field {
	case fieldMultimon:
		f.setMonitorChoice(nextChoice(monitorChoices, f.monitorsAt))
	case fieldScale:
		f.p.Scale = nextChoice(scaleChoices, f.p.Scale)
	case fieldSound:
		f.p.Sound = nextChoice(soundChoices, f.p.Sound)
	case fieldClient:
		f.setClientChoice(f.clientAt + 1)
	case fieldGatewayUse:
		f.p.GatewayDirectFirst = nextChoice(gatewayChoices, f.p.GatewayDirectFirst)
	case fieldPrinter:
		f.setPrinterChoice(nextChoice(printerChoices, f.printerAt))
	}
}

// editText sends msg to the focused text input and copies the result back.
// A typed password is always stored, so typing one clears a pending "forget":
// the two requests contradict each other and the typed password is the more
// explicit of the pair.
func (f *formState) editText(msg tea.Msg) {
	id := f.field
	in := f.inputs[id]
	if id == fieldName && f.nameSelected {
		var used bool
		if in, used = takeSelection(in, msg); used {
			f.nameSelected = false
			f.inputs[id] = in
			f.p.Name = in.Value()
			return
		}
	}
	beforeVal, beforePos := in.Value(), in.Position()
	in, err := updateInput(in, msg, id == fieldPassword)
	if err != nil {
		// A refused paste leaves the name, and its selection, as they were.
		f.err, f.errField = err.Error(), id
		return
	}
	// Harmless keys (F1, ctrl+x, disabled paste, …) must not drop the
	// selection the way a real edit would. Clear it only when the value or
	// the cursor actually moved.
	if id == fieldName && (in.Value() != beforeVal || in.Position() != beforePos) {
		f.nameSelected = false
	}
	f.inputs[id] = in
	if f.err != "" && f.errField == id {
		f.clearError()
	}
	v := f.textValue(id)
	before := *v
	*v = in.Value()
	if id == fieldMultimon && *v != before {
		was := f.p.Monitors
		f.p.Monitors, _ = f.typedMonitors()
		// A space or a comma more says nothing about the new client, but
		// anything typed on an empty row is for it.
		if before == "" || !slices.Equal(was, f.p.Monitors) {
			f.monitorsFor = f.p.Client
		}
	}
	if id == fieldPassword && before == "" && *v != "" {
		f.forget = false
	}
}

// takeSelection applies msg to an input whose whole text is selected. Text or
// a paste replaces the selection, so the input comes back empty for msg to
// type into. A deletion clears it, and a movement puts the cursor at the
// selection's start or end; either uses msg up.
func takeSelection(in textinput.Model, msg tea.Msg) (textinput.Model, bool) {
	switch k := msg.(type) {
	case tea.PasteMsg:
		in.SetValue("")
	case tea.KeyPressMsg:
		km := in.KeyMap
		switch {
		case key.Matches(k, km.DeleteCharacterBackward, km.DeleteCharacterForward, km.DeleteWordBackward,
			km.DeleteWordForward, km.DeleteBeforeCursor, km.DeleteAfterCursor):
			in.SetValue("")
			return in, true
		case key.Matches(k, km.CharacterBackward, km.WordBackward, km.LineStart):
			in.CursorStart()
			return in, true
		case key.Matches(k, km.CharacterForward, km.WordForward, km.LineEnd):
			in.CursorEnd()
			return in, true
		case k.Text != "":
			in.SetValue("")
		}
	}
	return in, false
}

// focus moves to field id, moving the text cursor with it.
func (f *formState) focus(id int) {
	if id != fieldName {
		f.nameSelected = false
	}
	if f.shareEdit >= 0 {
		// Leaving the row keeps what was typed; cancelling is esc.
		if cur, ok := shareIndex(f.field); !ok || cur != f.shareEdit || id != shareRow(f.shareEdit) {
			f.endShareEdit(true)
		}
	}
	if f.textValue(f.field) != nil {
		f.inputs[f.field].Blur()
	}
	f.field = id
	if f.textValue(id) != nil {
		f.inputs[id].Focus()
		f.inputs[id].CursorEnd()
	}
}

// emptyHint is what an empty text field shows in place of a value: whether
// it has to be filled, or what leaving it empty does. The password hints say
// only what a blank does; the form never asks the keyring whether a password
// is stored.
func (f *formState) emptyHint(id int) string {
	switch id {
	case fieldName, fieldHost, fieldUser:
		return "required"
	case fieldClient:
		if f.detected == 0 {
			return "no FreeRDP 3 client found"
		}
		return "binary name"
	case fieldDomain:
		return "optional"
	case fieldSize:
		return "client default"
	case fieldGateway:
		return "none"
	case fieldMultimon:
		return "numbers, such as 0,1"
	case fieldPrinter:
		return "printer name"
	case fieldPassword:
		if f.oldName == "" {
			return "type to save in the keyring"
		}
		return "leave blank to keep any saved one"
	}
	return ""
}

func (m *Model) toggleFormField(f *formState) {
	switch f.field {
	case fieldFullscreen:
		f.p.Fullscreen = !f.p.Fullscreen
		// All monitors means full screen on each of them, so a window is
		// one monitor.
		if !f.p.Fullscreen {
			f.setMonitorChoice(monitorsOne)
		}
	case fieldClipboard:
		f.p.Clipboard = !f.p.Clipboard
	case fieldMultimon, fieldPrinter, fieldSound, fieldScale, fieldClient, fieldGatewayUse:
		f.nextChoice()
	case fieldMicrophone:
		f.p.Microphone = !f.p.Microphone
	case fieldShareHome:
		f.p.ShareHome = !f.p.ShareHome
	case fieldShareAdd:
		f.addShare()
	case fieldDynamic:
		f.p.DynamicResolution = !f.p.DynamicResolution
	case fieldAdmin:
		f.p.Admin = !f.p.Admin
	case fieldForget:
		f.forget = !f.forget
		if f.forget {
			// Forgetting and typing a replacement are contradictory, so the
			// switch drops the typed password the same way typing one drops
			// the switch.
			f.password = ""
			f.inputs[fieldPassword].SetValue("")
		}
	default:
		if i, ok := shareIndex(f.field); ok {
			f.beginShareEdit(i, "path")
		}
	}
}

func (m Model) cancelForm() (tea.Model, tea.Cmd) {
	m.form.password = ""
	m.form = formState{}
	m.view = viewList
	return m, nil
}

func (m Model) saveForm() (tea.Model, tea.Cmd) {
	f := m.form
	f.clearError()
	// Trim before saving rather than after: SaveProfile trims its own copy,
	// so the form was left holding " work " and selected a profile by a name
	// that no longer existed.
	trim(&f.p.Name, &f.p.Host, &f.p.User, &f.p.Domain, &f.p.Client, &f.p.Size, &f.p.Printer.Name, &f.p.Gateway)
	if _, err := f.typedMonitors(); err != nil {
		f.setError(err)
		f.focus(fieldMultimon)
		m.form = f
		return m, nil
	}
	if f.printerAt == printerNamed && f.p.Printer.Name == "" {
		f.err, f.errField = "type the printer's name, or choose off or all", fieldPrinter
		f.focus(fieldPrinter)
		m.form = f
		return m, nil
	}
	// A typed password is stored, an empty one leaves the keyring as it is,
	// and the forget switch clears it. editText and toggleFormField keep the
	// first and last of those from being asked for at once.
	var intent PasswordIntent
	switch {
	case f.password != "":
		pw, err := secret.NewPassword(f.password)
		if err != nil {
			f.err, f.errField = err.Error(), fieldPassword
			f.focus(fieldPassword)
			m.form = f
			return m, nil
		}
		intent = PasswordIntent{Action: PasswordSet, Password: pw}
	case f.forget:
		intent = PasswordIntent{Action: PasswordForget}
	}
	// The save's keyring steps run off the update loop; see keyring.go.
	return m.beginSave(f, intent)
}
