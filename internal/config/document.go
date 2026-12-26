package config

import (
	"bytes"
	"errors"
	"fmt"
	"maps"
	"math"
	"slices"
	"strings"
	"time"

	"github.com/BurntSushi/toml"
)

const (
	keyGeneral  = "general"
	keyProfiles = "profiles"
	keyShares   = "shares"
	keyMonitors = "monitors"
)

var secretKeyNames = map[string]struct{}{
	"password": {},
	"pass":     {},
	"secret":   {},
	"passwd":   {},
	// Not a key Wicket has, but one a hand might add beside gateway.
	"gateway_password": {},
}

type document struct {
	general  map[string]any
	profiles []map[string]any
	extras   map[string]any
	warnings []string

	// src is the file as read, which a save patches rather than replaces.
	src []byte
	// origProfiles are the profiles as read, and origIdx says which of
	// them each entry of profiles started as, or -1 for one added since.
	// Together they tell the patch what a save changed.
	origProfiles []map[string]any
	origIdx      []int

	// lostComments is set by a patch that could not keep a comment inside a
	// list it changed, other than one beside a removed share.
	lostComments bool
}

func parseDocument(data []byte) (*document, error) {
	raw := map[string]any{}
	if len(bytes.TrimSpace(data)) > 0 {
		if _, err := toml.Decode(string(data), &raw); err != nil {
			return nil, fmt.Errorf("invalid TOML: %w", err)
		}
	}
	d := &document{
		general: map[string]any{},
		extras:  map[string]any{},
	}
	if g, ok := raw[keyGeneral]; ok {
		m, err := asTable(g, keyGeneral)
		if err != nil {
			return nil, err
		}
		d.general = m
		delete(raw, keyGeneral)
	}
	if p, ok := raw[keyProfiles]; ok {
		tables, err := asTableArray(p, keyProfiles)
		if err != nil {
			return nil, err
		}
		d.profiles = tables
		delete(raw, keyProfiles)
	}
	d.extras = raw
	d.stripSecrets()
	d.src = data
	d.origProfiles = slices.Clone(d.profiles)
	d.origIdx = make([]int, len(d.profiles))
	for i := range d.origIdx {
		d.origIdx[i] = i
	}
	return d, nil
}

// setProfile replaces the profile at idx.
func (d *document) setProfile(idx int, table map[string]any) { d.profiles[idx] = table }

// addProfile appends a profile.
func (d *document) addProfile(table map[string]any) {
	d.profiles = append(d.profiles, table)
	d.origIdx = append(d.origIdx, -1)
}

// removeProfile deletes the profile at idx.
func (d *document) removeProfile(idx int) {
	d.profiles = slices.Delete(d.profiles, idx, idx+1)
	d.origIdx = slices.Delete(d.origIdx, idx, idx+1)
}

func (d *document) stripSecrets() {
	d.general = stripSecretKeys(d.general, keyGeneral, &d.warnings)
	for i, p := range d.profiles {
		d.profiles[i] = stripSecretKeys(p, fmt.Sprintf("profiles[%d]", i), &d.warnings)
	}
	d.extras = stripSecretKeys(d.extras, "", &d.warnings)
}

func stripSecretKeys(v any, prefix string, warnings *[]string) map[string]any {
	m, ok := v.(map[string]any)
	if !ok || m == nil {
		return map[string]any{}
	}
	out := make(map[string]any, len(m))
	for k, val := range m {
		path := k
		if prefix != "" {
			path = prefix + "." + k
		}
		if _, secret := secretKeyNames[strings.ToLower(k)]; secret {
			*warnings = append(*warnings, "stripped key "+path)
			continue
		}
		out[k] = stripSecretValue(val, path, warnings)
	}
	return out
}

func stripSecretValue(v any, prefix string, warnings *[]string) any {
	switch t := v.(type) {
	case map[string]any:
		return stripSecretKeys(t, prefix, warnings)
	case []map[string]any:
		out := make([]map[string]any, len(t))
		for i, m := range t {
			out[i] = stripSecretKeys(m, fmt.Sprintf("%s[%d]", prefix, i), warnings)
		}
		return out
	case []any:
		out := make([]any, len(t))
		for i, item := range t {
			p := fmt.Sprintf("%s[%d]", prefix, i)
			if m, ok := item.(map[string]any); ok {
				out[i] = stripSecretKeys(m, p, warnings)
			} else {
				out[i] = stripSecretValue(item, p, warnings)
			}
		}
		return out
	default:
		return v
	}
}

