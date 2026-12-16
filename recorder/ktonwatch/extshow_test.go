package ktonwatch

import (
	"os"
	"path/filepath"
	"testing"
)

// extCommand: plain `cockpit show` when the cockpit lists "<mode>.backend", else cockpit-<mode> show as before
func TestExtCommand(t *testing.T) {
	home := t.TempDir()
	bin := filepath.Join(home, ".local", "bin")
	if err := os.MkdirAll(bin, 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", home)
	t.Setenv("PATH", t.TempDir()) // nothing on PATH
	script := func(name, body string) string {
		p := filepath.Join(bin, name)
		if err := os.WriteFile(p, []byte("#!/bin/sh\n"+body+"\n"), 0o755); err != nil {
			t.Fatal(err)
		}
		return p
	}
	check := func(what, wantExe, wantLabel string) {
		t.Helper()
		exe, label := extCommand("improve")
		if exe != wantExe || label != wantLabel {
			t.Errorf("%s: got %q %q, want %q %q", what, exe, label, wantExe, wantLabel)
		}
	}

	check("neither installed", "", "cockpit-improve")
	ci := script("cockpit-improve", "exit 0")
	check("only cockpit-improve", ci, "cockpit-improve")
	script("cockpit", `echo '{"version":"x","features":["recorder.record"]}'`)
	check("a cockpit without the improve backend", ci, "cockpit-improve")
	script("cockpit", "exit 2")
	check("a cockpit whose version fails", ci, "cockpit-improve")
	c := script("cockpit", `[ "$1 $2" = "version --json" ] && echo '{"version":"beta","features":["recorder.record","improve.backend","improve.login"]}'`)
	check("a cockpit with the improve backend: cockpit show", c, "cockpit")
	if err := os.Remove(ci); err != nil {
		t.Fatal(err)
	}
	check("the one binary alone", c, "cockpit")
}
