package recordermod

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/kton-protocol/kton-cockpit/cockpit/testrepo"
)

// record on admits the recorder through the core's own `cockpit config`, adding it to what is admitted, and
// says so; admitted already, it changes nothing and says that.
func TestRecordOnAdmitsTheRecorderThroughCockpitConfig(t *testing.T) {
	r := testrepo.New(t)
	r.Use(t)
	t.Chdir(r.Root)
	raw := r.Config(t).Raw
	raw.Claims.AllowedModules = []string{"push"}
	r.WriteConfig(t, raw)
	argsFile := filepath.Join(t.TempDir(), "args")
	stand := filepath.Join(t.TempDir(), "cockpit")
	if err := os.WriteFile(stand, []byte("#!/bin/sh\nprintf '%s\\n' \"$@\" > "+argsFile+"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	was := cockpitBinary
	cockpitBinary = func() (string, error) { return stand, nil }
	t.Cleanup(func() { cockpitBinary = was })
	out := capture(t, func() error { return cmdRecord(context.Background(), []string{"on"}) })
	got, _ := os.ReadFile(argsFile)
	if string(got) != "config\nclaims.allowedModules\n[\"push\",\"recorder\"]\n" {
		t.Errorf("cockpit called with %q", got)
	}
	if !strings.HasPrefix(out, "recorder admitted in .kton/cockpit.config.json, so publish signs what results are based on") {
		t.Errorf("said %q", out)
	}
	raw.Claims.AllowedModules = []string{"push", "recorder"}
	r.WriteConfig(t, raw)
	os.Remove(argsFile)
	out = capture(t, func() error { return cmdRecord(context.Background(), []string{"on"}) })
	if _, err := os.Stat(argsFile); err == nil || !strings.HasPrefix(out, "recorder already admitted") {
		t.Errorf("admitted already: called cockpit (%v) or said %q", err == nil, out)
	}
}
