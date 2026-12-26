package config

import (
	"bytes"
	"slices"
	"strings"

	"github.com/BurntSushi/toml"
)

// arrayItem is one value of an array, as offsets into the array's text.
type arrayItem struct {
	start, end int
	// comma is where the comma after the value is, or -1.
	comma int
}

// span is a stretch of the array's text.
type span struct{ start, end int }

// arrayLayout is where the values and comments of an array are. Comments
// inside a value are not listed.
type arrayLayout struct {
	src      []byte // from the opening bracket to the closing one
	items    []arrayItem
	comments []span
}

// scanArray finds the values, commas and comments of the array src holds.
func scanArray(src []byte) (*arrayLayout, error) {
	if len(src) < 2 || src[0] != '[' {
		return nil, errLayout
	}
	a := &arrayLayout{src: src}
	s := &scanner{src: src, pos: 1}
	for s.pos < len(src) {
		switch src[s.pos] {
		case ' ', '\t', '\r', '\n':
			s.pos++
		case '#':
			start := s.pos
			s.skipComment()
			end := start + len(bytes.TrimRight(src[start:s.pos], " \t\r"))
			a.comments = append(a.comments, span{start, end})
		case ',':
			if n := len(a.items); n == 0 || a.items[n-1].comma >= 0 {
				return nil, errLayout
			}
			a.items[len(a.items)-1].comma = s.pos
			s.pos++
		case ']':
			if s.pos != len(src)-1 {
				return nil, errLayout
			}
			return a, nil
		default:
			start := s.pos
			if err := s.value(); err != nil {
				return nil, err
			}
			a.items = append(a.items, arrayItem{start: start, end: s.pos, comma: -1})
		}
	}
	return nil, errLayout
}

// lineStart is the start of the line pos is on.
func (a *arrayLayout) lineStart(pos int) int {
	return bytes.LastIndexByte(a.src[:pos], '\n') + 1
}

// lineEnd is the end of the line pos is on, before its newline.
func (a *arrayLayout) lineEnd(pos int) int {
	if i := bytes.IndexByte(a.src[pos:], '\n'); i >= 0 {
		return pos + i
	}
	return len(a.src)
}

// beside lists the values that end on the line of comment c, which is what
// the comment is taken to be about. A comment on a line of its own, or after
// the opening bracket, is about none of them.
func (a *arrayLayout) beside(c span) []int {
	var out []int
	from := a.lineStart(c.start)
	for i, it := range a.items {
		if it.end > from && it.end <= c.start {
			out = append(out, i)
		}
	}
	return out
}

// text is value i as written.
func (a *arrayLayout) text(i int) []byte { return a.src[a.items[i].start:a.items[i].end] }

// hasComment reports whether a value, or an array, has a comment in it.
func hasComment(value []byte) bool {
	s := &scanner{src: value}
	for s.pos < len(value) {
		switch value[s.pos] {
		case '"', '\'':
			if s.str() != nil {
				return true
			}
		case '#':
			return true
		default:
			s.pos++
		}
	}
	return false
}

// losesComments reports whether dropping the whole shares array src loses a
// comment that is not beside one of its shares.
func losesComments(src []byte) bool {
	a, err := scanArray(src)
	if err != nil {
		return hasComment(src)
	}
	for _, c := range a.comments {
		if len(a.beside(c)) == 0 {
			return true
		}
	}
	for i := range a.items {
		if hasComment(a.text(i)) {
			return true
		}
	}
	return false
}

