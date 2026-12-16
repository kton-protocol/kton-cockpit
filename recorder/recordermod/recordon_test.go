package recordermod

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/kton-protocol/kton-cockpit/cockpit"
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
	if err := os.WriteFile(stand, []byte("#!/bin/sh\nprintf '%s\\n' \"$@\" >> "+argsFile+"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	was := cockpitBinary
	cockpitBinary = func() (string, error) { return stand, nil }
	t.Cleanup(func() { cockpitBinary = was })
	out := capture(t, func() error { return cmdRecord(context.Background(), []string{"on"}) })
	got, _ := os.ReadFile(argsFile)
	if string(got) != "config\nclaims.allowedModules\n[\"push\",\"recorder\"]\nconfig\nclaims.allowedTemplates\n"+allowedPlus(raw.Claims.AllowedTemplates, "based-on", "note", "reviews")+"\n" {
		t.Errorf("cockpit called with %q", got)
	}
	if !strings.HasPrefix(out, "recorder admitted in .kton/cockpit.config.json, so publish signs what results are based on") {
		t.Errorf("said %q", out)
	}
	raw.Claims.AllowedModules = []string{"push", "recorder"}
	raw.Claims.AllowedTemplates = append(raw.Claims.AllowedTemplates, "based-on", "note", "reviews")
	r.WriteConfig(t, raw)
	os.Remove(argsFile)
	out = capture(t, func() error { return cmdRecord(context.Background(), []string{"on"}) })
	if _, err := os.Stat(argsFile); err == nil || !strings.HasPrefix(out, "recorder already admitted") {
		t.Errorf("admitted already: called cockpit (%v) or said %q", err == nil, out)
	}
}

func allowedPlus(have []string, add ...string) string {
	b, _ := json.Marshal(append(append([]string{}, have...), add...))
	return string(b)
}

// MH 15.12.: record on adds the based-on template and allows based-on, so the story editor's link for a new
// version can be signed; with the real cockpit, then a based-on say works. A project's own template is kept.
func TestRecordOnAddsTheBasedOnTemplate(t *testing.T) {
	self := theCockpit(t) // built from here, before the chdir
	r := testrepo.New(t)
	r.Use(t)
	t.Chdir(r.Root)
	cockpitBinary = func() (string, error) { return self, nil }
	t.Cleanup(func() { cockpitBinary = os.Executable })
	ctx := context.Background()
	var a recordOnAnswer
	out := capture(t, func() error { return cmdRecord(ctx, []string{"on", "--json"}) })
	if err := json.Unmarshal([]byte(out), &a); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	if a.Template != ".kton/templates/based-on.json" || !a.BasedOn || !strings.Contains(a.Says, "based-on, note and reviews added") {
		t.Fatalf("answer %+v", a)
	}
	// in git it says which files to commit, and how (beta: "commit it" alone left testers guessing)
	if !strings.Contains(a.Says, "git add .kton/cockpit.config.json .kton/templates/based-on.json .kton/templates/note.json .kton/templates/reviews.json && git commit") {
		t.Fatalf("the answer does not say what to commit: %q", a.Says)
	}
	tpl := filepath.Join(r.Root, ".kton", "templates", "based-on.json")
	if b, _ := os.ReadFile(tpl); string(b) != string(basedOnTemplate) {
		t.Fatalf("template file: %q", b)
	}
	if !slices.Contains(r.Config(t).Raw.Claims.AllowedTemplates, "based-on") {
		t.Fatal("based-on not allowed")
	}
	r.Write(t, "out/a.txt", "one\n")
	old := author(t, r, nil, []string{"out/a.txt"}, "python a.py")
	r.Write(t, "out/a.txt", "two\n")
	now := author(t, r, nil, []string{"out/a.txt"}, "python a.py")
	c, err := cockpit.Open(ctx, cockpit.Start{Dir: r.Root})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := c.Say(ctx, cockpit.SayRequest{Subject: now, Template: "based-on", Fields: map[string]string{"based-on": old}}); err != nil {
		t.Fatalf("say based-on after record on: %v", err)
	}
	c.Close()
	// again: nothing to add, and a project's own template stays
	if err := os.WriteFile(tpl, []byte(`{"name":"based-on","mine":true}`), 0o644); err != nil {
		t.Fatal(err)
	}
	a = recordOnAnswer{}
	out = capture(t, func() error { return cmdRecord(ctx, []string{"on", "--json"}) })
	if err := json.Unmarshal([]byte(out), &a); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	if a.Template != "" || a.BasedOn || a.Admitted || strings.Contains(a.Says, "commit") {
		t.Fatalf("second time: %+v", a)
	}
	if b, _ := os.ReadFile(tpl); !strings.Contains(string(b), "mine") {
		t.Fatal("record on replaced the project's own template")
	}
}
