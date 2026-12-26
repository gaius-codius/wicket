package importer

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/gaius-codius/wicket/internal/config"
)

// Remmina viewmode values that mean fullscreen (from Remmina's remmina_pref.h).
const (
	remminaFullscreenMode         = 2
	remminaScrolledFullscreenMode = 3
	remminaViewportFullscreenMode = 4
)

// remminaResCustom is Remmina's RES_USE_CUSTOM resolution_mode: only then
// are resolution_width and resolution_height the size to ask for. The other
// modes (client resolution, initial window size) keep stale values there.
const remminaResCustom = 0

// DefaultRemminaDir is Remmina's usual profile directory.
func DefaultRemminaDir() string {
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return ""
	}
	return filepath.Join(home, ".local", "share", "remmina")
}

// ParseRemminaDir reads every *.remmina file in dir (non-recursive).
func ParseRemminaDir(dir string) (ok []config.Import, skipped []Skip, err error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, nil, err
	}
	var found bool
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(strings.ToLower(e.Name()), ".remmina") {
			continue
		}
		found = true
		path := filepath.Join(dir, e.Name())
		p, skip, perr := ParseRemminaFile(path)
		if perr != nil {
			skipped = append(skipped, Skip{Name: e.Name(), Reason: perr.Error()})
			continue
		}
		if skip.Reason != "" {
			skipped = append(skipped, skip)
			continue
		}
		ok = append(ok, p)
	}
	if !found {
		return nil, nil, fmt.Errorf("no .remmina files in %s", dir)
	}
	return ok, skipped, nil
}

// ParseRemminaFile reads one Remmina connection file.
func ParseRemminaFile(path string) (config.Import, Skip, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return config.Import{}, Skip{}, err
	}
	return ParseRemmina(data, filepath.Base(path))
}

// ParseRemmina maps a Remmina INI document to a wicket profile.
// Only protocol=RDP is accepted. Password-family keys are never stored.
func ParseRemmina(data []byte, sourceName string) (config.Import, Skip, error) {
	vals, err := parseINISection(data, "remmina")
	if err != nil {
		return config.Import{}, Skip{}, err
	}
	if len(vals) == 0 {
		return config.Import{}, Skip{Name: sourceName, Reason: "no [remmina] section"}, nil
	}
	proto := strings.ToUpper(strings.TrimSpace(vals["protocol"]))
	name := strings.TrimSpace(vals["name"])
	if name == "" {
		name = strings.TrimSuffix(sourceName, filepath.Ext(sourceName))
	}
	if proto != "RDP" {
		reason := "not RDP"
		if proto != "" {
			reason = "not RDP (" + proto + ")"
		}
		return config.Import{}, Skip{Name: name, Reason: reason}, nil
	}
	p := config.DefaultProfile()
	p.Name = name
	p.Host = strings.TrimSpace(vals["server"])
	p.User, p.Domain = splitAccount(vals["username"], vals["domain"])
	p.Fullscreen = remminaFullscreen(vals["viewmode"])
	p.Size = remminaSize(vals["resolution_mode"], vals["resolution_width"], vals["resolution_height"])
	if off, ok := keyFileBool(vals["disableclipboard"]); ok {
		p.Clipboard = !off
	}
	if on, ok := keyFileBool(vals["console"]); ok {
		p.Admin = on
	}
	refused := remminaGateway(&p, vals)
	var folders []config.DroppedShare
	p.Shares, folders = remminaShares(vals["sharefolder"], vals["drive"])
	refused = append(refused, folders...)
	if on, ok := keyFileBool(vals["shareprinter"]); ok && on {
		// Remmina shares only the printers printer_overrides lists, when it
		// lists any, so all of them would be more than the file shared.
		if strings.TrimSpace(vals["printer_overrides"]) == "" {
			p.Printer.All = true
		} else {
			refused = append(refused, config.DroppedShare{Setting: "printer", Reason: printerOverridesReason})
		}
	}
	p.Sound = remminaSound(vals["sound"])
	mic, isFlag := keyFileBool(vals["microphone"])
	p.Microphone = mic
	switch {
	case !isFlag && strings.TrimSpace(vals["microphone"]) != "":
		// FreeRDP's own arguments, which can name one microphone of several:
		// plainly on could open another.
		refused = append(refused, config.DroppedShare{Setting: "microphone", Reason: microphoneArgsReason})
	case p.Sound == config.SoundLocal && !mic:
		// Remmina 1.4.12 and later open the microphone too, though the file
		// says nothing of it.
		refused = append(refused, config.DroppedShare{Setting: "microphone", Reason: localSoundReason})
	}
	return config.Import{Profile: p, Refused: refused}, Skip{}, nil
}

