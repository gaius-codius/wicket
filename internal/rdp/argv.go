package rdp

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/gaius-codius/wicket/internal/config"
)

// Plan is the arguments for a FreeRDP client. It cannot carry a password:
// the launcher adds that as it hands the arguments over (see argsFrom).
type Plan struct {
	Client string
	Args   []string
}

// BuildPlan builds REQ-016 tokens. No password, no /cert:ignore.
func BuildPlan(p config.Profile) (Plan, error) {
	return BuildCheckedPlan(p, config.CheckedShares{})
}

// BuildCheckedPlan is BuildPlan for a profile whose shares checked covers, so
// they are not read again; see config.ValidateCheckedProfile.
func BuildCheckedPlan(p config.Profile, checked config.CheckedShares) (Plan, error) {
	if err := config.ValidateCheckedProfile(p, checked); err != nil {
		return Plan{}, err
	}
	if strings.ContainsRune(p.Client, '/') || strings.ContainsAny(p.Client, " \t") {
		return Plan{}, ErrClientNotFound
	}
	args := []string{
		"/v:" + p.Host,
		"/u:" + p.User,
	}
	if p.Domain != "" {
		args = append(args, "/d:"+p.Domain)
	}
	if p.Gateway != "" {
		// One argument: FreeRDP keeps only the last /gateway:. g: alone
		// signs in with the session's account and always uses the gateway;
		// it also resets the method, which so comes after it.
		arg := "/gateway:g:" + p.GatewayAddress()
		if p.GatewayDirectFirst {
			arg += ",usage-method:detect"
		}
		args = append(args, arg)
	}
	if p.Admin {
		args = append(args, "/admin")
	}
	if size := strings.TrimSpace(p.Size); size != "" {
		// A hand-edited config can hold padding that validation tolerates;
		// FreeRDP would take the spaces as part of the value. Validation also
		// takes "1920X1080", but FreeRDP splits on a lowercase x only.
		args = append(args, "/size:"+strings.ToLower(size))
	}
	if p.Fullscreen || p.SpansMonitors() {
		args = append(args, "/f")
	}
	if p.SpansMonitors() {
		args = append(args, "/multimon")
		// Never an empty "/monitors:", which FreeRDP refuses.
		if len(p.Monitors) > 0 {
			args = append(args, "/monitors:"+p.Monitors.String())
		}
	}
	if p.DynamicResolution {
		args = append(args, "+dynamic-resolution")
	}
	if p.Scale == 140 || p.Scale == 180 {
		args = append(args, "/scale:"+strconv.Itoa(p.Scale))
	}
	if !p.Clipboard {
		// FreeRDP 3 shares the clipboard by default; only "-clipboard"
		// turns it off.
		args = append(args, "-clipboard")
	}
	switch {
	case p.Printer.All:
		args = append(args, "/printer")
	case p.Printer.Name != "":
		// Never "/printer:" with no name, which FreeRDP reads as all of them.
		args = append(args, "/printer:"+p.Printer.Name)
	}
	switch p.Sound {
	case config.SoundOff:
		// No option: FreeRDP then tells the server to play nothing.
	case config.SoundLocal:
		args = append(args, "/sound")
	case config.SoundRemote:
		// By number: FreeRDP takes words for it only in later releases.
		// Never with /sound, which wins and plays it here.
		args = append(args, "/audio-mode:1")
	}
	if p.Microphone {
		args = append(args, "/microphone")
	}
	if p.ShareHome {
		// FreeRDP finds the home folder itself, as it launches, so no path
		// is put on the command line. Nothing is checked, not even where
		// links in home lead: share_home is consent to all of it, and the
		// README and the form say it reaches / through a link.
		args = append(args, "+home-drive")
	}
	for _, s := range p.Shares {
		arg, err := driveArg(s)
		if err != nil {
			return Plan{}, err
		}
		args = append(args, arg)
	}
	for _, a := range args {
		if strings.HasPrefix(a, "/p:") || strings.HasPrefix(a, "/p") && (len(a) == 2 || a[2] == ':') {
			return Plan{}, fmt.Errorf("password must not appear in argv")
		}
		if strings.Contains(a, "cert:ignore") || a == "/cert:ignore" {
			return Plan{}, fmt.Errorf("must not pass /cert:ignore")
		}
	}
	return Plan{Client: p.Client, Args: args}, nil
}

// driveArg is FreeRDP's /drive:name,path for one shared folder. The path is
// expanded here so ~ in the config becomes a real directory on argv.
func driveArg(s config.Share) (string, error) {
	path, err := config.ExpandPath(s.Path)
	if err != nil {
		return "", err
	}
	name := strings.TrimSpace(s.Name)
	if name == "" {
		name = config.ShareNameFromPath(path)
	}
	return "/drive:" + name + "," + path, nil
}