func (d *document) typedProfiles() ([]Profile, error) {
	out := make([]Profile, 0, len(d.profiles))
	seen := map[string]int{}
	for i, table := range d.profiles {
		p, err := profileFromTable(table)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", fmtIndex(i), err)
		}
		if prev, ok := seen[p.Name]; ok {
			return nil, fmt.Errorf("duplicate profile name %q (profiles[%d] and profiles[%d])", p.Name, prev, i)
		}
		seen[p.Name] = i
		out = append(out, p)
	}
	return out, nil
}

func profileFromTable(m map[string]any) (Profile, error) {
	p := DefaultProfile()
	if err := assignString(m, "id", &p.ID, true); err != nil {
		return Profile{}, err
	}
	if err := assignString(m, "name", &p.Name, false); err != nil {
		return Profile{}, err
	}
	if err := assignString(m, "host", &p.Host, true); err != nil {
		return Profile{}, err
	}
	if err := assignString(m, "user", &p.User, true); err != nil {
		return Profile{}, err
	}
	if err := assignString(m, "domain", &p.Domain, true); err != nil {
		return Profile{}, err
	}
	if _, ok := m["client"]; ok {
		if err := assignString(m, "client", &p.Client, false); err != nil {
			return Profile{}, err
		}
		if p.Client == "" {
			p.Client = DefaultClient
		}
	}
	if err := assignString(m, "size", &p.Size, true); err != nil {
		return Profile{}, err
	}
	if err := assignBool(m, "fullscreen", &p.Fullscreen); err != nil {
		return Profile{}, err
	}
	if err := assignBool(m, "dynamic_resolution", &p.DynamicResolution); err != nil {
		return Profile{}, err
	}
	if err := assignInt(m, "scale", &p.Scale); err != nil {
		return Profile{}, err
	}
	if err := assignBool(m, "multimon", &p.Multimon); err != nil {
		return Profile{}, err
	}
	if err := assignMonitors(m, &p.Monitors); err != nil {
		return Profile{}, err
	}
	if err := assignBool(m, "clipboard", &p.Clipboard); err != nil {
		return Profile{}, err
	}
	if err := assignBool(m, "share_home", &p.ShareHome); err != nil {
		return Profile{}, err
	}
	if err := assignPrinter(m, &p.Printer); err != nil {
		return Profile{}, err
	}
	if err := assignSound(m, &p.Sound); err != nil {
		return Profile{}, err
	}
	if err := assignBool(m, "microphone", &p.Microphone); err != nil {
		return Profile{}, err
	}
	if err := assignString(m, keyGateway, &p.Gateway, true); err != nil {
		return Profile{}, err
	}
	if err := assignBool(m, "gateway_direct_first", &p.GatewayDirectFirst); err != nil {
		return Profile{}, err
	}
	if err := assignBool(m, "admin", &p.Admin); err != nil {
		return Profile{}, err
	}
	if err := assignShares(m, &p); err != nil {
		return Profile{}, err
	}
	// A list of monitors is of no use without multimon, and that is full
	// screen, so a hand-edited one without the others loads with them, and
	// the form shows what will run.
	if p.SpansMonitors() {
		p.Multimon, p.Fullscreen = true, true
	}
	if err := ValidateProfile(p); err != nil {
		return Profile{}, err
	}
	return p, nil
}

func assignShares(m map[string]any, p *Profile) error {
	v, ok := m["shares"]
	if !ok {
		return nil
	}
	items, err := shareTables(v)
	if err != nil {
		return err
	}
	out := make([]Share, 0, len(items))
	for i, item := range items {
		s, err := shareFromTable(item)
		if err != nil {
			return shareFieldErr(i, err)
		}
		out = append(out, s)
	}
	p.Shares = out
	return nil
}

func shareFromTable(m map[string]any) (Share, error) {
	var s Share
	if err := assignString(m, "path", &s.Path, true); err != nil {
		return Share{}, err
	}
	if err := assignString(m, "name", &s.Name, true); err != nil {
		return Share{}, err
	}
	return s, nil
}

func shareFieldErr(i int, err error) error {
	if fe, ok := errors.AsType[*FieldError](err); ok {
		return &FieldError{Field: "shares", Msg: fmt.Sprintf("entry %d: %s %s", i+1, fe.Field, fe.Msg)}
	}
	return &FieldError{Field: "shares", Msg: fmt.Sprintf("entry %d: %v", i+1, err)}
}

func shareTables(v any) ([]map[string]any, error) {
	switch t := v.(type) {
	case []map[string]any:
		return t, nil
	case []any:
		out := make([]map[string]any, 0, len(t))
		for i, item := range t {
			m, ok := item.(map[string]any)
			if !ok {
				return nil, &FieldError{Field: "shares", Msg: fmt.Sprintf("entry %d: must be a table", i+1)}
			}
			out = append(out, m)
		}
		return out, nil
	default:
		return nil, &FieldError{Field: "shares", Msg: "must be an array of tables"}
	}
}

