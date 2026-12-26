package config

import (
	"bytes"
	"fmt"
	"maps"
	"math"
	"reflect"
	"slices"
	"sort"
	"strings"
	"time"
	"unicode"

	"github.com/BurntSushi/toml"
)

// profileKeyOrder is the order Wicket writes a profile's keys in when it
// adds them. Keys a profile already has stay where they are.
var profileKeyOrder = []string{
	"id", "name", "host", "user", "domain", "client", "size",
	"fullscreen", "dynamic_resolution", "scale",
	"multimon", "monitors", "clipboard", "share_home", "printer", "sound", "microphone", "gateway", "gateway_direct_first", "admin", "shares",
}

// render is the file a save writes. Where it can, it is the file as read
// with only the changed values, keys and profiles edited, so comments and
// formatting a hand-editor left survive the save. patched reports whether
// that worked; when it did not, the file is re-encoded in full, as every
// save once was.
//
// A patch is only used when it reads back as exactly the document being
// saved. The scanner and the splicing are then free to be wrong about a file
// they do not follow: the cost is the old behaviour, never a config that
// says something the user did not save.
//
// d.lostComments is then whether the patch lost a comment all the same.
func (d *document) render() (data []byte, patched bool, err error) {
	if p, err := d.safePatch(); err == nil && d.matches(p) {
		return p, true, nil
	}
	d.lostComments = false
	full, err := d.encode()
	if err != nil {
		return nil, false, err
	}
	return full, false, nil
}

// safePatch is patch, with a panic in the hand-written scanner turned into
// the full rewrite rather than a failed save.
func (d *document) safePatch() (out []byte, err error) {
	defer func() {
		if recover() != nil {
			out, err = nil, errLayout
		}
	}()
	return d.patch()
}

// matches reports whether data reads back as d: the same tables and values,
// and no secret key left for the load to strip. It compares with d itself
// rather than with d.encode(), since the encoder is not lossless: it writes
// a local date or time shifted by the machine's zone.
func (d *document) matches(data []byte) bool {
	got, err := parseDocument(data)
	if err != nil || len(got.warnings) > 0 || len(got.profiles) != len(d.profiles) {
		return false
	}
	if !sameValue(got.general, d.general) || !sameValue(got.extras, d.extras) {
		return false
	}
	for i := range d.profiles {
		if !sameValue(got.profiles[i], d.profiles[i]) {
			return false
		}
	}
	return true
}

// sameValue is reflect.DeepEqual for decoded TOML, except that NaN equals
// NaN, as nan in a file is the same value each time it is read, and times
// compare by instant and zone name rather than by *time.Location. A list
// Wicket set is the same value as the []any the decoder makes of it.
func sameValue(a, b any) bool {
	a, b = decodedList(a), decodedList(b)
	switch x := a.(type) {
	case map[string]any:
		y, ok := b.(map[string]any)
		if !ok || len(x) != len(y) {
			return false
		}
		for k, v := range x {
			w, ok := y[k]
			if !ok || !sameValue(v, w) {
				return false
			}
		}
		return true
	case []any:
		y, ok := b.([]any)
		if !ok || len(x) != len(y) {
			return false
		}
		for i := range x {
			if !sameValue(x[i], y[i]) {
				return false
			}
		}
		return true
	case float64:
		y, ok := b.(float64)
		return ok && (x == y || math.IsNaN(x) && math.IsNaN(y))
	case time.Time:
		y, ok := b.(time.Time)
		return ok && x.Equal(y) && x.Location().String() == y.Location().String()
	}
	return reflect.DeepEqual(a, b)
}

// decodedList is v as the decoder returns an inline array, []any with int64
// for integers, when v is one of the other types a list comes in: the []int
// and []map[string]any Wicket sets, the latter also being what [[x]] tables
// decode as. Any other value is returned as it is.
func decodedList(v any) any {
	switch x := v.(type) {
	case []int:
		out := make([]any, len(x))
		for i, n := range x {
			out[i] = int64(n)
		}
		return out
	case []map[string]any:
		out := make([]any, len(x))
		for i, m := range x {
			out[i] = m
		}
		return out
	}
	return v
}