// patchShares is src, a profile's shares array, edited to hold now in place
// of old. A share that did not change stays as written, on its line and with
// the comment beside it. One that did is written anew in the same place, and
// a new one goes after the share before it. A removed share takes the comment
// beside it along; every other comment stays. lost reports whether one could
// not: one inside the table of a share that went or changed, or one that may
// now be beside the wrong share.
func patchShares(src []byte, old, now any, nl string) (text string, lost bool, err error) {
	a, err := scanArray(src)
	if err != nil {
		return "", false, err
	}
	was, err := shareTables(old)
	if err != nil {
		return "", false, err
	}
	want, err := shareTables(now)
	if err != nil {
		return "", false, err
	}
	if len(a.items) != len(was) {
		return "", false, errLayout
	}
	// New lines end the way the array's own do, if it has any.
	if i := bytes.IndexByte(src, '\n'); i > 0 {
		nl = "\n"
		if src[i-1] == '\r' {
			nl = "\r\n"
		}
	}

	from, inPlace, guessed := shareSources(was, want)
	p := &arrayPatch{
		arrayLayout: a, nl: nl, stays: make([]bool, len(was)),
		drop: make([]bool, len(src)), insert: map[int]string{},
	}
	used := make([]bool, len(was))
	texts := make([]string, len(want))
	for j, m := range want {
		var l bool
		if texts[j], l, err = a.shareText(from[j], m); err != nil {
			return "", false, err
		}
		lost = lost || l
		if from[j] >= 0 {
			used[from[j]] = true
			p.stays[from[j]] = inPlace[j]
		}
	}
	for i := range was {
		lost = lost || !used[i] && hasComment(a.text(i))
	}
	for _, c := range a.comments {
		// Beside the wrong share, for all this can tell.
		lost = lost || slices.ContainsFunc(a.beside(c), func(i int) bool { return slices.Contains(guessed, i) })
	}
	p.edit(texts, p.dropComments(from, inPlace), from, inPlace)
	return p.apply(), lost, nil
}

// shareText is the text for share m, which came from value i, or is new when
// i is -1: as written if it did not change. lost reports whether writing it
// anew drops a comment inside it.
func (a *arrayLayout) shareText(i int, m map[string]any) (text string, lost bool, err error) {
	if i >= 0 && writtenAs(a.text(i), m) {
		return string(a.text(i)), false, nil
	}
	text, err = formatValue(m)
	return text, i >= 0 && hasComment(a.text(i)), err
}

// writtenAs reports whether text reads as v. For a share it does not when the
// share changed, nor when it holds a secret, which the load strips from v.
func writtenAs(text []byte, v any) bool {
	var got map[string]any
	if _, err := toml.Decode("v = "+string(text), &got); err != nil {
		return false
	}
	return sameValue(got["v"], v)
}

// shareSources says which of was each of want came from, or -1, and which of
// want can stay in the place of the share it came from: those are in the same
// order in both lists.
//
// The form does not say what was done to a share, so this goes by what it
// left. A folder that is still shared keeps its comment, also when the form
// got there by pointing another share at it. In order: the same share, then one with the same name or folder, and then one in
// the same place. The last cannot tell a share pointed at another folder from
// one removed and another added there. It takes it as the former, which keeps
// the comment. guessed lists the shares whose comments may be beside the wrong
// one for that: see doubtful.
func shareSources(was, want []map[string]any) (from []int, inPlace []bool, guessed []int) {
	from = alignShares(was, want)
	inPlace, used := make([]bool, len(want)), make([]bool, len(was))
	for j, i := range from {
		if i >= 0 {
			inPlace[j], used[i] = true, true
		}
	}
	findMoved(was, want, from, used)
	sure := make([]bool, len(was))
	for j, i := range from {
		if inPlace[j] {
			sure[i] = true
		}
	}
	prev := -1
	for j := range want {
		if from[j] < 0 {
			if i := freeBetween(used, prev, nextInPlace(from, inPlace, j, len(was))); i >= 0 {
				from[j], inPlace[j], used[i] = i, true, true
				guessed = append(guessed, i)
			}
		}
		if inPlace[j] {
			prev = from[j]
		}
	}
	return from, inPlace, doubtful(was, want, from, inPlace, used, sure, guessed)
}

// doubtful is the shares of was that may be what a changed share came from,
// when more than one may. Each case has a share that seems to have gone:
//   - it is next to one of guessed, those paired by their place, with none of
//     the sure ones between them;
//   - it has the name or folder of a changed share paired with another;
//   - a share seems new but is not at the end, where the form adds them. So it
//     was there before, and any that has gone may be the one.
func doubtful(was, want []map[string]any, from []int, inPlace, used, sure []bool, guessed []int) []int {
	var out []int
	inserted := false
	for j, i := range from {
		inserted = inserted || i < 0 && slices.Contains(inPlace[j:], true)
	}
	for k := range was {
		if used[k] {
			continue
		}
		if inserted {
			out = append(out, k)
		}
		for _, i := range guessed {
			if !slices.Contains(sure[min(i, k):max(i, k)], true) {
				out = append(out, i, k)
			}
		}
		for j, i := range from {
			if i >= 0 && alikeShares(was[k], want[j]) > 0 && !sameValue(was[i], want[j]) {
				out = append(out, i, k)
			}
		}
	}
	return out
}

