package main

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

// extCommand: `cockpit <mode> show` when the cockpit lists "<mode>.backend", else cockpit-<mode> as before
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
	check := func(what, wantExe string, wantPre []string, wantLabel string) {
		t.Helper()
		exe, pre, label := extCommand("improve")
		if exe != wantExe || !reflect.DeepEqual(pre, wantPre) || label != wantLabel {
			t.Errorf("%s: got %q %q %q, want %q %q %q", what, exe, pre, label, wantExe, wantPre, wantLabel)
		}
	}

	check("neither installed", "", nil, "cockpit-improve")
	ci := script("cockpit-improve", "exit 0")
	check("only cockpit-improve", ci, nil, "cockpit-improve")
	script("cockpit", `echo '{"version":"x","features":["recorder.record"]}'`)
	check("a cockpit without the improve module", ci, nil, "cockpit-improve")
	script("cockpit", "exit 2")
	check("a cockpit whose version fails", ci, nil, "cockpit-improve")
	c := script("cockpit", `[ "$1 $2" = "version --json" ] && echo '{"version":"beta","features":["recorder.record","improve.backend","improve.login"]}'`)
	check("a cockpit with the improve module", c, []string{"improve"}, "cockpit improve")
	if err := os.Remove(ci); err != nil {
		t.Fatal(err)
	}
	check("the one binary alone", c, []string{"improve"}, "cockpit improve")
}