// edit replaces src[start:end] with text; start == end inserts.
type edit struct {
	start, end int
	text       string
}

// patch applies the document's changes to the bytes it was read from.
func (d *document) patch() ([]byte, error) {
	d.lostComments = false
	stmts, err := scanStatements(d.src)
	if err != nil {
		return nil, err
	}
	// New lines follow how the first statement ends, not any \r\n: one
	// inside a multi-line string says nothing about the file's lines.
	nl := "\n"
	if len(stmts) > 0 && bytes.HasSuffix(d.src[:stmts[0].end], []byte("\r\n")) {
		nl = "\r\n"
	}

	// Profiles written any other way than as [[profiles]] tables, such as
	// profiles = [{...}] at the top of the file, are left to the full
	// rewrite.
	var heads []int
	root := true
	for i, st := range stmts {
		switch {
		case st.kind == stmtArrayTable && slices.Equal(st.path, []string{keyProfiles}):
			heads = append(heads, i)
		case st.kind == stmtTable && slices.Equal(st.path, []string{keyProfiles}),
			root && st.kind == stmtKeyValue && st.path[0] == keyProfiles:
			return nil, errLayout
		}
		if st.kind == stmtTable || st.kind == stmtArrayTable {
			root = false
		}
	}
	if len(heads) != len(d.origProfiles) {
		return nil, errLayout
	}

	var edits []edit
	gone := make([]bool, len(stmts))
	kept := map[int]bool{}
	for _, j := range d.origIdx {
		if j >= 0 {
			kept[j] = true
		}
	}
	for j, h := range heads {
		if kept[j] {
			continue
		}
		next := len(stmts)
		if j+1 < len(heads) {
			next = heads[j+1]
		}
		if strayProfileTables(stmts, h, next) {
			return nil, errLayout
		}
		first, last, start, end := deleteSpan(stmts, h, len(d.src))
		for i := first; i < last; i++ {
			gone[i] = true
		}
		edits = append(edits, edit{start: start, end: end})
	}

	// Secret keys go wherever they are, with their line and any comment on
	// it, as the decoder side already dropped them from the maps. A table
	// named like one is beyond a line-by-line patch.
	for i, st := range stmts {
		if (st.kind == stmtTable || st.kind == stmtArrayTable) && secretPath(st.path) {
			return nil, errLayout
		}
		if !gone[i] && st.kind == stmtKeyValue && secretPath(st.path) {
			gone[i] = true
			edits = append(edits, edit{start: st.start, end: st.end})
		}
	}

	for k, j := range d.origIdx {
		if j < 0 {
			continue
		}
		es, lost, err := patchProfile(d.src, stmts, heads[j], d.origProfiles[j], d.profiles[k], nl)
		if err != nil {
			return nil, err
		}
		d.lostComments = d.lostComments || lost
		edits = append(edits, es...)
	}

	// A new profile goes after the last one, so the profiles stay together
	// ahead of anything that follows them, or at the end of a file that has
	// none.
	at, after := len(d.src), ""
	if len(heads) > 0 && !strayProfileTables(stmts, heads[len(heads)-1], len(stmts)) {
		h := heads[len(heads)-1]
		l := lastContent(stmts, h, blockEnd(stmts, h))
		// Comments right under the last profile's last line, with no blank
		// line between, stay with it.
		for l+1 < len(stmts) && stmts[l+1].kind == stmtTrivia && stmts[l+1].comment {
			l++
		}
		at = stmts[l].end
		if l+1 < len(stmts) && (stmts[l+1].kind != stmtTrivia || stmts[l+1].comment) {
			after = nl
		}
	}
	before := separate(d.src[:at], nl)
	for k, j := range d.origIdx {
		if j >= 0 {
			continue
		}
		block, err := newProfileBlock(d.profiles[k], nl)
		if err != nil {
			return nil, err
		}
		edits = append(edits, edit{start: at, end: at, text: before + block + after})
	}
	return applyEdits(d.src, edits)
}

