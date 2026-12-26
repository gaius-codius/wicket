package tui

import (
	"strings"
	"testing"

	"github.com/gaius-codius/wicket/internal/rdp"
	"github.com/gaius-codius/wicket/internal/secret"
)

func TestForm_GatewaySaves(t *testing.T) {
	h := newHarness(t, fixtureTOML("work", "h", "u"), secret.NewMemory())
	h.m = focusField(t, press(h.m, "e"), fieldGateway)
	h.m = typeInto(h.m, " gw.example:8443 ")
	h.m = press(focusField(t, h.m, fieldGatewayUse), "right")
	h.m = press(h.m, "ctrl+s")
	if h.m.view != viewList {
		t.Fatalf("save failed: %s", h.m.form.err)
	}
	p, _ := h.m.app.Cfg.Profile("work")
	if p.Gateway != "gw.example:8443" || !p.GatewayDirectFirst {
		t.Fatalf("saved %+v", p)
	}
	if out := screen(h.m); !strings.Contains(out, "gw.example:8443 when needed") {
		t.Fatalf("the details do not show it:\n%s", out)
	}
	// An empty gateway is none.
	h.m = focusField(t, press(h.m, "e"), fieldGateway)
	h.m = press(press(h.m, "ctrl+u"), "ctrl+s")
	if p, _ := h.m.app.Cfg.Profile("work"); h.m.view != viewList || p.Gateway != "" || p.GatewayDirectFirst {
		t.Fatalf("view %v, gateway %q, direct first %v", h.m.view, p.Gateway, p.GatewayDirectFirst)
	}
}

// Written by hand with no gateway, the setting is not the save's to remove.
func TestForm_KeepsAHandWrittenGatewayDirectFirst(t *testing.T) {
	h := newHarness(t, fixtureTOML("work", "h", "u")+"gateway_direct_first = true\n", secret.NewMemory())
	h.m = focusField(t, press(h.m, "e"), fieldDomain)
	h.m = press(typeInto(h.m, "CORP"), "ctrl+s")
	if p, _ := h.m.app.Cfg.Profile("work"); p.Domain != "CORP" || !p.GatewayDirectFirst {
		t.Fatalf("saved %+v", p)
	}
}

func TestForm_GatewayProblemsStayOnTheRow(t *testing.T) {
	for _, bad := range []string{"https://gw", "gw,p:x", "gw:0"} {
		h := newHarness(t, fixtureTOML("work", "h", "u"), secret.NewMemory())
		h.m = focusField(t, press(h.m, "e"), fieldGateway)
		h.m = press(typeInto(h.m, bad), "ctrl+s")
		if h.m.view != viewForm || h.m.form.errField != fieldGateway || h.m.form.err == "" {
			t.Errorf("%q: view %v, error on %d: %q", bad, h.m.view, h.m.form.errField, h.m.form.err)
		}
	}
}

// With a gateway a failure to connect may be at either end, and a refusal may
// be about the password. Without one, or for another failure, nothing changes.
func TestConnect_FailureMayBeTheGateways(t *testing.T) {
	for _, tc := range []struct {
		name, gateway, exit string
		either, hint        bool
	}{
		{"name not found", "gateway = \"gw\"\n", "140", true, false},
		{"refused", "gateway = \"gw\"\n", "155", true, true},
		{"wrong password", "gateway = \"gw\"\n", "154", false, true},
		{"no gateway", "", "140", false, false},
		{"refused, no gateway", "", "155", false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_ = withFakeRDP(t)
			t.Setenv("FAKERDP_EXIT", tc.exit)
			store := secret.NewMemory()
			h := newHarness(t, fixtureTOML("work", "h", "u")+tc.gateway, store)
			p, _ := h.m.app.Cfg.Profile("work")
			_ = store.Upsert(bg, secret.IdentityFor(h.m.app.Cfg.Path(), p), mustPassword(t, sentinel))
			h.m = press(h.m, "enter")
			if h.m.view != viewRetry {
				t.Fatalf("view %v, status %q", h.m.view, h.m.status)
			}
			if got := strings.Contains(h.m.retry.status, "(gateway or host)"); got != tc.either {
				t.Errorf("status %q", h.m.retry.status)
			}
			if got := strings.Contains(screen(h.m), "If the password may be wrong"); got != tc.hint {
				t.Errorf("password hint %v, want %v:\n%s", got, tc.hint, screen(h.m))
			}
		})
	}
}

func TestOutcome_MaybeGatewayOnlyForFreeRDP(t *testing.T) {
	if (rdp.Outcome{Client: "mine", ExitCode: 140}).MaybeGateway() {
		t.Fatal("reads another program's exit code")
	}
}