// printerOverridesReason is why an import leaves the printer off.
const printerOverridesReason = "the file shares only the printers in printer_overrides; choose one in wicket"

// localSoundReason is why an import that plays the sound here says that the
// microphone is off.
const localSoundReason = "newer versions of Remmina turn it on with local sound; turn it on in wicket if you want it"

// microphoneArgsReason is why an import leaves the microphone off when the
// file sets more than on or off.
const microphoneArgsReason = "the file sets options for it, such as which one; turn it on in wicket to use the default one"

// remminaSound reads sound: off, remote, or local, which older versions
// followed with a sampling rate, as in "local,22050,2". Anything else is off,
// as it is in Remmina.
func remminaSound(v string) config.Sound {
	where, _, _ := strings.Cut(strings.TrimSpace(v), ",")
	switch where {
	case "local":
		return config.SoundLocal
	case "remote":
		return config.SoundRemote
	}
	return config.SoundOff
}

// keyFileBool reads a Remmina flag, which it writes as 0 or 1; GKeyFile's
// true and false are read too. ok is false when the key is missing or holds
// anything else, so the profile keeps Wicket's default.
func keyFileBool(v string) (b, ok bool) {
	switch strings.ToLower(strings.TrimSpace(v)) {
	case "1", "true":
		return true, true
	case "0", "false":
		return false, true
	}
	return false, false
}

func remminaFullscreen(viewmode string) bool {
	n, err := strconv.Atoi(strings.TrimSpace(viewmode))
	if err != nil {
		return false
	}
	switch n {
	case remminaFullscreenMode, remminaScrolledFullscreenMode, remminaViewportFullscreenMode:
		return true
	default:
		return false
	}
}

// remminaSize is the custom size, when the profile asks for one. A file from
// before resolution_mode has only the width and height, which Remmina reads
// as custom when both are set.
func remminaSize(mode, w, h string) string {
	if m := strings.TrimSpace(mode); m != "" {
		if n, err := strconv.Atoi(m); err != nil || n != remminaResCustom {
			return ""
		}
	}
	ww, errW := strconv.Atoi(strings.TrimSpace(w))
	hh, errH := strconv.Atoi(strings.TrimSpace(h))
	if errW != nil || errH != nil || ww < 1 || hh < 1 {
		return ""
	}
	return fmt.Sprintf("%dx%d", ww, hh)
}

