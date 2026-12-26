package rdp

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/gaius-codius/wicket/internal/config"
)

func TestBuildPlan_Goldens(t *testing.T) {
	t.Parallel()
	cases := []struct {
		file string
		p    config.Profile
	}{
		{
			file: "sdl-freerdp3.argv",
			p: config.Profile{
				Name: "work", Host: "192.168.1.20", User: "jdoe", Domain: "CORP",
				Client: "sdl-freerdp3", Size: "100%", DynamicResolution: true, Scale: 100,
				Clipboard: true,
			},
		},
		{
			file: "xfreerdp3.argv",
			p: config.Profile{
				Name: "lab", Host: "h", User: "u",
				Client: "xfreerdp3", Size: "1920x1080", Fullscreen: true,
				DynamicResolution: true, Scale: 140, Clipboard: true,
			},
		},
		// Validation takes an upper-case X; FreeRDP splits on a lower-case
		// one only.
		{
			file: "xfreerdp3-size-upper.argv",
			p: config.Profile{
				Name: "lab", Host: "h", User: "u",
				Client: "xfreerdp3", Size: "1920X1080", Scale: 100, Clipboard: true,
			},
		},
		// The sharing settings, each away from its default. Both clients
		// take the same syntax for them.
		{
			file: "sdl-freerdp3-sharing.argv",
			p: config.Profile{
				Name: "work", Host: "h", User: "u", Client: "sdl-freerdp3",
				DynamicResolution: true, Scale: 100,
				Multimon: true, Clipboard: false, ShareHome: true,
			},
		},
		{
			file: "xfreerdp3-sharing.argv",
			p: config.Profile{
				Name: "lab", Host: "h", User: "u", Client: "xfreerdp3",
				Fullscreen: true, Scale: 100,
				Multimon: true, Clipboard: false, ShareHome: true,
			},
		},
		// Chosen monitors, one and several. The order is kept: the first is
		// the remote primary.
		{
			file: "sdl-freerdp3-monitor-one.argv",
			p: config.Profile{
				Name: "work", Host: "h", User: "u", Client: "sdl-freerdp3",
				DynamicResolution: true, Scale: 100, Clipboard: true,
				Fullscreen: true, Multimon: true, Monitors: config.Monitors{3},
			},
		},
		{
			file: "sdl-freerdp3-monitors.argv",
			p: config.Profile{
				Name: "work", Host: "h", User: "u", Client: "sdl-freerdp3",
				DynamicResolution: true, Scale: 100, Clipboard: true,
				Fullscreen: true, Multimon: true, Monitors: config.Monitors{4, 3},
			},
		},
		{
			file: "xfreerdp3-monitor-one.argv",
			p: config.Profile{
				Name: "work", Host: "h", User: "u", Client: "xfreerdp3",
				Scale: 100, Clipboard: true,
				Fullscreen: true, Multimon: true, Monitors: config.Monitors{0},
			},
		},
		{
			file: "xfreerdp3-monitors.argv",
			p: config.Profile{
				Name: "work", Host: "h", User: "u", Client: "xfreerdp3",
				Scale: 100, Clipboard: true,
				Fullscreen: true, Multimon: true, Monitors: config.Monitors{1, 0},
			},
		},
		// A gateway, signed in to with the session's account.
		{
			file: "sdl-freerdp3-gateway.argv",
			p: config.Profile{
				Name: "work", Host: "h", User: "u", Domain: "CORP", Client: "sdl-freerdp3",
				DynamicResolution: true, Scale: 100, Clipboard: true,
				Gateway: "gw.example.com:8443", Admin: true,
			},
		},
		{
			file: "xfreerdp3-gateway-direct-first.argv",
			p: config.Profile{
				Name: "work", Host: "h", User: "u", Client: "xfreerdp3",
				DynamicResolution: true, Scale: 100, Clipboard: true,
				Gateway: "gw.example.com", GatewayDirectFirst: true,
			},
		},
		// Both clients take /admin.
		{
			file: "sdl-freerdp3-admin.argv",
			p: config.Profile{
				Name: "work", Host: "h", User: "u", Domain: "CORP", Client: "sdl-freerdp3",
				Size: "1280x720", DynamicResolution: true, Scale: 100, Clipboard: true, Admin: true,
			},
		},
		{
			file: "xfreerdp3-admin.argv",
			p: config.Profile{
				Name: "work", Host: "h", User: "u", Domain: "CORP", Client: "xfreerdp3",
				Size: "1280x720", DynamicResolution: true, Scale: 100, Clipboard: true, Admin: true,
			},
		},
		{
			file: "sdl-freerdp3-printers.argv",
			p: config.Profile{
				Name: "work", Host: "h", User: "u", Client: "sdl-freerdp3",
				DynamicResolution: true, Scale: 100, Clipboard: true, Printer: config.Printer{All: true},
			},
		},
		{
			file: "sdl-freerdp3-printer-named.argv",
			p: config.Profile{
				Name: "work", Host: "h", User: "u", Client: "sdl-freerdp3",
				DynamicResolution: true, Scale: 100, Clipboard: true, Printer: config.Printer{Name: "Front desk"},
			},
		},
		{
			file: "xfreerdp3-printers.argv",
			p: config.Profile{
				Name: "work", Host: "h", User: "u", Client: "xfreerdp3",
				DynamicResolution: true, Scale: 100, Clipboard: true, Printer: config.Printer{All: true},
			},
		},
		{
			file: "xfreerdp3-printer-named.argv",
			p: config.Profile{
				Name: "work", Host: "h", User: "u", Client: "xfreerdp3",
				DynamicResolution: true, Scale: 100, Clipboard: true, Printer: config.Printer{Name: "Front desk"},
			},
		},
		{
			file: "sdl-freerdp3-sound-local.argv",
			p: config.Profile{
				Name: "work", Host: "h", User: "u", Client: "sdl-freerdp3",
				DynamicResolution: true, Scale: 100, Clipboard: true, Sound: config.SoundLocal,
			},
		},
		{
			file: "sdl-freerdp3-sound-remote.argv",
			p: config.Profile{
				Name: "work", Host: "h", User: "u", Client: "sdl-freerdp3",
				DynamicResolution: true, Scale: 100, Clipboard: true, Sound: config.SoundRemote,
			},
		},
		{
			file: "sdl-freerdp3-microphone.argv",
			p: config.Profile{
				Name: "work", Host: "h", User: "u", Client: "sdl-freerdp3",
				DynamicResolution: true, Scale: 100, Clipboard: true, Microphone: true,
			},
		},
		{
			file: "sdl-freerdp3-sound-microphone.argv",
			p: config.Profile{
				Name: "work", Host: "h", User: "u", Client: "sdl-freerdp3",
				DynamicResolution: true, Scale: 100, Clipboard: true, Sound: config.SoundLocal, Microphone: true,
			},
		},
		{
			file: "xfreerdp3-sound-local.argv",
			p: config.Profile{
				Name: "work", Host: "h", User: "u", Client: "xfreerdp3",
				DynamicResolution: true, Scale: 100, Clipboard: true, Sound: config.SoundLocal,
			},
		},
		{
			file: "xfreerdp3-sound-remote.argv",
			p: config.Profile{
				Name: "work", Host: "h", User: "u", Client: "xfreerdp3",
				DynamicResolution: true, Scale: 100, Clipboard: true, Sound: config.SoundRemote,
			},
		},
		{
			file: "xfreerdp3-microphone.argv",
			p: config.Profile{
				Name: "work", Host: "h", User: "u", Client: "xfreerdp3",
				DynamicResolution: true, Scale: 100, Clipboard: true, Microphone: true,
			},
		},
		{
			file: "xfreerdp3-sound-microphone.argv",
			p: config.Profile{
				Name: "work", Host: "h", User: "u", Client: "xfreerdp3",
				DynamicResolution: true, Scale: 100, Clipboard: true, Sound: config.SoundLocal, Microphone: true,
			},
		},
	}
	for _, tc := range cases {
		t.Run(tc.file, func(t *testing.T) {
			t.Parallel()
			plan, err := BuildPlan(tc.p)
			if err != nil {
				t.Fatal(err)
			}
			got := strings.Join(append([]string{plan.Client}, plan.Args...), "\n") + "\n"
			path := filepath.Join("testdata", tc.file)
			want, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			if got != string(want) {
				t.Fatalf("got:\n%s\nwant:\n%s", got, want)
			}
			if strings.Contains(got, "/p:") || strings.Contains(got, "cert:ignore") {
				t.Fatal("forbidden token")
			}
		})
	}
}