// nextInPlace is where the first share in place after want[j] is, or end.
func nextInPlace(from []int, inPlace []bool, j, end int) int {
	for k := j + 1; k < len(from); k++ {
		if inPlace[k] {
			return from[k]
		}
	}
	return end
}

// freeBetween is the first share after prev and before next that is not used,
// or -1.
func freeBetween(used []bool, prev, next int) int {
	for i := prev + 1; i < next; i++ {
		if !used[i] {
			return i
		}
	}
	return -1
}

// alignShares pairs shares that are in the same order in both lists: as many
// unchanged ones as it can, then as many with the same name or folder. It
// returns the one of was each of want is paired with, or -1.
func alignShares(was, want []map[string]any) []int {
	const unchanged = 1 << 24
	score := make([][]int, len(was))
	inWant, inWas := make([]bool, len(was)), make([]bool, len(want))
	for i := range was {
		score[i] = make([]int, len(want))
		for j := range want {
			if sameValue(was[i], want[j]) {
				score[i][j], inWant[i], inWas[j] = unchanged, true, true
			}
		}
	}
	// best[i][j] is the best total for was[i:] and want[j:].
	best := make([][]int, len(was)+1)
	for i := range best {
		best[i] = make([]int, len(want)+1)
	}
	for i := range slices.Backward(was) {
		for j := range slices.Backward(want) {
			// One that is in both lists unchanged is not what another became.
			if !inWant[i] && !inWas[j] {
				score[i][j] = alikeShares(was[i], want[j])
			}
			best[i][j] = max(best[i+1][j], best[i][j+1])
			if n := score[i][j]; n > 0 {
				best[i][j] = max(best[i][j], n+best[i+1][j+1])
			}
		}
	}
	from := make([]int, len(want))
	for j := range from {
		from[j] = -1
	}
	for i, j := 0, 0; i < len(was) && j < len(want); {
		n := score[i][j]
		switch {
		case n > 0 && best[i][j] == n+best[i+1][j+1]:
			from[j] = i
			i++
			j++
		case best[i][j] == best[i+1][j]:
			i++
		default:
			j++
		}
	}
	return from
}

// findMoved sets from for the shares that are not in the place of the one
// they came from, such as one removed and then added again.
func findMoved(was, want []map[string]any, from []int, used []bool) {
	for _, match := range []func(a, b map[string]any) bool{
		func(a, b map[string]any) bool { return sameValue(a, b) },
		func(a, b map[string]any) bool { return sameText(a["name"], b["name"]) },
		func(a, b map[string]any) bool { return sameText(a["path"], b["path"]) },
	} {
		for j := range want {
			for i := range was {
				if from[j] < 0 && !used[i] && match(was[i], want[j]) {
					from[j], used[i] = i, true
				}
			}
		}
	}
}

// alikeShares is how alike two shares are: more than 0 when they have the same
// name or folder. A name says a little more, since no two shares have the same
// one, but two pairs say more than one.
func alikeShares(a, b map[string]any) int {
	switch {
	case sameText(a["name"], b["name"]):
		return 1<<10 + 1
	case sameText(a["path"], b["path"]):
		return 1 << 10
	}
	return 0
}

// sameText reports whether a and b are the same string, going by what the
// load makes of them: without the blanks around it, and not empty.
func sameText(a, b any) bool {
	x, _ := a.(string)
	y, _ := b.(string)
	x, y = strings.TrimSpace(x), strings.TrimSpace(y)
	return x != "" && x == y
}

// arrayPatch is an array with bytes to drop and text to put in, each before
// the byte at its offset.
type arrayPatch struct {
	*arrayLayout
	nl     string
	stays  []bool // the values that stay in their place
	drop   []bool
	insert map[int]string
}

