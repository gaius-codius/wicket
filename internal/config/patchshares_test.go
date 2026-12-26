package config

import (
	"fmt"
	"slices"
	"strings"
	"testing"
)

const sharesHead = "# mine\n[[profiles]]\nid = \"00000000-0000-4000-8000-000000000001\"\nname = \"work\"\nhost = \"h\"\nuser = \"u\"\n"

// saveShares saves a profile written with the shares array src after edit,
// and returns the file from "shares" on.
func saveShares(t *testing.T, src string, edit func(s []Share) []Share) (got string, d *document) {
	t.Helper()
	d, err := parseDocument([]byte(sharesHead + src))
	if err != nil {
		t.Fatal(err)
	}
	p, err := profileFromTable(d.profiles[0])
	if err != nil {
		t.Fatal(err)
	}
	p.Shares = edit(slices.Clone(p.Shares))
	d.setProfile(0, applyProfile(d.profiles[0], p))
	out, patched, err := d.render()
	if err != nil {
		t.Fatal(err)
	}
	got, ok := strings.CutPrefix(string(out), sharesHead)
	if !patched || !ok {
		t.Fatalf("patched %v, got:\n%s", patched, out)
	}
	return got, d
}

func TestSave_CommentsInShares(t *testing.T) {
	t.Parallel()
	const issue = "shares = [\n  { path = \"/srv/docs\" },  # papers\n  { name = \"tunes\", path = \"/srv/music\" },\n]\n"
	added := Share{Path: "/srv/new"}
	add := func(s []Share) []Share { return append(s, added) }
	drop := func(i int) func(s []Share) []Share {
		return func(s []Share) []Share { return slices.Delete(s, i, i+1) }
	}
	rename := func(i int, name string) func(s []Share) []Share {
		return func(s []Share) []Share { s[i].Name = name; return s }
	}
	repoint := func(i int, path string) func(s []Share) []Share {
		return func(s []Share) []Share { s[i].Path = path; return s }
	}
	const (
		a = `{ path = "/a", z = 1, b = [ 2 ] }`
		b = `{path="/b"}`
		c = `{ name = 'c', path = '/c # ] }' }`
	)
	for _, tc := range []struct {
		name, src, want string
		edit            func(s []Share) []Share
		lost            bool
	}{
		{"rename", issue, strings.Replace(issue, "tunes", "songs", 1), rename(1, "songs"), false},
		{"re-point keeps its comment", issue, strings.Replace(issue, "/srv/docs", "/srv/papers", 1), repoint(0, "/srv/papers"), false},
		{
			"add", issue, strings.Replace(issue, "\n]", "\n  { path = \"/srv/new\" },\n]", 1), add, false,
		},
		{
			"remove with its comment", issue, "shares = [\n  { name = \"tunes\", path = \"/srv/music\" },\n]\n", drop(0), false,
		},
		{
			"remove another", issue, "shares = [\n  { path = \"/srv/docs\" },  # papers\n]\n", drop(1), false,
		},
		{
			"remove, then add another at the end",
			issue, "shares = [\n  { name = \"tunes\", path = \"/srv/music\" },\n  { path = \"/srv/new\" },\n]\n",
			func(s []Share) []Share { return add(drop(0)(s)) }, false,
		},
		{
			"remove, then add it again",
			issue, "shares = [\n  { name = \"tunes\", path = \"/srv/music\" },\n  { path = \"/srv/docs\" }, # papers\n]\n",
			func(s []Share) []Share { return append(s[1:], s[0]) }, false,
		},
		{
			"one removed, a named one re-pointed",
			"shares = [\n  " + a + ", # a\n  { name = \"n\", path = \"/n\" }, # n\n]\n",
			"shares = [\n  { name = \"n\", path = \"/m\" }, # n\n]\n",
			func(s []Share) []Share { return repoint(0, "/m")(s[1:]) }, false,
		},
		{
			"other comments stay",
			"shares = [ # all of them\n  # first\n  " + a + ", # a\n\n  # " + b + ",\n  " + c + " # c, ]\n  # end\n] # after\n",
			"shares = [ # all of them\n  # first\n\n  # " + b + ",\n  " + c + ", # c, ]\n  { path = \"/srv/new\" }\n  # end\n] # after\n",
			func(s []Share) []Share { return add(drop(0)(s)) }, false,
		},
		{
			"last removed, no trailing comma",
			"shares = [\n\t" + a + ", # a\n\t" + b + " # b\n]\n", "shares = [\n\t" + a + " # a\n]\n", drop(1), false,
		},
		{
			"add after a comment, no trailing comma",
			"shares = [\n\t" + a + ", # a\n\t" + b + " # b\n]\n",
			"shares = [\n\t" + a + ", # a\n\t" + b + ", # b\n\t{ path = \"/srv/new\" }\n]\n", add, false,
		},
		{
			"crlf",
			"shares = [\r\n  " + a + ", # a\r\n  " + b + ", # b\r\n]\r\n",
			"shares = [\r\n  " + b + ", # b\r\n  { path = \"/srv/new\" },\r\n]\r\n",
			func(s []Share) []Share { return add(drop(0)(s)) }, false,
		},
		{"no final newline", "shares = [\n  " + a + " # a\n]", "shares = [\n  " + a + ", # a\n  { path = \"/srv/new\" }\n]", add, false},
		{
			"bracket after the last", "shares = [" + a + ", # a\n  " + b + "]\n",
			"shares = [" + a + ", # a\n  " + b + ",\n  { path = \"/srv/new\" }]\n", add, false,
		},
		{
			"two on a line, one removed", "shares = [\n  " + a + ", " + b + ", # both\n]\n",
			"shares = [\n  " + b + ", # both\n]\n", drop(0), false,
		},
		{"one line, first removed", "shares = [ " + a + ", " + b + " ]\n", "shares = [ " + b + " ]\n", drop(0), false},
		{"one line, last removed", "shares = [ " + a + ", " + b + " ]\n", "shares = [ " + a + " ]\n", drop(1), false},
		{"comma first", "shares = [\n    " + a + " # a\n  , " + b + " # b\n]\n", "shares = [\n    " + a + " # a\n]\n", drop(1), false},
		{
			"comment inside an unchanged share", "shares = [\n  { # why\n    path = \"/a\" },\n]\n",
			"shares = [\n  { # why\n    path = \"/a\" },\n  { path = \"/srv/new\" },\n]\n", add, false,
		},
		{
			"comment inside a renamed share", "shares = [\n  { # why\n    path = \"/a\" }, # a\n]\n",
			"shares = [\n  { name = \"n\", path = \"/a\" }, # a\n]\n", rename(0, "n"), true,
		},
		{"comment inside a removed share", "shares = [{ # why\n path = \"/a\" }, " + b + "]\n", "shares = [" + b + "]\n", drop(0), true},
		{"comment inside the only share removed", "shares = [{ # why\n path = \"/a\" }]\n", "", drop(0), true},
		{
			"two named shares re-pointed, one at the other's folder",
			"shares = [\n  { name = \"docs\", path = \"/a\" }, # papers\n  { name = \"music\", path = \"/b\" }, # songs\n]\n",
			"shares = [\n  { name = \"docs\", path = \"/b\" }, # papers\n  { name = \"music\", path = \"/c\" }, # songs\n]\n",
			func(s []Share) []Share { return repoint(0, "/b")(repoint(1, "/c")(s)) }, false,
		},
		{
			"re-pointed, then its old folder added again",
			"shares = [\n  # top\n  { path = \"/a\" }, # first\n  " + b + ", # b\n]\n",
			"shares = [\n  # top\n  { path = \"/srv/new\" },\n  " + b + ", # b\n  { path = \"/a\" }, # first\n]\n",
			func(s []Share) []Share { return []Share{added, s[1], s[0]} }, false,
		},
		{
			"put before a share with a comment above it",
			"shares = [\n  { path = \"/a\" }, # a\n\n  # about b\n  " + b + ",\n]\n",
			"shares = [\n\n  { path = \"/srv/new\" },\n  # about b\n  " + b + ",\n  { path = \"/a\" }, # a\n]\n",
			func(s []Share) []Share { return []Share{added, s[1], s[0]} }, false,
		},
		{
			"the lines of a removed share kept two apart",
			"shares = [\n  { path = \"/a\" }, {\n    path = \"/x\"\n  }, " + b + ", # b\n]\n",
			"shares = [\n  { path = \"/a\" },\n  " + b + ", # b\n]\n", drop(1), false,
		},
		{
			"the last line of a removed share",
			"shares = [\n  { path = \"/a\" }, {\n    path = \"/x\"\n  }, # x\n  " + b + ", # b\n]\n",
			"shares = [\n  { path = \"/a\" },\n  " + b + ", # b\n]\n", drop(1), false,
		},
		{
			"a comment moved to where a removed share spans lines",
			"shares = [\n  { path = \"/a\" }, # a\n  " + b + ", {\n  path = \"/x\" },\n]\n",
			"shares = [\n  " + b + ", { path = \"/a\" }, # a\n]\n",
			func(s []Share) []Share { return []Share{s[1], s[0]} }, false,
		},
		{
			"removed or re-pointed, no telling",
			"shares = [\n  { path = \"/a\" }, # a\n  " + b + ", # b\n]\n",
			"shares = [\n  { path = \"/srv/new\" }, # a\n]\n",
			func([]Share) []Share { return []Share{added} }, true,
		},
		{
			"a named share re-pointed, its folder now an unnamed one's",
			"shares = [\n  { path = \"/a\" }, # a\n  { name = \"y\", path = \"/b\" }, # y\n  " + c + ", # c\n]\n",
			"shares = [\n  { path = \"/b\" }, # a\n  { name = \"y\", path = \"/n\" }, # y\n  " + c + ", # c\n]\n",
			func(s []Share) []Share { return repoint(0, "/b")(repoint(1, "/n")(s)) }, false,
		},
		{
			"the same with no names cannot be told",
			"shares = [\n  { path = \"/a\" }, # a\n  " + b + ", # b\n  " + c + ", # c\n]\n",
			"shares = [\n  " + b + ", # b\n  { path = \"/srv/new\" },\n  " + c + ", # c\n]\n",
			func(s []Share) []Share { return repoint(0, "/b")(repoint(1, "/srv/new")(s)) }, true,
		},
		{
			"nor can the other way round",
			"shares = [\n  { path = \"/a\" }, # a\n  " + b + ", # b\n]\n",
			"shares = [\n  { path = \"/srv/new\" },\n  { path = \"/a\" }, # a\n]\n",
			func(s []Share) []Share { return repoint(0, "/srv/new")(repoint(1, "/a")(s)) }, true,
		},
		{
			"one share with the name of one and the folder of another",
			"shares = [\n  { name = \"x\", path = \"/a\" }, # x\n  { name = \"y\", path = \"/b\" }, # y\n]\n",
			"shares = [\n  { name = \"x\", path = \"/b\" }, # x\n]\n",
			func([]Share) []Share { return []Share{{Name: "x", Path: "/b"}} }, true,
		},
		{
			"removed and re-pointed on either side of another",
			"shares = [\n  { path = \"/a\" }, # a\n  " + b + ", # b\n  " + c + ", # c\n]\n",
			"shares = [\n  " + b + ", # b\n  { name = \"c\", path = \"/srv/new\" }, # c\n]\n",
			func(s []Share) []Share { return repoint(1, "/srv/new")(s[1:]) }, false,
		},
		{
			"the same with no names",
			"shares = [\n  { path = \"/a\" }, # a\n  " + b + ", # b\n  { path = \"/d\" }, # d\n]\n",
			"shares = [\n  " + b + ", # b\n  { path = \"/srv/new\" }, # d\n]\n",
			func(s []Share) []Share { return repoint(1, "/srv/new")(s[1:]) }, false,
		},
		{
			"no telling, but no comments",
			"shares = [\n  { path = \"/a\" },\n  " + b + ",\n]\n",
			"shares = [\n  { path = \"/srv/new\" },\n]\n",
			func([]Share) []Share { return []Share{added} }, false,
		},
		{"every share removed", "shares = [\n  " + b + ", # b\n]\n", "", drop(0), false},
		{"every share removed, other comments", "shares = [\n  # note\n  " + b + ",\n]\n", "", drop(0), true},
		{"first of a commented list", "shares = [\n\t# none yet\n]\n", "shares = [\n\t# none yet\n\t{ path = \"/srv/new\" },\n]\n", add, false},
		{"first of an empty list", "shares = []\n", "shares = [{ path = \"/srv/new\" }]\n", add, false},
		{
			"a secret goes, the comments stay", "shares = [\n  { path = \"/a\", Password = \"x\" }, # a\n  " + b + ", # b\n]\n",
			"shares = [\n  { path = \"/a\" }, # a\n  " + b + ", # b\n  { path = \"/srv/new\" },\n]\n", add, false,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got, d := saveShares(t, tc.src, tc.edit)
			if got != tc.want || d.lostComments != tc.lost {
				t.Fatalf("lost %v, got:\n%s\nwant lost %v:\n%s", d.lostComments, got, tc.lost, tc.want)
			}
		})
	}
}

