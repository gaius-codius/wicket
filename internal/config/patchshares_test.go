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
		{"comment inside a removed share", "shares = [{ # why\n path = \"/a\" }, " + b + "]\n", "shares = [" + b + "]\n", drop(0), false},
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
				got, d := saveShares(t, "shares = "+src+"\n", func([]Share) []Share { return list })
				if d.lostComments {
					// Only a list with nothing left in its old place.
					if slices.Contains(list[:1], pool[0]) {
						t.Fatalf("%v: lost comments:\n%s", list, got)
					}
					continue
				}
				for i, s := range pool[:3] {
					if slices.Contains(list, s) {
						keepsComments(t, src, got, item[i])
					}
				}
				keepsComments(t, src, got, "")
			}
		})
	}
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

// keepsComments checks that got has the comments on the lines of src that
// hold item, or with no item, on the lines that hold no share.
func keepsComments(t *testing.T, src, got, item string) {
	t.Helper()
	for line := range strings.SplitSeq(src, "\n") {
		_, comment, ok := strings.Cut(strings.TrimSpace(line), "# ")
		if !ok || item == "" && strings.Contains(line, "path") || !strings.Contains(line, item) {
			continue
		}
		if !strings.Contains(got, "# "+comment) {
			t.Fatalf("lost %q:\n%s", comment, got)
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
		for op := range uint8(5) {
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
		removes := false
		switch n := len(p.Shares); {
		case op%5 == 0 || n == 0:
			p.Shares = append(p.Shares, Share{Path: "/fuzz"})
		case op%5 == 1:
			p.Shares[n/2].Name += "x"
		case op%5 == 2:
			p.Shares[n/2].Path += "/x"
		case op%5 == 3:
			p.Shares, removes = slices.Delete(p.Shares, n/2, n/2+1), true
		default:
			p.Shares = append(p.Shares[1:], p.Shares[0])
		}
		want := sharesToTOML(p.Shares, old)
		value, err := scanStatements([]byte("v = " + src))
		if err != nil || len(value) != 1 {
			return
		}
		src = string([]byte("v = " + src)[value[0].valStart:value[0].valEnd])
		out, lost, err := patchShares([]byte(src), old, want, "\n")
		if err != nil {
			return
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
