package cli

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/kton-protocol/kton-cockpit/cockpit/testrepo"
	"github.com/kton-protocol/kton-cockpit/internal/config"
)

// A configuration's keys against this build (ADR-033 section 1.2, SPEC §5.8): a key nothing declares is
// refused by doctor and warned about once by every other command, which runs; a section or verb of a module
// this build does not link is listed by doctor with module.absent's reason, and loading still succeeds.
func TestConfigSections_DoctorRefusesUnknownKeysAndListsAbsentModules(t *testing.T) {
	r := testrepo.New(t)
	cfgPath := config.ConfigPath(r.Root)
	must(t, config.EditFile(cfgPath, config.Set([]string{"lisen"}, map[string]any{}),
		config.Set([]string{"ray"}, map[string]any{}), config.Set([]string{"verbs", "ray.extract"}, true)))

	out, errOut, code := r.CockpitSplit(t, "doctor")
	if code != exitNotReady {
		t.Fatalf("doctor with an unknown key: exit %d, want %d\n%s%s", code, exitNotReady, out, errOut)
	}
	for _, want := range []string{
		"lisen is no setting of the core or of any module (did you mean listen?)",
		"configured but absent: ray: module ray is not in this build",
		"configured but absent: verbs.ray.extract: module ray is not in this build",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("doctor does not say %q:\n%s", want, out)
		}
	}
	if strings.Contains(errOut, "warning") {
		t.Errorf("doctor warns besides refusing:\n%s", errOut)
	}

	out, errOut, code = r.CockpitSplit(t, "config", "--json")
	if code != 0 {
		t.Fatalf("config with an unknown key and an absent module's section must still run: exit %d\n%s%s", code, out, errOut)
	}
	if n := strings.Count(errOut, "cockpit: warning: cockpit.config.json: lisen is no setting"); n != 1 {
		t.Errorf("want one warning of lisen on stderr, got %d:\n%s", n, errOut)
	}
	if strings.Contains(errOut, "ray") {
		t.Errorf("an absent module's section is warned about outside doctor (it is refused at use):\n%s", errOut)
	}

}

// `cockpit ray` in a build without the ray module is module.absent naming why, not the usage (ADR-033 section 7).
func TestConfigSections_ACatalogModuleNotLinkedIsModuleAbsent(t *testing.T) {
	r := testrepo.New(t)
	out, errOut, code := r.CockpitSplit(t, "ray", "--json")
	if code != 2 {
		t.Fatalf("exit %d, want 2\n%s%s", code, out, errOut)
	}
	var ref struct{ Code, Reason string }
	if err := json.Unmarshal([]byte(out), &ref); err != nil {
		t.Fatalf("not a JSON refusal: %v\n%s", err, out)
	}
	if ref.Code != "module.absent" || !strings.Contains(ref.Reason, "module ray is not in this build") {
		t.Errorf("refusal %+v", ref)
	}
}

// `cockpit config schema` prints this build's schema, and needs no repository.
func TestConfigSections_ConfigSchemaPrintsTheBuildsSchema(t *testing.T) {
	r := testrepo.New(t)
	cmd := r.CockpitCommand(t, "config", "schema")
	cmd.Dir = t.TempDir()
	cmd.Env = append(cmd.Env, "COCKPIT_REPO_DIR=")
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("config schema outside a repository: %v", err)
	}
	var s struct{ Properties map[string]json.RawMessage }
	if err := json.Unmarshal(out, &s); err != nil {
		t.Fatalf("not JSON: %v", err)
	}
	for _, section := range []string{"repo", "verbs", "listen", "index", "shims"} {
		if _, ok := s.Properties[section]; !ok {
			t.Errorf("the schema of this build lacks %s", section)
		}
	}
	if _, ok := s.Properties["ray"]; ok {
		t.Errorf("the schema holds the section of a module no build links")
	}
}
