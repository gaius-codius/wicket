package config

import (
	"os"
	"strings"
	"testing"
)

func TestValidateGateway(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		in string
		// arg is what FreeRDP is given; empty when in is refused.
		arg string
	}{
		{"gw.example.com", "gw.example.com"},
		{"gw.example.com:8443", "gw.example.com:8443"},
		{"gw_1-a", "gw_1-a"},
		{"bücher.example", "bücher.example"},
		{"192.0.2.1:443", "192.0.2.1:443"},
		{"[2001:db8::1]", "2001:db8::1:443"},
		{"[2001:db8::1]:8443", "2001:db8::1:8443"},

		// Each of these would add to FreeRDP's option, or turn it off.
		{"gw,usage-method:none", ""},
		{"gw,p:x", ""},
		{`"gw"`, ""},
		{"gw'", ""},
		{`gw\`, ""},
		{"gw ", ""},
		{" gw", ""},
		{"g w", ""},
		{"gw\n/p:x", ""},
		{"gw\x1b", ""},

		{"https://gw.example.com", ""},
		{"gw/path", ""},
		{"gw%eth0", ""},
		{":443", ""},
		{"gw:", ""},
		{"gw:0", ""},
		{"gw:65536", ""},
		{"gw:+1", ""},
		{"gw:0443", ""},
		{"[2001:db8::1]:0443", ""},
		{"gw:x", ""},
		{"2001:db8::1", ""},
		{"[2001:db8::1", ""},
		{"[2001:db8::1]:", ""},
		{"[2001:db8::1]8443", ""},
		{"[2001:db8::1]x:443", ""},
		{"[fe80::1%eth0]", ""},
		{"[gw]", ""},
		{"[192.0.2.1]", ""},
		{"[]", ""},
	} {
		err := ValidateGateway(tc.in)
		if (err == nil) != (tc.arg != "") {
			t.Errorf("%q: %v", tc.in, err)
			continue
		}
		if err != nil {
			if !strings.Contains(err.Error(), "gateway") {
				t.Errorf("%q: %v does not name the field", tc.in, err)
			}
			continue
		}
		if got := (Profile{Gateway: tc.in}).GatewayAddress(); got != tc.arg {
			t.Errorf("%q goes to FreeRDP as %q, want %q", tc.in, got, tc.arg)
		}
	}
}

// A save adds, changes and removes the gateway's lines, with the rest of a
// hand-written file as it was.
func TestGateway_Save(t *testing.T) {
	t.Parallel()
	const head = "# mine\n[[profiles]]\nid = \"11111111-1111-4111-8111-111111111111\"\nname = \"work\" # office\nhost = \"h\"\nuser = \"u\"\n"
	const tail = "admin = true # console\nnote = \"kept\"\n"
	path := writeTOML(t, head+tail)
	save := func(gateway string, directFirst bool) string {
		t.Helper()
		c, err := Open(path)
		if err != nil {
			t.Fatal(err)
		}
		p, _ := c.Profile("work")
		p.Gateway, p.GatewayDirectFirst = gateway, directFirst
		upsert(t, c, p, "work")
		c, err = Open(path)
		if err != nil {
			t.Fatal(err)
		}
		if q, _ := c.Profile("work"); !q.Equal(p) {
			t.Fatalf("read back %+v, want %+v", q, p)
		}
		b, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	if got := save("gw.example.com:8443", true); got != head+tail+"gateway = \"gw.example.com:8443\"\ngateway_direct_first = true\n" {
		t.Fatalf("added:\n%s", got)
	}
	if got := save("gw2", false); got != head+tail+"gateway = \"gw2\"\n" {
		t.Fatalf("changed:\n%s", got)
	}
	if got := save("", false); got != head+tail {
		t.Fatalf("removed:\n%s", got)
	}
}

// A default someone wrote out stays through a save that does not touch it, with
// its comment.
func TestGateway_SaveKeepsWrittenDefaults(t *testing.T) {
	t.Parallel()
	const body = "[[profiles]]\nid = \"11111111-1111-4111-8111-111111111111\"\nname = \"work\"\nhost = \"h\"\nuser = \"u\"\n" +
		"gateway = \"\" # after the move\ngateway_direct_first = false # policy\nadmin = false # no\n"
	path := writeTOML(t, body)
	c, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	p, _ := c.Profile("work")
	p.Size = "800x600"
	upsert(t, c, p, "work")
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if want := body + "size = \"800x600\"\n"; string(b) != want {
		t.Fatalf("saved:\n%s\nwant:\n%s", b, want)
	}
}

// A gateway password written by hand goes the way of any other.
func TestGateway_PasswordIsStripped(t *testing.T) {
	t.Parallel()
	path := writeTOML(t, "[[profiles]]\nname = \"work\"\nhost = \"h\"\nuser = \"u\"\ngateway = \"gw\"\ngateway_password = \"hunter2\"\n")
	c, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	if w := strings.Join(c.Warnings(), "\n"); !strings.Contains(w, "gateway_password") {
		t.Fatalf("warnings %q", w)
	}
	p, _ := c.Profile("work")
	p.Admin = true
	upsert(t, c, p, "work")
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(b), "hunter2") {
		t.Fatalf("kept:\n%s", b)
	}
}