// An empty list keeps its comments when something else is saved.
func TestSave_EmptySharesStay(t *testing.T) {
	t.Parallel()
	const src = "shares = [\n  # none yet\n]\n"
	if got, _ := saveShares(t, src, func(s []Share) []Share { return s }); got != src {
		t.Fatalf("got:\n%s", got)
	}
}

// Every list of up to four shares made from three written ones, changed ones
// and new ones, against every layout: the patch reads back as what was saved,
// and keeps each comment that is not beside a removed share or says so.
func TestSave_SharesEveryEdit(t *testing.T) {
	t.Parallel()
	item := []string{`{ path = "/0" }`, `{ name = "one", path = "/1" }`, `{path="/2",k=[1,2]}`}
	layouts := map[string]string{
		"one line":       "[%s, %s, %s]",
		"padded":         "[ %s , %s , %s , ]",
		"own lines":      "[ # c-top\n  # c-a\n  %s, # c0\n\n  # c-b\n  %s, # c1\n  %s, # c2\n  # c-end\n]",
		"no last comma":  "[\n\t%s, # c0\n\t%s, # c1\n\t%s # c2\n]",
		"comma first":    "[\n  %s # c0\n, %s # c1\n, %s # c2\n]",
		"comma alone":    "[\n%s # c0\n, # c-a\n%s # c1\n,\n%s # c2\n, # c-b\n]",
		"bracket inline": "[%s, # c0\n %s, # c1\n %s]",
		"two on a line":  "[\n  %s, %s, # c-01\n  %s, # c2\n]",
		"crlf":           "[\r\n  %s, # c0\r\n  %s, # c1\r\n  %s # c2\r\n]",
	}
	pool := []Share{
		{Path: "/0"},
		{Name: "one", Path: "/1"},
		{Path: "/2"},
		{Name: "new", Path: "/0"},
		{Name: "one", Path: "/9"},
		{Path: "/8"},
	}
	lists := shareLists(pool, 4)
	for name, layout := range layouts {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			src := fmt.Sprintf(layout, item[0], item[1], item[2])
			for _, list := range lists {
				checkSharesEdit(t, src, item, pool, list)
			}
		})
	}
}

