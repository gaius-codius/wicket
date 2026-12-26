package config

import (
	"net/netip"
	"strings"
	"unicode"
)

// keyGateway names the gateway in the config file and in errors.
const keyGateway = "gateway"

// ValidateGateway refuses a Remote Desktop Gateway host FreeRDP would misread.
// It is stricter than the host's rule because the gateway is one part of a
// FreeRDP option split at commas, quotes and backslashes: a comma could add
// parts to it, and one FreeRDP cannot read turns the gateway off without an
// error, so the session would go straight to the host. Empty is no gateway.
func ValidateGateway(gateway string) error {
	if gateway == "" {
		return nil
	}
	if strings.Contains(gateway, "://") {
		return gatewayError("must be a host name or address, not a URL")
	}
	host, port, bracketed, err := splitGateway(gateway)
	if err != nil {
		return err
	}
	if port != "" {
		// Plain digits only: Atoi would take a sign, and FreeRDP reads a
		// leading 0 as octal, so 0443 would be port 291.
		if err := validatePort(port); err != nil || strings.Trim(port, "0123456789") != "" || port[0] == '0' {
			return gatewayError("port must be a number from 1 to 65535, with no leading 0")
		}
	}
	if bracketed {
		if a, err := netip.ParseAddr(host); err != nil || !a.Is6() || a.Zone() != "" {
			return gatewayError("IPv6 address must be written as [addr] or [addr]:port")
		}
		return nil
	}
	for _, r := range host {
		if !unicode.IsLetter(r) && !unicode.IsDigit(r) && !strings.ContainsRune(".-_", r) {
			return gatewayError("must be a host name or address, with an optional :port")
		}
	}
	return nil
}

func gatewayError(msg string) error { return &FieldError{Field: keyGateway, Msg: msg} }

// splitGateway is the host and port of a gateway written as host, host:port,
// [addr] or [addr]:port. port is empty when there is none.
func splitGateway(gateway string) (host, port string, bracketed bool, err error) {
	if rest, ok := strings.CutPrefix(gateway, "["); ok {
		host, after, ok := strings.Cut(rest, "]")
		port, hasPort := strings.CutPrefix(after, ":")
		if !ok || (after != "" && (!hasPort || port == "")) {
			return "", "", true, gatewayError("IPv6 address must be written as [addr] or [addr]:port")
		}
		return host, port, true, nil
	}
	host, port, hasPort := strings.Cut(gateway, ":")
	switch {
	case strings.Contains(port, ":"):
		return "", "", false, gatewayError("IPv6 address must be written as [addr] or [addr]:port")
	case host == "":
		return "", "", false, gatewayError("host must not be empty")
	case hasPort && port == "":
		return "", "", false, gatewayError("port must be a number from 1 to 65535")
	}
	return host, port, false, nil
}

// GatewayAddress is the gateway as FreeRDP's /gateway:g: takes it. FreeRDP
// reads what follows the last colon as the port and keeps brackets as part of
// the name, so an IPv6 address goes without them and always with a port.
func (p Profile) GatewayAddress() string {
	host, port, bracketed, err := splitGateway(p.Gateway)
	if err != nil || !bracketed {
		return p.Gateway
	}
	if port == "" {
		port = "443"
	}
	return host + ":" + port
}