// dropUPNDomain keeps a UPN user (alice@corp.com) and drops a domain set
// beside it: the UPN already names the domain, and the pair together is one
// Wicket refuses, so the file was skipped. Only a name on both sides of the
// "@" is a UPN; "alice@" beside a domain is left to be skipped as before,
// rather than lose the domain it needs.
func dropUPNDomain(user, domain string) (string, string) {
	name, suffix, ok := strings.Cut(user, "@")
	if domain != "" && ok && name != "" && suffix != "" && !strings.Contains(user, `\`) {
		return user, ""
	}
	return user, domain
}

// splitAccount is the user and domain a file names. DOMAIN\user is split,
// and a domain key set beside it wins over the one in the user, as the
// Windows client reads the pair.
func splitAccount(user, domain string) (string, string) {
	user = strings.TrimSpace(user)
	domain = strings.TrimSpace(domain)
	if dom, bare, ok := splitDomainUser(user); ok {
		user = bare
		if domain == "" {
			domain = dom
		}
	}
	return dropUPNDomain(user, domain)
}

func splitDomainUser(user string) (domain, bare string, ok bool) {
	if i := strings.IndexByte(user, '\\'); i > 0 && i < len(user)-1 {
		return user[:i], user[i+1:], true
	}
	return "", user, false
}

// shareSet collects the shares an import keeps, by the rules both formats
// share, and the ones it refuses with the reason, for the summary. A path
// must be absolute or ~/…, or it is refused; an empty one names nothing and
// is passed over. A folder config.ShareRefusal refuses is refused too, such
// as one holding the whole home folder, or with a link in it that leads
// there: a file sent to the user could otherwise hand a server every file
// they have, and Wicket offers home only as share_home, which an import does
// not turn on. Save and connect ask it again, so a folder that changes
// after the import is caught there. Whether the folder exists is left to
// the time it is used. A repeat of a share already kept or refused goes
// without a note.
type shareSet struct {
	list    []config.Share
	refused []config.DroppedShare
	seen    map[string]bool
	// reasons is shareRefusal's answer for each cleaned path asked so far,
	// so a file that lists one large folder many times has it read once.
	reasons map[string]string
}

func (s *shareSet) add(name, path string) {
	path = strings.TrimSpace(path)
	name = strings.TrimSpace(name)
	if path == "" {
		return
	}
	if reason := s.refusal(path); reason != "" {
		s.refuse(path, reason)
		return
	}
	// Cleaned, so /srv/data/ is /srv/data, but not folded: /srv/Data and
	// /srv/data are two folders, and the plan reports the drive name they
	// then share.
	if s.first(filepath.Clean(path) + "\x00" + name) {
		s.list = append(s.list, config.Share{Path: path, Name: name})
	}
}

// refusal is shareRefusal(path), with what config.ShareRefusal finds on
// disk asked once per cleaned path. The path's own spelling is checked each
// time, since /srv/a,/.. cleans to /srv but /srv may be shared.
func (s *shareSet) refusal(path string) string {
	if reason := shareSpelling(path); reason != "" {
		return reason
	}
	key := filepath.Clean(path)
	if reason, ok := s.reasons[key]; ok {
		return reason
	}
	if s.reasons == nil {
		s.reasons = map[string]string{}
	}
	s.reasons[key] = config.ShareRefusal(path)
	return s.reasons[key]
}

// refuse notes an entry left out, once per path, since the summary names
// only the path.
func (s *shareSet) refuse(path, reason string) {
	// No kept share's key starts with NUL, so the two never meet.
	if s.first("\x00" + filepath.Clean(path)) {
		s.refused = append(s.refused, config.DroppedShare{Path: path, Reason: reason})
	}
}

// first reports whether key is new to the set, and marks it seen.
func (s *shareSet) first(key string) bool {
	if s.seen[key] {
		return false
	}
	if s.seen == nil {
		s.seen = map[string]bool{}
	}
	s.seen[key] = true
	return true
}

// Reasons a share is refused, in the summary's "share … dropped: …" line.
const (
	refusedNotPath  = "path must be absolute or ~/…"
	refusedComma    = "path must not contain ','"
	refusedAllDrive = "only folders are shared, not all drives"
	refusedHome     = config.RefusedHome
	refusedProc     = config.RefusedProc
	refusedNoHome   = config.RefusedNoHome
)

// shareRefusal is why path cannot be imported as a share, or "".
func shareRefusal(path string) string {
	if reason := shareSpelling(path); reason != "" {
		return reason
	}
	return config.ShareRefusal(path)
}

// shareSpelling is why path, as written, cannot be imported as a share, or
// "", without looking at the file system.
func shareSpelling(path string) string {
	switch {
	case !isSharePath(path):
		return refusedNotPath
	case strings.ContainsRune(path, ','):
		return refusedComma
	}
	return ""
}

func isSharePath(path string) bool {
	return strings.HasPrefix(path, "/") || path == "~" || strings.HasPrefix(path, "~/")
}

// remminaShares maps Remmina's sharefolder (one path) and drive
// (name,path;name,path or a bare path) into wicket shares, and the entries
// it refuses.
func remminaShares(sharefolder, drive string) ([]config.Share, []config.DroppedShare) {
	var shares shareSet
	shares.add("", sharefolder)
	for part := range strings.SplitSeq(drive, ";") {
		part = strings.TrimSpace(part)
		// FreeRDP / Remmina: name,path — or a bare path starting with /.
		if isSharePath(part) {
			shares.add("", part)
			continue
		}
		name, path, ok := strings.Cut(part, ",")
		if !ok || !isSharePath(strings.TrimSpace(path)) {
			// Neither name,path nor a folder: refused whole, so a relative
			// my,dir is named as written, not as "dir".
			name, path = "", part
		}
		shares.add(name, path)
	}
	return shares.list, shares.refused
}