// ownSection returns the statements that belong to the table whose header is
// stmts[h]: those up to the next header of any kind.
func ownSection(stmts []stmt, h int) (from, to int) {
	to = h + 1
	for to < len(stmts) && stmts[to].kind != stmtTable && stmts[to].kind != stmtArrayTable {
		to++
	}
	return h + 1, to
}

// deleteSpan is the part of the file a deleted profile takes with it: the
// comment lines directly above its header, when a blank line sets them off
// from what comes before, the profile and its own subtables
// ([profiles.x]) to its last line, and the blank lines after that. Comments
// after its last line stay, since they may be about whatever comes next: a
// section divider, or notes on a table further down. So do comments at the
// top of the file, which are about the file. At the end of the file it takes
// the blank lines before it instead, so the file does not end in them.
//
// Where a comment belongs is a guess, so each guess errs towards keeping it.
func deleteSpan(stmts []stmt, h, size int) (first, last, start, end int) {
	isComment := func(i int) bool { return stmts[i].kind == stmtTrivia && stmts[i].comment }
	isBlank := func(i int) bool { return stmts[i].kind == stmtTrivia && !stmts[i].comment }
	first = h
	for first > 0 && isComment(first-1) {
		first--
	}
	// Comments at the top of the file are about the file, and ones with no
	// blank line above them may as well be about what is above.
	if first == 0 || !isBlank(first-1) {
		first = h
	}
	last = lastContent(stmts, h, blockEnd(stmts, h)) + 1
	for last < len(stmts) && isBlank(last) {
		last++
	}
	if last < len(stmts) {
		return first, last, stmts[first].start, stmts[last].start
	}
	for first > 0 && isBlank(first-1) {
		first--
	}
	return first, last, stmts[first].start, size
}

// lastContent is the last statement in stmts[h:end] that is not a blank line
// or a comment.
func lastContent(stmts []stmt, h, end int) int {
	l := h
	for i := h; i < end; i++ {
		if stmts[i].kind != stmtTrivia {
			l = i
		}
	}
	return l
}

// strayProfileTables reports whether a [profiles.x] table comes after the
// block of the profile whose header is stmts[h], past some other table but
// before stmts[next], the next profile. It still belongs to that profile: it
// would outlive the profile's deletion as a table of its own, and would
// belong to a new profile put in between.
func strayProfileTables(stmts []stmt, h, next int) bool {
	for _, st := range stmts[blockEnd(stmts, h):next] {
		if (st.kind == stmtTable || st.kind == stmtArrayTable) && len(st.path) > 1 && st.path[0] == keyProfiles {
			return true
		}
	}
	return false
}

// blockEnd is the statement after the profile whose header is stmts[h] and
// its subtables.
func blockEnd(stmts []stmt, h int) int {
	i := h + 1
	for i < len(stmts) {
		st := stmts[i]
		if (st.kind == stmtArrayTable || st.kind == stmtTable) && (len(st.path) < 2 || st.path[0] != keyProfiles) {
			break
		}
		i++
	}
	return i
}

