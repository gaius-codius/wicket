package tui

import (
	"os"
	"runtime/debug"
	"testing"

	"github.com/gaius-codius/wicket/internal/testutil"
)

func TestMain(m *testing.M) {
	// A Model is about 200 KB and is passed by value, so the size sweeps
	// allocate megabytes for every key they press. Little of it stays in use:
	// collecting less often halves their time for some more memory.
	debug.SetGCPercent(400)
	os.Exit(testutil.Sandbox(m))
}
