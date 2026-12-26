package importer

import (
	"strconv"
	"strings"

	"github.com/gaius-codius/wicket/internal/config"
)

// Reasons an import leaves a gateway, or its account, out.
const (
	gatewayOffReason     = "the file names it but turns it off; add it in wicket if you need it"
	gatewayNoUsageReason = "the file does not say when to use it; add it in wicket if you need it"
	gatewayAzureReason   = "it signs in through a browser, which wicket does not support"
	gatewayAccountReason = "wicket signs in to the gateway with the session's account"
	gatewaySignInReason  = "wicket signs in to the gateway with the session's password"
)

// setGateway gives p the gateway a file names, or says why not. One that a
// config could not hold is left out rather than the whole profile.
func setGateway(p *config.Profile, gateway string, directFirst bool) []config.DroppedShare {
	if err := config.ValidateGateway(gateway); err != nil {
		return []config.DroppedShare{gatewayLeftOff(gateway, err.Error())}
	}
	p.Gateway, p.GatewayDirectFirst = gateway, directFirst
	return nil
}

// gatewayLeftOff says a gateway was left out. It names only one that is a host
// and port: any other text may hold a password, as in https://user:pass@host.
func gatewayLeftOff(gateway, reason string) config.DroppedShare {
	setting := "gateway"
	if gateway != "" && config.ValidateGateway(gateway) == nil {
		setting += " " + strconv.Quote(gateway)
	}
	return config.DroppedShare{Setting: setting, Reason: reason}
}

func gatewayAccountLeftOff() config.DroppedShare {
	return config.DroppedShare{Setting: "separate gateway account", Reason: gatewayAccountReason}
}

// rdpGateway reads a .rdp file's gateway. gatewayusagemethod is 1 to use it
// always and 2 when the host cannot be reached directly; 0 and 4 are never,
// and 3 is what an administrator set, which FreeRDP takes for never.
func rdpGateway(p *config.Profile, vals map[string]string) []config.DroppedShare {
	gateway := strings.TrimSpace(vals["gatewayhostname"])
	// Such a file need not name the gateway.
	if strings.EqualFold(strings.TrimSpace(vals["resourceprovider"]), "arm") {
		return []config.DroppedShare{gatewayLeftOff(gateway, gatewayAzureReason)}
	}
	if gateway == "" {
		return nil
	}
	var out []config.DroppedShare
	switch strings.TrimSpace(vals["gatewayusagemethod"]) {
	case "1":
		out = setGateway(p, gateway, false)
	case "2":
		out = setGateway(p, gateway, true)
	case "0", "3", "4":
		return []config.DroppedShare{gatewayLeftOff(gateway, gatewayOffReason)}
	default:
		return []config.DroppedShare{gatewayLeftOff(gateway, gatewayNoUsageReason)}
	}
	if p.Gateway == "" {
		return out
	}
	// 0 asks for a second account. Without the key Windows shares the
	// session's.
	if once, ok := rdpFlag(vals["promptcredentialonce"]); ok && !once {
		out = append(out, gatewayAccountLeftOff())
	}
	// 1 is a smart card, 2 the account signed in to Windows and 5 a cookie. A
	// token's value is a secret, so only that there is one is said.
	source := strings.TrimSpace(vals["gatewaycredentialssource"])
	if source == "1" || source == "2" || source == "5" || strings.TrimSpace(vals["gatewayaccesstoken"]) != "" {
		out = append(out, config.DroppedShare{Setting: "gateway sign-in method", Reason: gatewaySignInReason})
	}
	return out
}

// remminaGateway reads a Remmina file's gateway. Any one of a user, a domain
// or a password for it is a separate account, unless base-cred-for-gw says to
// use the session's.
func remminaGateway(p *config.Profile, vals map[string]string) []config.DroppedShare {
	gateway := strings.TrimSpace(vals["gateway_server"])
	if strings.EqualFold(strings.TrimSpace(vals["gwtransp"]), "arm") {
		return []config.DroppedShare{gatewayLeftOff(gateway, gatewayAzureReason)}
	}
	if gateway == "" {
		return nil
	}
	directFirst, _ := keyFileBool(vals["gateway_usage"])
	out := setGateway(p, gateway, directFirst)
	separate := strings.TrimSpace(vals["gateway_username"]+vals["gateway_domain"]+vals[gatewayPasswordSet]) != ""
	if shared, _ := keyFileBool(vals["base-cred-for-gw"]); separate && !shared && p.Gateway != "" {
		out = append(out, gatewayAccountLeftOff())
	}
	return out
}
