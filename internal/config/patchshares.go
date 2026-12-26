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
	return false
}

// patchShares is src, a profile's shares array, edited to hold now in place
// of old. A share that did not change stays as written, on its line and with
// the comment beside it. One that did is written anew in the same place, and
// new ones go at the end. A removed share takes the comment beside it along;
// every other comment stays. lost reports whether one could not.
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
	from, kept := shareSources(was, want)
	if kept == 0 && len(was) > 0 && len(want) > 0 {
		return "", false, errLayout
	}

	p := &arrayPatch{arrayLayout: a, drop: make([]bool, len(src)), insert: map[int]string{}}
	texts := make([]string, len(want))
	for j, m := range want {
		var l bool
		if texts[j], l, err = a.shareText(from[j], m); err != nil {
			return "", false, err
		}
		lost = lost || l
	}
	stays := make([]bool, len(was))
	for j, i := range from[:kept] {
		stays[i] = true
		p.replace(a.items[i], texts[j])
	}
	carried := p.dropComments(stays, from, kept)
	for i, it := range a.items {
		if !stays[i] {
			p.remove(it.start, it.end)
			p.removeComma(it)
		}
	}
	trailing := len(a.items) > 0 && a.items[len(a.items)-1].comma >= 0
	switch {
	case kept == 0:
		p.fill(texts, nl)
	case kept < len(want):
		p.add(a.items[from[kept-1]], texts[kept:], carried[kept:], trailing, nl)
	case !trailing:
		p.removeComma(a.items[from[kept-1]])
	}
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

// writtenAs reports whether a share's text reads as m. It does not when the
// share changed, nor when it holds a secret, which the load strips from m.
func writtenAs(text []byte, m map[string]any) bool {
	var got map[string]any
	if _, err := toml.Decode("v = "+string(text), &got); err != nil {
		return false
	}
	return sameValue(got["v"], m)
}

// shareSources says which of was each of want came from, or -1. The first
// kept of want are in the order of the shares they came from, so they can
// stay where they are; the rest go after them.
//
// The form does not say what was done to a share, so this goes by what it
// left: the same share, one with the same folder, one with the same name, and
// then one in the same place. The last cannot tell a share pointed at another
// folder from one removed and another added there. It takes it as the former,
// which keeps the comment.
func shareSources(was, want []map[string]any) (from []int, kept int) {
	from = make([]int, len(want))
	for j := range from {
		from[j] = -1
	}
	taken := make([]bool, len(was))
	matchShares(was, want, from, taken)
	prev := -1
	for j := range want {
		if from[j] < 0 {
			from[j] = nextShare(taken, prev, from[j+1:])
		}
		if from[j] <= prev {
			break
		}
		taken[from[j]] = true
		prev, kept = from[j], j+1
	}
	return from, kept
}

// matchShares sets from for the shares that can be told by what they hold,
// the surest match first.
func matchShares(was, want []map[string]any, from []int, taken []bool) {
	for _, same := range []func(a, b map[string]any) bool{
		func(a, b map[string]any) bool { return sameValue(a, b) },
		func(a, b map[string]any) bool { return sameText(a["path"], b["path"]) },
		func(a, b map[string]any) bool { return sameText(a["name"], b["name"]) },
	} {
		for j := range want {
			for i := range was {
				if from[j] < 0 && !taken[i] && same(was[i], want[j]) {
					from[j], taken[i] = i, true
				}
			}
		}
	}
}

// nextShare is the first share not taken after prev and before the next one
// whose place is known, going by after, or -1.
func nextShare(taken []bool, prev int, after []int) int {
	end := len(taken)
	for _, i := range after {
		if i > prev {
			end = i
			break
		}
	}
	for i := prev + 1; i < end; i++ {
		if !taken[i] {
			return i
		}
	}
	return -1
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
	drop   []bool
	insert map[int]string
}

func (p *arrayPatch) remove(start, end int) {
	for i := start; i < end; i++ {
		p.drop[i] = true
	}
}

// replace puts text in the place of a value, if it is not what is there.
func (p *arrayPatch) replace(it arrayItem, text string) {
	if text != string(p.src[it.start:it.end]) {
		p.remove(it.start, it.end)
		p.insert[it.start] = text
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
func (p *arrayPatch) dropComments(stays []bool, from []int, kept int) (carried []string) {
	carried = make([]string, len(from))
	for _, c := range p.comments {
		beside := p.beside(c)
		leaves := len(beside) > 0
		for _, i := range beside {
			leaves = leaves && !stays[i]
		}
		if !leaves {
			continue
		}
		p.remove(c.start, c.end)
		for j := kept; j < len(from); j++ {
			if slices.Contains(beside, from[j]) {
				carried[j] = string(p.src[c.start:c.end])
				break
			}
		}
	}
	return carried
}

// add puts new values after last, the last one that stays: each on a line of
// its own when last is, else on the same line.
func (p *arrayPatch) add(last arrayItem, texts, comments []string, trailing bool, nl string) {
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
			b.WriteString(nl + indent)
		} else {
			b.WriteString(" ")
		}
		b.WriteString(text)
		if i < len(texts)-1 || trailing {
			b.WriteString(",")
		}
		if comments[i] != "" {
			b.WriteString(" " + comments[i])
			// Nothing else can follow a comment on its line.
			if i == len(texts)-1 && lineEnd == len(p.src) || !ownLine {
				b.WriteString(nl)
			}
		}
	}
	p.insert[at] += b.String()
}

// fill puts values in an array that has none.
func (p *arrayPatch) fill(texts []string, nl string) {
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
		b.WriteString(indent + text + "," + nl)
	}
	p.insert[at] = b.String()
}

// apply is the array with the changes made. A line they leave blank goes.
func (p *arrayPatch) apply() string {
	for start := 0; start < len(p.src); {
		end := p.lineEnd(start)
		if end < len(p.src) {
			end++
		}
		dropped, blank := false, true
		for i := start; i < end; i++ {
			_, put := p.insert[i]
			dropped = dropped || p.drop[i]
			blank = blank && !put && (p.drop[i] || strings.IndexByte(" \t\r\n", p.src[i]) >= 0)
		}
		if dropped && blank {
			p.remove(start, end)
		}
		start = end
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