// checkSharesEdit saves list over the array src, which holds item, the first
// three of pool.
func checkSharesEdit(t *testing.T, src string, item []string, pool, list []Share) {
	t.Helper()
	has := func(i int) bool { return slices.Contains(list, pool[i]) }
	if has(1) && has(4) {
		return // two of one name, which a save refuses
	}
	got, d := saveShares(t, "shares = "+src+"\n", func([]Share) []Share { return list })
	// Only when a share like none of those gone may be any of them.
	gone := 0
	for _, g := range []bool{!has(0) && !has(3), !has(1) && !has(4), !has(2)} {
		if g {
			gone++
		}
	}
	noTelling := gone >= 2 && (has(5) || has(3) && has(0))
	// Or when one like none of the old is not at the end, where new ones go.
	for i, s := range list[:len(list)-1] {
		noTelling = noTelling || gone >= 1 && !slices.Contains(pool[:3], s) && len(list[i:]) > 1
	}
	if d.lostComments && !noTelling {
		t.Fatalf("%v: says comments were lost:\n%s", list, got)
	}
	var stay []string
	for i := range item {
		if has(i) {
			stay = append(stay, item[i])
		}
	}
	keepsComments(t, src, got, stay)
	if d.lostComments {
		return
	}
	// A share with only its folder or name left keeps its comment too.
	for i, left := range []string{`"new"`, `"/9"`} {
		if !has(i) && has(i+3) {
			keepsCommentOf(t, src, got, fmt.Sprintf("# c%d", i), left)
		}
	}
}