// sharesToTOML is shares as a profile's shares value. old is the value it
// replaces, or nil: a share that was in it keeps any keys Wicket does not
// know. One whose path was edited is another folder, and starts afresh.
func sharesToTOML(shares []Share, old any) []map[string]any {
	was, err := shareTables(old)
	if err != nil {
		was = nil // not a list of shares, so it has no entry to keep
	}
	out := make([]map[string]any, 0, len(shares))
	for _, s := range shares {
		out = append(out, shareToTOML(s, shares, was))
	}
	return out
}

// shareToTOML is s, one of shares, as a table: the entry of was it came from
// as it stands, that entry with a new name, or a new table.
func shareToTOML(s Share, shares []Share, was []map[string]any) map[string]any {
	var samePath []map[string]any
	for _, m := range was {
		o, err := shareFromTable(m)
		if err != nil {
			continue
		}
		if o == s {
			return m
		}
		if o.Path == s.Path {
			samePath = append(samePath, m)
		}
	}
	m := map[string]any{"path": s.Path}
	// The path says which entry was renamed, unless a folder is shared
	// under more than one name.
	n := 0
	for _, o := range shares {
		if o.Path == s.Path {
			n++
		}
	}
	if n == 1 && len(samePath) == 1 {
		m = cloneMap(samePath[0])
	}
	if s.Name != "" {
		m["name"] = s.Name
	} else {
		delete(m, "name")
	}
	return m
}

func assignString(m map[string]any, key string, dst *string, trim bool) error {
	v, ok := m[key]
	if !ok {
		return nil
	}
	s, ok := v.(string)
	if !ok {
		return &FieldError{Field: key, Msg: "must be a string"}
	}
	if trim {
		s = strings.TrimSpace(s)
	}
	*dst = s
	return nil
}

func assignBool(m map[string]any, key string, dst *bool) error {
	v, ok := m[key]
	if !ok {
		return nil
	}
	b, ok := v.(bool)
	if !ok {
		return &FieldError{Field: key, Msg: "must be a boolean"}
	}
	*dst = b
	return nil
}

func assignInt(m map[string]any, key string, dst *int) error {
	v, ok := m[key]
	if !ok {
		return nil
	}
	switch n := v.(type) {
	case int:
		*dst = n
	case int64:
		*dst = int(n)
	case uint64:
		if n > math.MaxInt {
			return &FieldError{Field: key, Msg: "is out of range"}
		}
		*dst = int(n)
	default:
		return &FieldError{Field: key, Msg: "must be an integer"}
	}
	return nil
}

func applyProfile(table map[string]any, p Profile) map[string]any {
	out := cloneMap(table)
	// id is the keyring identity; always persist when set so a rename cannot
	// leave the secret keyed by a display name that a later copy reuses.
	if p.ID != "" {
		out["id"] = p.ID
	} else {
		delete(out, "id")
	}
	out["name"] = p.Name
	out["host"] = p.Host
	out["user"] = p.User
	// Optional keys left empty are left out, rather than written as
	// `size = ""`: an empty value means the same as no key, and a hand-edited
	// file reads better without them. One already written that way stays, as
	// it may have a comment. Unknown keys are still kept.
	for key, v := range map[string]string{"domain": p.Domain, "size": p.Size, keyGateway: p.Gateway} {
		if v == "" && table[key] != any("") {
			delete(out, key)
		} else {
			out[key] = v
		}
	}
	// A new profile spells these out, so a hand-editor finds them. An
	// existing one that leaves one out, at its default, keeps leaving it out:
	// a save should not grow a hand-written profile by lines that change
	// nothing.
	adding := len(table) == 0
	for _, kv := range []struct {
		key      string
		val, def any
	}{
		{"client", p.Client, DefaultClient},
		{"fullscreen", p.Fullscreen, DefaultFullscreen},
		{"dynamic_resolution", p.DynamicResolution, DefaultDynamicResolution},
		{"scale", int64(p.Scale), int64(DefaultScale)},
	} {
		if _, had := out[kv.key]; had || adding || kv.val != kv.def {
			out[kv.key] = kv.val
		}
	}
	// Settings added after v0.1 are written only when they differ from
	// their default, so saving a profile that never touched them leaves the
	// file as it was. A default someone wrote out stays for the same reason.
	for key, v := range map[string]struct{ val, def bool }{
		"multimon":   {p.Multimon, false},
		"clipboard":  {p.Clipboard, DefaultClipboard},
		"share_home": {p.ShareHome, false},
		"microphone": {p.Microphone, false},
		"admin":      {p.Admin, false},

		"gateway_direct_first": {p.GatewayDirectFirst, false},
	} {
		if v.val == v.def && table[key] != any(v.def) {
			delete(out, key)
		} else {
			out[key] = v.val
		}
	}
	if len(p.Monitors) > 0 {
		out[keyMonitors] = []int(p.Monitors)
	} else if was, ok := decodedList(table[keyMonitors]).([]any); !ok || len(was) > 0 {
		// An empty list someone wrote stays, as it does for shares.
		delete(out, keyMonitors)
	}
	if v := p.Printer.tomlValue(); v != nil {
		out["printer"] = v
	} else {
		delete(out, "printer")
	}
	if p.Sound != SoundOff {
		out["sound"] = string(p.Sound)
	} else {
		delete(out, "sound")
	}
	// shares follows the same rule: omit when empty so an untouched
	// profile does not grow a key. An empty list someone wrote stays, as it
	// may hold comments.
	if len(p.Shares) > 0 {
		out[keyShares] = sharesToTOML(p.Shares, table[keyShares])
	} else if was, err := shareTables(table[keyShares]); err != nil || len(was) > 0 {
		delete(out, keyShares)
	}
	return out
}