// patchProfile edits the profile whose header is stmts[h] from old to now:
// a changed value is replaced where it stands, a removed key loses its line,
// and a new key goes after the profile's last key. lost reports whether that
// lost a comment inside a list, other than one beside a removed share.
func patchProfile(src []byte, stmts []stmt, h int, old, now map[string]any, nl string) (edits []edit, lost bool, err error) {
	from, to := ownSection(stmts, h)
	find := func(key string) (int, bool) {
		for i := from; i < to; i++ {
			if st := stmts[i]; st.kind == stmtKeyValue && len(st.path) == 1 && st.path[0] == key {
				return i, true
			}
		}
		return 0, false
	}

	keys := map[string]bool{}
	for k := range old {
		keys[k] = true
	}
	for k := range now {
		keys[k] = true
	}
	var added []string
	for k := range keys {
		ov, inOld := old[k]
		nv, inNow := now[k]
		if inOld && inNow && sameValue(ov, nv) {
			continue
		}
		if !inOld {
			added = append(added, k)
			continue
		}
		// A key set some other way, by a dotted key or a subtable, is
		// beyond a patch.
		i, ok := find(k)
		if !ok {
			return nil, false, errLayout
		}
		value := src[stmts[i].valStart:stmts[i].valEnd]
		if !inNow {
			if k == keyShares && losesComments(value) || k == keyMonitors && hasComment(value) {
				lost = true
			}
			edits = append(edits, edit{start: stmts[i].start, end: stmts[i].end})
			continue
		}
		v, l, err := replaceValue(value, k, ov, nv, nl)
		if err != nil {
			return nil, false, err
		}
		lost = lost || l
		edits = append(edits, edit{start: stmts[i].valStart, end: stmts[i].valEnd, text: v})
	}
	if len(added) == 0 {
		return edits, lost, nil
	}
	e, err := addKeys(src, stmts, h, old, now, added, nl)
	if err != nil {
		return nil, false, err
	}
	return append(edits, e), lost, nil
}

// addKeys puts the keys added to the profile whose header is stmts[h] after
// its last one.
func addKeys(src []byte, stmts []stmt, h int, old, now map[string]any, added []string, nl string) (edit, error) {
	// After the last key that stays: one whose line this save removes, a
	// secret or a cleared key, would leave the new keys adrift.
	from, to := ownSection(stmts, h)
	at, indent := stmts[h].end, ""
	for i := from; i < to; i++ {
		st := stmts[i]
		if st.kind != stmtKeyValue || secretPath(st.path) {
			continue
		}
		if _, inNow := now[st.path[0]]; !inNow && len(st.path) == 1 && old[st.path[0]] != nil {
			continue
		}
		at, indent = st.end, st.indent
	}
	// A last line without a newline gets one before the new keys follow.
	var b strings.Builder
	if at == len(src) && at > 0 && src[at-1] != '\n' {
		b.WriteString(nl)
	}
	for _, k := range orderKeys(added) {
		v, err := formatValue(now[k])
		if err != nil {
			return edit{}, err
		}
		b.WriteString(indent + k + " = " + v + nl)
	}
	return edit{start: at, end: at, text: b.String()}, nil
}

// replaceValue is what a save writes for a key that changes from old to now,
// in place of src. lost reports whether it loses a comment inside a list,
// other than one beside a removed share.
func replaceValue(src []byte, key string, old, now any, nl string) (text string, lost bool, err error) {
	if key == keyShares {
		if text, lost, err := patchShares(src, old, now, nl); err == nil && writtenAs([]byte(text), now) {
			return text, lost, nil
		}
	}
	// A list is written anew whole. For shares that is so that a patch that
	// went wrong costs no more than that.
	lost = (key == keyShares || key == keyMonitors) && hasComment(src)
	if lit, ok := literalString(src, now); ok {
		return lit, false, nil
	}
	text, err = formatValue(now)
	return text, lost, err
}

// newProfileBlock is a [[profiles]] table for a profile added by a save.
func newProfileBlock(table map[string]any, nl string) (string, error) {
	var b strings.Builder
	b.WriteString("[[" + keyProfiles + "]]" + nl)
	keys := make([]string, 0, len(table))
	for k := range table {
		keys = append(keys, k)
	}
	for _, k := range orderKeys(keys) {
		v, err := formatValue(table[k])
		if err != nil {
			return "", err
		}
		b.WriteString(k + " = " + v + nl)
	}
	return b.String(), nil
}

// orderKeys sorts keys into profileKeyOrder, with any others after them by
// name.
func orderKeys(keys []string) []string {
	rank := func(k string) int {
		if i := slices.Index(profileKeyOrder, k); i >= 0 {
			return i
		}
		return len(profileKeyOrder)
	}
	out := slices.Clone(keys)
	sort.Slice(out, func(a, b int) bool {
		ra, rb := rank(out[a]), rank(out[b])
		if ra != rb {
			return ra < rb
		}
		return out[a] < out[b]
	})
	return out
}

