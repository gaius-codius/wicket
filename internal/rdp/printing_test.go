package rdp

import (
	"errors"
	"os"
	"path/filepath"
	"syscall"
	"testing"

	"github.com/gaius-codius/wicket/internal/config"
)

// printingClient puts a client called name on PATH that answers /buildconfig
// with config, and anything else with nothing.
func printingClient(t *testing.T, name, config string) {
	t.Helper()
	dir := t.TempDir()
	script := "#!/bin/sh\n[ \"$1\" = /buildconfig ] && echo '" + config + "'\nexit 0\n"
	if err := os.WriteFile(filepath.Join(dir, name), []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir)
}

func TestLacksPrinting_BuildConfig(t *testing.T) {
	for out, want := range map[string]bool{
		"Build configuration: WITH_CLIENT=ON WITH_CUPS=OFF WITH_X11=ON": true,
		"WITH_CUPS=0":                      true,
		"WITH_CUPS=ON":                     false,
		"WITH_CUPS_EXTRA=OFF WITH_CUPS=ON": false,
		"NOT_WITH_CUPS=OFF":                false,
		"WITH_X11=ON":                      false,
		"":                                 false,
	} {
		printingClient(t, ClientX11, out)
		p := config.Profile{Client: ClientX11, Printer: config.Printer{All: true}}
		if got := (&Launcher{}).LacksPrinting(t.Context(), p, Outcome{Client: ClientX11}); got != want {
			t.Errorf("%q: %v, want %v", out, got, want)
		}
	}
}

// Only a session the printer could have ended is put down to it.
func TestLacksPrinting_OnlyWhenThePrinterMayBeToBlame(t *testing.T) {
	for _, name := range []string{ClientSDL, ClientX11, "myrdp"} {
		printingClient(t, name, "WITH_CUPS=OFF")
		all := config.Printer{All: true}
		for _, tc := range []struct {
			what    string
			printer config.Printer
			o       Outcome
			want    bool
		}{
			{"plain end", all, Outcome{}, true},
			{"one printer", config.Printer{Name: "Office"}, Outcome{}, true},
			{"ended by the server", all, Outcome{ExitCode: 12}, true},
			{"lost, as the SDL client before 3.33 says it", all, Outcome{ExitCode: 131}, name == ClientSDL},
			{"no printer", config.Printer{}, Outcome{}, false},
			{"never connected", all, Outcome{ExitCode: 140}, false},
			{"never started", all, Outcome{StartErr: errors.New("no")}, false},
			{"killed", all, Outcome{Signaled: true}, false},
			{"stopped by wicket", all, Outcome{Stopped: syscall.SIGTERM}, false},
		} {
			tc.o.Client = name
			p := config.Profile{Client: name, Printer: tc.printer}
			want := tc.want && name != "myrdp"
			if got := (&Launcher{}).LacksPrinting(t.Context(), p, tc.o); got != want {
				t.Errorf("%s, %s: %v, want %v", name, tc.what, got, want)
			}
		}
	}
}