// keepsCommentOf checks that comment, if src has it, is in got and on the
// line of the share that has left in it.
func keepsCommentOf(t *testing.T, src, got, comment, left string) {
	t.Helper()
	if !strings.Contains(strings.ReplaceAll(src, "\r", ""), comment+"\n") {
		return
	}
	for line := range strings.SplitSeq(got, "\n") {
		if strings.HasSuffix(strings.TrimSpace(line), comment) && strings.Contains(line, left) {
			return
		}
	}
	t.Fatalf("lost or misplaced %q:\n%s", comment, got)
}

// shareLists is every ordered list of one to most different shares of pool.
func shareLists(pool []Share, most int) [][]Share {
	var lists [][]Share
	var grow func(s []Share)
	grow = func(s []Share) {
		if len(s) > 0 {
			lists = append(lists, s)
		}
		if len(s) == most {
			return
		}
		for _, x := range pool {
			if !slices.Contains(s, x) {
				grow(append(slices.Clone(s), x))
			}
		}
	}
	grow(nil)
	return lists
}

// keepsComments checks that every comment of src is in got: those beside
// one of the shares in stay still beside one of them, and those beside no
// share.
func keepsComments(t *testing.T, src, got string, stay []string) {
	t.Helper()
	beside := func(line string) []string {
		var out []string
		for _, item := range stay {
			if strings.Contains(line, item) {
				out = append(out, item)
			}
		}
		return out
	}
	for line := range strings.SplitSeq(src, "\n") {
		_, comment, ok := strings.Cut(strings.TrimSpace(line), "# ")
		was := beside(line)
		if !ok || strings.Contains(line, "path") && len(was) == 0 {
			continue
		}
		kept := false
		for l := range strings.SplitSeq(got, "\n") {
			if strings.HasSuffix(strings.TrimSpace(l), "# "+comment) {
				kept = len(was) == 0 || strings.Count(line, "path") > 1 || slices.ContainsFunc(was, func(s string) bool { return strings.Contains(l, s) })
			}
		}
		if !kept {
			t.Fatalf("lost or misplaced %q:\n%s", comment, got)
		}
	}
}

