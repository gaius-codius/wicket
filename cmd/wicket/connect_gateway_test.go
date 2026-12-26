package main

import (
	"strings"
	"testing"
)

// With a gateway, a failure to connect may be at either end, and wicket
// connect says so, once. Without one it leaves FreeRDP's word as it is.
func TestConnect_GatewayFailure(t *testing.T) {
	for _, tc := range []struct {
		name, gateway, exit string
		want                string
	}{
		{"host not found", "gateway = \"gw.example\"\n", "140", "host name not found. It may be the gateway, gw.example, or the host"},
		{"wrong password", "gateway = \"gw.example\"\n", "154", ""},
		{"no gateway", "", "140", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			certConnectSetup(t, validTOML()+tc.gateway, "")
			t.Setenv("FAKERDP_CERT", "")
			t.Setenv("FAKERDP_EXIT", tc.exit)
			useStoredPassword(t, "pw")
			got := runCLI(t, []string{"connect", "work"})
			if tc.want == "" && strings.Contains(got.stderr, "gateway") || !strings.Contains(got.stderr, tc.want) {
				t.Fatalf("exit %d, stderr %q", got.code, got.stderr)
			}
		})
	}
}