// formatValue writes v on one line as TOML, the way the encoder would, so a
// patch can replace a value in place. Wicket sets strings, booleans,
// integers, lists of integers, and the shares array of inline tables. A share
// kept from a hand-edited file may hold any other TOML value.
func formatValue(v any) (string, error) {
	switch x := decodedList(v).(type) {
	case string, bool, int64, int, float64, time.Time:
	case []any:
		items := make([]string, 0, len(x))
		for _, item := range x {
			s, err := formatValue(item)
			if err != nil {
				return "", err
			}
			items = append(items, s)
		}
		return "[" + strings.Join(items, ", ") + "]", nil
	case map[string]any:
		return formatInlineTable(x)
	default:
		return "", errLayout
	}
	var buf bytes.Buffer
	if err := toml.NewEncoder(&buf).Encode(map[string]any{"v": fixLocalTimes(v)}); err != nil {
		return "", err
	}
	out, ok := strings.CutPrefix(strings.TrimSuffix(buf.String(), "\n"), "v = ")
	if !ok || strings.Contains(out, "\n") {
		return "", fmt.Errorf("format %T: %w", v, errLayout)
	}
	return out, nil
}

// formatInlineTable writes a share, or a table inside one. A share's name and
// path come first, then any other keys, by name.
func formatInlineTable(table map[string]any) (string, error) {
	if len(table) == 0 {
		return "{}", nil
	}
	var first, rest []string
	for _, k := range slices.Sorted(maps.Keys(table)) {
		v, err := formatValue(table[k])
		if err != nil {
			return "", err
		}
		// A key kept from a hand-edited file may need quotes.
		field := toml.Key{k}.String() + " = " + v
		if k == "name" || k == "path" {
			first = append(first, field)
		} else {
			rest = append(rest, field)
		}
	}
	return "{ " + strings.Join(append(first, rest...), ", ") + " }", nil
}

// literalString writes v the way old, the value it replaces, was written
// when that was a one-line 'literal string' and v can be one too.
func literalString(old []byte, v any) (string, bool) {
	sv, ok := v.(string)
	if !ok || len(old) < 2 || old[0] != '\'' || bytes.HasPrefix(old, []byte("'''")) {
		return "", false
	}
	if strings.ContainsRune(sv, '\'') || strings.ContainsFunc(sv, unicode.IsControl) {
		return "", false
	}
	return "'" + sv + "'", true
}

// applyEdits splices edits into src. Edits must not overlap.
func applyEdits(src []byte, edits []edit) ([]byte, error) {
	sort.SliceStable(edits, func(a, b int) bool {
		if edits[a].start != edits[b].start {
			return edits[a].start < edits[b].start
		}
		return edits[a].end < edits[b].end
	})
	var out bytes.Buffer
	pos := 0
	for _, e := range edits {
		if e.start < pos {
			return nil, errLayout
		}
		out.Write(src[pos:e.start])
		out.WriteString(e.text)
		pos = e.end
	}
	out.Write(src[pos:])
	return out.Bytes(), nil
}

// separate is what goes between before and a table added after it: a
// newline to end an unfinished last line, and a blank line unless before is
// empty or already ends in one.
func separate(before []byte, nl string) string {
	if len(before) == 0 {
		return ""
	}
	s := ""
	if !bytes.HasSuffix(before, []byte("\n")) {
		s = nl
		before = append(slices.Clip(before), nl...)
	}
	if !bytes.HasSuffix(before, []byte(nl+nl)) {
		s += nl
	}
	return s
}

// secretPath reports whether a key or table path names a secret anywhere
// along it, as the load strips pass.x along with pass.
func secretPath(path []string) bool {
	for _, k := range path {
		if _, ok := secretKeyNames[strings.ToLower(k)]; ok {
			return true
		}
	}
	return false
}