func (d *document) encode() ([]byte, error) {
	out := map[string]any{}
	for k, v := range d.extras {
		out[k] = fixLocalTimes(v)
	}
	if d.general == nil {
		out[keyGeneral] = map[string]any{}
	} else {
		out[keyGeneral] = fixLocalTimes(d.general)
	}
	if len(d.profiles) > 0 {
		out[keyProfiles] = fixLocalTimes(d.profiles)
	}
	var buf bytes.Buffer
	enc := toml.NewEncoder(&buf)
	if err := enc.Encode(out); err != nil {
		return nil, err
	}
	b := buf.Bytes()
	if !bytes.Contains(b, []byte("["+keyGeneral+"]")) && !bytes.Contains(b, []byte("["+keyGeneral+".")) {
		// The encoder normally emits [general] even when it is empty. Should
		// that ever change, append the header rather than prepend it: a table
		// header at the top would swallow every bare key the encoder wrote
		// before the first table, which is where the preserved extras live.
		if len(b) > 0 && !bytes.HasSuffix(b, []byte("\n")) {
			b = append(b, '\n')
		}
		b = append(b, []byte("["+keyGeneral+"]\n")...)
	}
	return b, nil
}

// localTOML is a decoded TOML local date, time, or datetime. BurntSushi's
// encoder runs these through time.UTC, which shifts the wall clock by the
// zone offset baked into date-local / time-local / datetime-local (see
// BurntSushi/toml internal.LocalDate). MarshalTOML keeps the wall clock.
type localTOML time.Time

func (t localTOML) MarshalTOML() ([]byte, error) {
	tt := time.Time(t)
	var s string
	switch tt.Location().String() {
	case "date-local":
		s = tt.Format("2006-01-02")
	case "time-local":
		s = tt.Format("15:04:05.999999999")
	case "datetime-local":
		s = tt.Format("2006-01-02T15:04:05.999999999")
	default:
		s = tt.Format(time.RFC3339Nano)
	}
	return []byte(s), nil
}

// fixLocalTimes wraps decoded local date/time values so encode does not
// shift them. Values with an explicit offset are left alone.
func fixLocalTimes(v any) any {
	switch t := v.(type) {
	case time.Time:
		switch t.Location().String() {
		case "date-local", "time-local", "datetime-local":
			return localTOML(t)
		}
		return t
	case map[string]any:
		out := make(map[string]any, len(t))
		for k, item := range t {
			out[k] = fixLocalTimes(item)
		}
		return out
	case []map[string]any:
		out := make([]map[string]any, len(t))
		for i, m := range t {
			out[i] = fixLocalTimes(m).(map[string]any)
		}
		return out
	case []any:
		out := make([]any, len(t))
		for i, item := range t {
			out[i] = fixLocalTimes(item)
		}
		return out
	default:
		return v
	}
}

func cloneMap(m map[string]any) map[string]any {
	if m == nil {
		return map[string]any{}
	}
	out := make(map[string]any, len(m))
	maps.Copy(out, m)
	return out
}

func asTable(v any, name string) (map[string]any, error) {
	if v == nil {
		return map[string]any{}, nil
	}
	m, ok := v.(map[string]any)
	if !ok {
		return nil, fmt.Errorf("%s must be a table", name)
	}
	return m, nil
}

func asTableArray(v any, name string) ([]map[string]any, error) {
	switch t := v.(type) {
	case nil:
		return nil, nil
	case []map[string]any:
		return t, nil
	case []any:
		out := make([]map[string]any, 0, len(t))
		for i, item := range t {
			m, ok := item.(map[string]any)
			if !ok {
				return nil, fmt.Errorf("%s[%d] must be a table", name, i)
			}
			out = append(out, m)
		}
		return out, nil
	default:
		return nil, fmt.Errorf("%s must be an array of tables", name)
	}
}
