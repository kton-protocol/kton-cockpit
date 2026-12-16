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
	if string(got) != "config\nclaims.allowedModules\n[\"push\",\"recorder\"]\nconfig\nclaims.allowedTemplates\n"+allowedPlus(raw.Claims.AllowedTemplates, "based-on", "note", "reviews", "describes", "rationale", "differs")+"\n" {
		t.Errorf("cockpit called with %q", got)
	}
	if !strings.HasPrefix(out, "recorder admitted in .kton/cockpit.config.json, so publish signs what results are based on") {
		t.Errorf("said %q", out)
	}
	raw.Claims.AllowedModules = []string{"push", "recorder"}
	raw.Claims.AllowedTemplates = append(raw.Claims.AllowedTemplates, "based-on", "note", "reviews", "describes", "rationale", "differs")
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
	if a.Template != ".kton/templates/based-on.json" || !a.BasedOn || !strings.Contains(a.Says, "based-on, note, reviews, describes, rationale and differs added") {
		t.Fatalf("answer %+v", a)
	}
	// in git it says which files to commit, and how (beta: "commit it" alone left testers guessing)
	if !strings.Contains(a.Says, "git add .kton/cockpit.config.json .kton/templates/based-on.json .kton/templates/note.json .kton/templates/reviews.json .kton/templates/differs.json && git commit") {
		t.Fatalf("the answer does not say what to commit: %q", a.Says)
	}
	tpl := filepath.Join(r.Root, ".kton", "templates", "based-on.json")
	if b, _ := os.ReadFile(tpl); string(b) != string(basedOnTemplate) {
		t.Fatalf("template file: %q", b)
	}
	if !slices.Contains(r.Config(t).Raw.Claims.AllowedTemplates, "based-on") || !slices.Contains(r.Config(t).Raw.Claims.AllowedTemplates, "differs") {
		t.Fatal("based-on or differs not allowed")
	}
	if b, _ := os.ReadFile(filepath.Join(r.Root, ".kton", "templates", "differs.json")); string(b) != string(differsTemplate) {
		t.Fatalf("differs template file: %q", b)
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

// A project set up without the describes and rationale templates (neither allowed nor written): check-in with a
// description refuses before it writes anything and names record on; record on writes and allows both, and lists
// them in its git add; then check-in signs the description and rationale.
func TestRecordOnLetsCheckInSignDescriptions(t *testing.T) {
	self := theCockpit(t)
	r, _ := checkInRepo(t)
	raw := r.Config(t).Raw
	raw.Claims.AllowedTemplates = slices.DeleteFunc(raw.Claims.AllowedTemplates, func(s string) bool { return s == "describes" || s == "rationale" })
	r.WriteConfig(t, raw)
	for _, n := range []string{"describes", "rationale"} {
		os.Remove(filepath.Join(r.Root, ".kton", "templates", n+".json"))
	}
	r.Git(t, "add", "-A")
	r.Git(t, "-c", "user.name=user-a", "-c", "user.email=user-a@example.invalid", "commit", "-q", "-m", "set up without them")
	ctx := context.Background()
	head := r.HeadSHA(t)
	args := []string{"figures/gof.txt", "--describe", "R/04_gof.R=goodness of fit", "--rationale", "R/04_gof.R=to see the fit"}
	err := cmdCheckIn(ctx, args)
	if err == nil || !strings.Contains(err.Error(), "describes and rationale templates") || !strings.Contains(err.Error(), "cockpit recorder record on") {
		t.Fatalf("check-in without the templates: %v", err)
	}
	if r.HeadSHA(t) != head {
		t.Fatal("a refused check-in wrote a commit")
	}
	cockpitBinary = func() (string, error) { return self, nil }
	t.Cleanup(func() { cockpitBinary = os.Executable })
	var a recordOnAnswer
	out := capture(t, func() error { return cmdRecord(ctx, []string{"on", "--json"}) })
	if err := json.Unmarshal([]byte(out), &a); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	if !slices.Contains(a.Allowed, "describes") || !slices.Contains(a.Allowed, "rationale") ||
		!strings.Contains(a.Says, ".kton/templates/describes.json .kton/templates/rationale.json .kton/templates/differs.json && git commit") {
		t.Fatalf("record on: %+v", a)
	}
	if b, _ := os.ReadFile(filepath.Join(r.Root, ".kton", "templates", "describes.json")); string(b) != string(describesTemplate) {
		t.Fatalf("describes template: %q", b)
	}
	capture(t, func() error { return cmdCheckIn(ctx, args) })
	log := r.Git(t, "log", "--format=%B", head+"..HEAD")
	if !strings.Contains(log, "goodness of fit") {
		t.Fatalf("no step commit with the description:\n%s", log)
	}
	if after := checkInJSON(t, "figures/gof.txt"); len(after.New) != 0 {
		t.Errorf("after the check-in: new %+v", after.New)
	}
}

// The recorder's describes and rationale templates are the core's (cockpit init's skeleton) while both exist here.
func TestTheRecordersTemplatesEqualTheCores(t *testing.T) {
	for _, n := range []string{"describes", "rationale"} {
		core, err := os.ReadFile(filepath.Join("..", "..", "cockpit", "cli", "skeleton", "templates", n+".json"))
		if os.IsNotExist(err) {
			t.Skipf("the core's %s template is gone: the recorder's stands alone", n)
		}
		if err != nil {
			t.Fatal(err)
		}
		mine, _ := os.ReadFile(filepath.Join("templates", n+".json"))
		if string(core) != string(mine) {
			t.Errorf("templates/%s.json differs from cockpit/cli/skeleton/templates/%s.json; bring them in step", n, n)
		}
	}
}

// The recorder's differs template is steps@1's (packages/steps, ADR-037 section 4) byte for byte, so a project
// that has it from record on signs the same claims as one with steps@1 installed.
func TestTheRecordersDiffersIsTheStepsPackages(t *testing.T) {
	pkg, err := os.ReadFile(filepath.Join("..", "..", "packages", "steps", "templates", "differs.json"))
	if os.IsNotExist(err) {
		t.Skip("packages/steps is gone: the recorder's differs stands alone")
	}
	if err != nil {
		t.Fatal(err)
	}
	if string(pkg) != string(differsTemplate) {
		t.Error("templates/differs.json differs from packages/steps/templates/differs.json; bring them in step")
	}
}

// A project that allows differs already (steps@1 installed brings it) gets no second differs template from record
// on; a second record on adds nothing and names nothing to commit.
func TestRecordOnLeavesAnAllowedDiffersToItsPackage(t *testing.T) {
	self := theCockpit(t)
	r := testrepo.New(t)
	r.Use(t)
	t.Chdir(r.Root)
	raw := r.Config(t).Raw
	raw.Claims.AllowedTemplates = append(raw.Claims.AllowedTemplates, "differs")
	r.WriteConfig(t, raw)
	cockpitBinary = func() (string, error) { return self, nil }
	t.Cleanup(func() { cockpitBinary = os.Executable })
	ctx := context.Background()
	var a recordOnAnswer
	out := capture(t, func() error { return cmdRecord(ctx, []string{"on", "--json"}) })
	if err := json.Unmarshal([]byte(out), &a); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	if slices.Contains(a.Allowed, "differs") || slices.Contains(a.Templates, ".kton/templates/differs.json") || strings.Contains(a.Says, "differs.json") {
		t.Fatalf("record on with differs allowed: %+v", a)
	}
	if _, err := os.Stat(filepath.Join(r.Root, ".kton", "templates", "differs.json")); err == nil {
		t.Fatal("record on wrote a differs template beside the allowed one")
	}
	a = recordOnAnswer{}
	out = capture(t, func() error { return cmdRecord(ctx, []string{"on", "--json"}) })
	if err := json.Unmarshal([]byte(out), &a); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	if a.Admitted || len(a.Templates) != 0 || len(a.Allowed) != 0 || strings.Contains(a.Says, "commit") {
		t.Fatalf("second time: %+v", a)
	}
}