// edit makes the array hold texts: those in place where the value they came
// from is, and the others, with their comments, after the one before them.
func (p *arrayPatch) edit(texts, comments []string, from []int, inPlace []bool) {
	for i, it := range p.items {
		if !p.stays[i] {
			p.unjoin(i)
			p.remove(it.start, it.end)
			p.removeComma(it)
		}
	}
	trailing := len(p.items) > 0 && p.items[len(p.items)-1].comma >= 0
	last := -1 // the value in place that comes before
	for j := 0; j < len(texts); {
		if inPlace[j] {
			last = from[j]
			p.replace(last, texts[j])
			j++
			continue
		}
		end := j
		for end < len(texts) && !inPlace[end] {
			end++
		}
		switch {
		case last >= 0:
			p.add(p.items[last], texts[j:end], comments[j:end], trailing || end < len(texts))
		case end < len(texts):
			p.addFirst(p.items[from[end]], texts[j:end], comments[j:end])
		default:
			p.fill(texts)
		}
		j = end
	}
	if last >= 0 && inPlace[len(texts)-1] && !trailing {
		p.removeComma(p.items[last])
	}
}

func (p *arrayPatch) remove(start, end int) {
	for i := start; i < end; i++ {
		p.drop[i] = true
	}
}

// replace puts text in the place of value i, if it is not what is there.
func (p *arrayPatch) replace(i int, text string) {
	it := p.items[i]
	if text != string(p.text(i)) {
		p.unjoin(i)
		p.remove(it.start, it.end)
		p.insert[it.start] += text
	}
}

// unjoin puts a newline before value i when that goes, or becomes one line,
// and its lines were what kept two values that stay apart.
func (p *arrayPatch) unjoin(i int) {
	it := p.items[i]
	if bytes.IndexByte(p.text(i), '\n') < 0 {
		return
	}
	from, to := p.lineStart(it.start), p.lineEnd(it.end)
	before, after := false, false
	for k, o := range p.items {
		before = before || p.stays[k] && k < i && o.end > from
		after = after || p.stays[k] && k > i && o.start < to
	}
	if before && after {
		line := p.src[from:it.start]
		p.remove(from+len(bytes.TrimRight(line, " \t")), it.start)
		p.insert[it.start] += p.nl + string(line[:len(line)-len(bytes.TrimLeft(line, " \t"))])
	}
}

// removeComma drops the comma after a value, if it has one, and the blanks
// between it and the next value.
func (p *arrayPatch) removeComma(it arrayItem) {
	if it.comma < 0 {
		return
	}
	end := it.comma + 1
	for p.src[end] == ' ' || p.src[end] == '\t' {
		end++
	}
	if c := p.src[end]; c == '#' || c == '\r' || c == '\n' {
		end = it.comma + 1
	}
	p.remove(it.comma, end)
}

// dropComments drops the comments that are only beside shares that leave
// their place. One beside a share that moves goes with it: carried has it at
// the share's place in the new list.
func (p *arrayPatch) dropComments(from []int, inPlace []bool) (carried []string) {
	carried = make([]string, len(from))
	for _, c := range p.comments {
		beside := p.beside(c)
		if len(beside) == 0 || slices.ContainsFunc(beside, func(i int) bool { return p.stays[i] }) {
			continue
		}
		p.remove(c.start, c.end)
		for j, i := range from {
			if !inPlace[j] && slices.Contains(beside, i) {
				carried[j] = string(p.src[c.start:c.end])
				break
			}
		}
	}
	return carried
}

// add puts new values after last, one that stays: each on a line of its own
// when last is, else on the same line. comma says whether the last of them
// needs a comma after it.
func (p *arrayPatch) add(last arrayItem, texts, comments []string, comma bool) {
	lineStart, lineEnd := p.lineStart(last.start), p.lineEnd(last.end)
	at := last.end
	if last.comma >= 0 && last.comma < lineEnd {
		at = last.comma + 1
	} else {
		// A comma further down would come after the new values.
		p.removeComma(last)
		p.insert[last.end] = ","
	}
	indent := string(p.src[lineStart:last.start])
	ownLine := lineStart > 0 && strings.Trim(indent, " \t") == ""
	if !ownLine {
		indent = "  "
	}
	if p.shareLine(last, lineEnd) {
		ownLine, lineEnd = false, len(p.src)
	}
	if lineEnd < len(p.src) {
		// The line ends in the array, after a comment perhaps.
		ownLine = true
		at = lineEnd
		for at > last.end && strings.IndexByte(" \t\r", p.src[at-1]) >= 0 {
			at--
		}
	}
	var b strings.Builder
	for i, text := range texts {
		if ownLine {
			b.WriteString(p.nl + indent)
		} else {
			b.WriteString(" ")
		}
		b.WriteString(text)
		if i < len(texts)-1 || comma {
			b.WriteString(",")
		}
		if comments[i] != "" {
			b.WriteString(" " + comments[i])
			// Nothing else can follow a comment on its line.
			if i == len(texts)-1 && lineEnd == len(p.src) || !ownLine {
				b.WriteString(p.nl)
			}
		}
	}
	p.insert[at] += b.String()
}

