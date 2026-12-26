package importer

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/gaius-codius/wicket/internal/config"
)

// settingsLeftOff names the settings an import says it left off, but the
// sound, which these files do not mention.
func settingsLeftOff(p config.Import) []string {
	var out []string
	for _, d := range p.Refused {
		if d.Setting != "sound" {
			out = append(out, d.Setting)
		}
	}
	return out
}

func TestParseRDP_Gateway(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, lines, gateway string
		directFirst          bool
		leftOff              []string
	}{
		{"none", "", "", false, nil},
		{"empty", "gatewayhostname:s:\ngatewayusagemethod:i:4\n", "", false, nil},
		{"always", "gatewayhostname:s:gw.example:8443\ngatewayusagemethod:i:1\n", "gw.example:8443", false, nil},
		{"when needed", "gatewayhostname:s:gw.example\ngatewayusagemethod:i:2\npromptcredentialonce:i:1\n", "gw.example", true, nil},
		{"never", "gatewayhostname:s:gw.example\ngatewayusagemethod:i:0\n", "", false, []string{`gateway "gw.example"`}},
		{"never, bypassing local", "gatewayhostname:s:gw.example\ngatewayusagemethod:i:4\n", "", false, []string{`gateway "gw.example"`}},
		{"administrator's", "gatewayhostname:s:gw.example\ngatewayusagemethod:i:3\n", "", false, []string{`gateway "gw.example"`}},
		{"not said", "gatewayhostname:s:gw.example\n", "", false, []string{`gateway "gw.example"`}},
		{"own account", "gatewayhostname:s:gw.example\ngatewayusagemethod:i:1\npromptcredentialonce:i:0\n", "gw.example", false, []string{"separate gateway account"}},
		{"never, own account", "gatewayhostname:s:gw.example\ngatewayusagemethod:i:0\npromptcredentialonce:i:0\n", "", false, []string{`gateway "gw.example"`}},
		{"injected", "gatewayhostname:s:gw,usage-method:none\ngatewayusagemethod:i:1\npromptcredentialonce:i:0\n", "", false, []string{"gateway"}},
		{"password in it", "gatewayhostname:s:https://bob:GATEWAYSECRET@gw.example\ngatewayusagemethod:i:0\n", "", false, []string{"gateway"}},
		{"browser sign-in", "gatewayhostname:s:gw.example\ngatewayusagemethod:i:1\nresourceprovider:s:ARM\n", "", false, []string{`gateway "gw.example"`}},
		{"browser sign-in, unnamed", "resourceprovider:s:arm\n", "", false, []string{"gateway"}},
		{"smart card", "gatewayhostname:s:gw.example\ngatewayusagemethod:i:1\ngatewaycredentialssource:i:1\n", "gw.example", false, []string{"gateway sign-in method"}},
		{"any method", "gatewayhostname:s:gw.example\ngatewayusagemethod:i:1\ngatewaycredentialssource:i:4\n", "gw.example", false, nil},
		{"token", "gatewayhostname:s:gw.example\ngatewayusagemethod:i:1\ngatewayaccesstoken:s:GATEWAYSECRET\n", "gw.example", false, []string{"gateway sign-in method"}},
		{"usage not an integer", "gatewayhostname:s:gw.example\ngatewayusagemethod:s:1\n", "", false, []string{`gateway "gw.example"`}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			p, skip, err := ParseRDP([]byte("full address:s:h\nusername:s:u\ngatewaypassword:s:GATEWAYSECRET\n"+tc.lines), "x")
			if err != nil || skip.Reason != "" {
				t.Fatal(err, skip)
			}
			if p.Gateway != tc.gateway || p.GatewayDirectFirst != tc.directFirst || !slices.Equal(settingsLeftOff(p), tc.leftOff) {
				t.Fatalf("gateway %q, direct first %v, left off %q", p.Gateway, p.GatewayDirectFirst, settingsLeftOff(p))
			}
			if got := fmt.Sprintf("%+v", p); strings.Contains(got, "GATEWAYSECRET") {
				t.Fatalf("holds the gateway's secret: %s", got)
			}
		})
	}
}

func TestParseRemmina_Gateway(t *testing.T) {
	t.Parallel()
	const gw = "gateway_server=gw.example\n"
	account := []string{"separate gateway account"}
	for _, tc := range []struct {
		name, lines, gateway string
		directFirst          bool
		leftOff              []string
	}{
		{"none", "gateway_username=old\n", "", false, nil},
		{"session's account", gw + "gateway_username=\ngateway_domain=\ngateway_password=\ngateway_usage=0\n", "gw.example", false, nil},
		{"when needed", gw + "gateway_usage=1\n", "gw.example", true, nil},
		{"own user", gw + "gateway_username=bob\n", "gw.example", false, account},
		{"own domain", gw + "gateway_domain=CORP\n", "gw.example", false, account},
		{"own password", gw + "gateway_password=GATEWAYSECRET\n", "gw.example", false, account},
		{"own user, unused", gw + "gateway_username=bob\nbase-cred-for-gw=1\n", "gw.example", false, nil},
		{"browser sign-in", gw + "gwtransp=arm\n", "", false, []string{`gateway "gw.example"`}},
		{"browser sign-in, unnamed", "gwtransp=arm\n", "", false, []string{"gateway"}},
		{"other transport", gw + "gwtransp=rpc\n", "gw.example", false, nil},
		{"unusable", "gateway_server=https://gw.example\ngateway_username=bob\n", "", false, []string{"gateway"}},
		{"password in it", "gateway_server=https://bob:GATEWAYSECRET@gw.example\n", "", false, []string{"gateway"}},
		{"password cleared", gw + "gateway_password=GATEWAYSECRET\ngateway_password=\n", "gw.example", false, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			p, skip, err := ParseRemmina([]byte("[remmina]\nname=x\nprotocol=RDP\nserver=h\nusername=u\n"+tc.lines), "x.remmina")
			if err != nil || skip.Reason != "" {
				t.Fatal(err, skip)
			}
			if p.Gateway != tc.gateway || p.GatewayDirectFirst != tc.directFirst || !slices.Equal(settingsLeftOff(p), tc.leftOff) {
				t.Fatalf("gateway %q, direct first %v, left off %q", p.Gateway, p.GatewayDirectFirst, settingsLeftOff(p))
			}
			if got := fmt.Sprintf("%+v", p); strings.Contains(got, "GATEWAYSECRET") {
				t.Fatalf("holds the gateway password: %s", got)
			}
			// The gateway gets the session's password, so the summary says so.
			if d := details(p.Profile); strings.Contains(d, "gateway gw.example") != (tc.gateway != "") {
				t.Fatalf("summary %q", d)
			}
		})
	}
}