// Whatever the array looks like, a patched one reads back as what was saved,
// and adding, renaming and re-pointing shares loses no comment unsaid.
func FuzzPatchShares(f *testing.F) {
	for _, s := range []string{
		"[]", "[ # none\n]", "[{ path = \"/a\" }, # a\n { name = 'b', path = '''/b''' } # b\n]",
		"[\r\n{path=\"/a\"}\r\n,#x\r\n{path=\"/b\",#in\r\nk=1}\r\n]", "[{path=\"/a\",password=\"x\"},{path=\"/a\"},]",
	} {
		for op := range uint8(7) {
			f.Add(s, op)
		}
	}
	f.Fuzz(func(t *testing.T, src string, op uint8) {
		d, err := parseDocument([]byte("[[profiles]]\nname = \"a\"\nhost = \"h\"\nuser = \"u\"\nshares = " + src + "\n"))
		if err != nil || len(d.profiles) != 1 {
			return
		}
		old, err := shareTables(d.profiles[0][keyShares])
		if err != nil {
			return
		}
		p, err := profileFromTable(d.profiles[0])
		if err != nil {
			return
		}
		var removes bool
		p.Shares, removes = fuzzShares(p.Shares, op)
		want := sharesToTOML(p.Shares, old)
		value, err := scanStatements([]byte("v = " + src))
		if err != nil || len(value) != 1 {
			return
		}
		src = string([]byte("v = " + src)[value[0].valStart:value[0].valEnd])
		out, lost, err := patchShares([]byte(src), old, want, "\n")
		if err != nil {
			t.Fatal(err)
		}
		got, err := parseDocument([]byte("v = " + out + "\n"))
		if err != nil || !sameValue(got.extras["v"], want) {
			t.Fatalf("%v; reads back as something else:\n%s", err, out)
		}
		a, err := scanArray([]byte(src))
		if err != nil {
			t.Fatal(err)
		}
		b, err := scanArray([]byte(out))
		if err != nil {
			t.Fatal(err)
		}
		if !lost && !removes && len(b.comments) != len(a.comments) {
			t.Fatalf("%d comments became %d:\n%s", len(a.comments), len(b.comments), out)
		}
	})
}

// fuzzShares changes s one of a few ways, and says whether that removed one.
func fuzzShares(s []Share, op uint8) (out []Share, removes bool) {
	n, fresh := len(s), Share{Path: "/fuzz"}
	switch op % 7 {
	case 1:
		if n > 0 {
			s[n/2].Name += "x"
			return s, false
		}
	case 2:
		if n > 0 {
			s[n/2].Path += "/x"
			return s, false
		}
	case 3:
		if n > 0 {
			return slices.Delete(s, n/2, n/2+1), true
		}
	case 4:
		if n > 1 {
			s[1].Path += "/x"
			return append(s[1:], fresh), true
		}
	case 5:
		if n > 0 {
			first := s[0]
			s[0] = fresh
			return append(s, first), false
		}
	case 6:
		if n > 0 {
			return append(s[1:], s[0]), false
		}
	}
	return append(s, fresh), false
}