func TestBuildPlan_FolderShares(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	a := filepath.Join(dir, "Documents")
	b := filepath.Join(dir, "work stuff")
	if err := os.Mkdir(a, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(b, 0o755); err != nil {
		t.Fatal(err)
	}
	p := config.Profile{
		Name: "work", Host: "h", User: "u", Client: "sdl-freerdp3",
		DynamicResolution: true, Scale: 100, Clipboard: true,
		ShareHome: true,
		Shares: []config.Share{
			{Path: a},
			{Path: b, Name: "projects"},
		},
	}
	plan, err := BuildPlan(p)
	if err != nil {
		t.Fatal(err)
	}
	args := strings.Join(plan.Args, "\n")
	if !strings.Contains(args, "+home-drive") {
		t.Fatalf("missing home-drive:\n%s", args)
	}
	wantDocs := "/drive:Documents," + a
	wantProj := "/drive:projects," + b
	if !strings.Contains(args, wantDocs) || !strings.Contains(args, wantProj) {
		t.Fatalf("got:\n%s\nwant %s and %s", args, wantDocs, wantProj)
	}
	joined := strings.Join(plan.Args, " ")
	i := strings.Index(joined, "+home-drive")
	j := strings.Index(joined, wantDocs)
	k := strings.Index(joined, wantProj)
	if i >= j || j >= k {
		t.Fatalf("order: %v", plan.Args)
	}
	// The shares close the plan: nothing may follow the last drive.
	if last := plan.Args[len(plan.Args)-1]; last != wantProj {
		t.Fatalf("last arg %q, want the last drive %q", last, wantProj)
	}
}