// shareLine reports whether the line of value it, which ends at lineEnd, has
// to stay as it is after the value: another that stays is on it, or one that
// starts on it ends further down.
func (p *arrayPatch) shareLine(it arrayItem, lineEnd int) bool {
	for k, o := range p.items {
		if o.start > it.start && o.start < lineEnd && (p.stays[k] || o.end > lineEnd) {
			return true
		}
	}
	return false
}

// addFirst puts new values before first, the first one that stays: each on a
// line of its own when first is, above the comment lines right over it, else
// on the same line.
func (p *arrayPatch) addFirst(first arrayItem, texts, comments []string) {
	at := p.lineStart(first.start)
	indent := string(p.src[at:first.start])
	ownLine := at > 0 && strings.Trim(indent, " \t") == ""
	if ownLine {
		for {
			above := p.lineStart(at - 1)
			if above == 0 || !bytes.HasPrefix(bytes.TrimLeft(p.src[above:at], " \t"), []byte("#")) {
				break
			}
			at = above
		}
	} else {
		at, indent = first.start, ""
	}
	var b strings.Builder
	for i, text := range texts {
		b.WriteString(indent + text + ",")
		if comments[i] != "" {
			b.WriteString(" " + comments[i])
		}
		if ownLine || comments[i] != "" {
			b.WriteString(p.nl)
		} else {
			b.WriteString(" ")
		}
	}
	p.insert[at] = b.String() + p.insert[at]
}

// fill puts values in an array that has none.
func (p *arrayPatch) fill(texts []string) {
	end := len(p.src) - 1
	at := p.lineStart(end)
	if at == 0 {
		p.insert[end] = strings.Join(texts, ", ")
		return
	}
	indent := "  "
	for _, c := range p.comments {
		if from := p.lineStart(c.start); from > 0 {
			indent = string(p.src[from:c.start])
			break
		}
	}
	var b strings.Builder
	for _, text := range texts {
		b.WriteString(indent + text + "," + p.nl)
	}
	p.insert[at] = b.String()
}

// trimLine drops the blanks at the end of the line src[start:end], and its
// newline too when nothing else is left of it.
func (p *arrayPatch) trimLine(start, end int) {
	if end == len(p.src) {
		return
	}
	i := end
	if i > start && p.src[i-1] == '\r' && !p.drop[i-1] {
		i--
	}
	eol := i
	for ; i > start; i-- {
		text, put := p.insert[i]
		if strings.HasSuffix(text, "\n") {
			p.remove(i, end+1)
			return
		}
		if put || !p.drop[i-1] && p.src[i-1] != ' ' && p.src[i-1] != '\t' {
			p.remove(i, eol)
			return
		}
	}
	if _, put := p.insert[start]; put {
		p.remove(start, eol)
		return
	}
	p.remove(start, end+1)
}

// apply is the array with the changes made. A line they leave blank goes, and
// so do blanks they leave at the end of one.
func (p *arrayPatch) apply() string {
	for start := 0; start < len(p.src); {
		// Up to the next newline that stays.
		end, dropped := start, false
		for end < len(p.src) && (p.drop[end] || p.src[end] != '\n') {
			dropped = dropped || p.drop[end]
			end++
		}
		if dropped {
			p.trimLine(start, end)
		}
		start = end + 1
	}
	var b strings.Builder
	for i, c := range p.src {
		b.WriteString(p.insert[i])
		if !p.drop[i] {
			b.WriteByte(c)
		}
	}
	return b.String()
}
