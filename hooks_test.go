package install_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// runHooksCheck runs scripts/check-shared-hooks.sh with a stub mise, whose
// body stands in for "mise exec -- lefthook dump", and returns its output.
func runHooksCheck(t *testing.T, dump string) (string, error) {
	t.Helper()
	bin := t.TempDir()
	stubs := map[string]string{
		"git":  "pwd\n", // rev-parse --show-toplevel, without needing a clone
		"mise": dump,
	}
	for name, body := range stubs {
		if err := os.WriteFile(filepath.Join(bin, name), []byte("#!/bin/sh\n"+body), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	cmd := exec.CommandContext(t.Context(), "./scripts/check-shared-hooks.sh")
	cmd.Env = append(os.Environ(), "PATH="+bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	out, err := cmd.CombinedOutput()
	return string(out), err
}

const (
	dumpSharedJob = "echo '      run: ./scripts/lint-packages.sh {staged_files}'\n"
	notLoaded     = "The shared Go hooks are not loaded in this clone or worktree"
)

// The dump goes on for longer than a pipe holds after the line the check
// looks for, so a reader that stops at the match kills it with SIGPIPE.
func TestSharedHooksCheckReadsWholeDump(t *testing.T) {
	out, err := runHooksCheck(t, dumpSharedJob+"head -c 1000000 /dev/zero | tr '\\0' 'x' || exit 1\n")
	if err != nil {
		t.Errorf("check failed with the shared hooks loaded: %v\n%s", err, out)
	}
}

func TestSharedHooksCheckRefusesMissingHooks(t *testing.T) {
	out, err := runHooksCheck(t, "echo '      run: ./scripts/check-shared-hooks.sh'\n")
	if err == nil {
		t.Error("check passed without the shared hooks")
	}
	if !strings.Contains(out, notLoaded) {
		t.Errorf("output = %q, want it to contain %q", out, notLoaded)
	}
}

// A dump that fails proves nothing, whatever it printed first, and must not
// be reported as missing hooks.
func TestSharedHooksCheckReportsFailedDump(t *testing.T) {
	out, err := runHooksCheck(t, dumpSharedJob+"echo 'bad config' >&2\nexit 3\n")
	if err == nil {
		t.Error("check passed although lefthook dump failed")
	}
	for _, want := range []string{"bad config", "lefthook dump failed"} {
		if !strings.Contains(out, want) {
			t.Errorf("output = %q, want it to contain %q", out, want)
		}
	}
	if strings.Contains(out, notLoaded) {
		t.Errorf("output = %q, blames missing hooks for a failed dump", out)
	}
}
