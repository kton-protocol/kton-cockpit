package config

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"

	"github.com/kton-protocol/kton-cockpit/cockpit/module"
)

var zz = []module.UnitConfig{{Unit: "zz", Config: module.Config{
	Sections: []module.Section{{Name: "zz", Schema: []byte(`{"type": "object", "additionalProperties": false}`)}},
	Verbs:    []string{"zz.go"},
}}}

// The schema of a build is the core's plus each linked unit's sections and verbs (ADR-033 section 1.2, SPEC §5).
func TestSchema_IsTheCoresPlusTheLinkedUnits(t *testing.T) {
	core, err := schemaOf(nil)
	if err != nil {
		t.Fatal(err)
	}
	b, err := schemaOf(zz)
	if err != nil {
		t.Fatal(err)
	}
	var s struct {
		Properties map[string]struct {
			Properties map[string]struct{ Type any }
		}
	}
	if err := json.Unmarshal(b, &s); err != nil {
		t.Fatal(err)
	}
	if _, ok := s.Properties["zz"]; !ok {
		t.Errorf("the unit's section is not in the schema of a build that links it")
	}
	if v := s.Properties["verbs"].Properties["zz.go"]; v.Type != any("boolean") {
		t.Errorf("the unit's verb is not a boolean under verbs: %+v", v)
	}
	if bytes.Contains(core, []byte(`"zz"`)) {
		t.Errorf("the core's schema holds a unit's section")
	}
	for _, section := range []string{"listen", "index", "query", "anchor", "material", "shims"} {
		if bytes.Contains(core, []byte(`"`+section+`": {`)) {
			t.Errorf("the core's schema still holds the module section %s", section)
		}
	}
}

// A unit cannot take a key the core has: one key, one owner.
func TestSchema_RefusesAUnitTakingACoreKey(t *testing.T) {
	for name, u := range map[string]module.UnitConfig{
		"section": {Unit: "zz", Config: module.Config{Sections: []module.Section{{Name: "persist", Schema: []byte(`{}`)}}}},
		"verb":    {Unit: "zz", Config: module.Config{Verbs: []string{"say"}}},
	} {
		if _, err := schemaOf([]module.UnitConfig{u}); err == nil || !strings.Contains(err.Error(), "the core's") {
			t.Errorf("%s: want the core's key refused, got %v", name, err)
		}
	}
}

const coreOnly = `"repo": {}, "claims": {}, "trust": {}, "reproduction": {}`

// A section or verb of a catalog module this binary does not link is absent, with module.absent's reason; the
// same keys in a build that links the module are not (ADR-033 sections 1.2 and 7).
func TestCheckKeys_SectionOfAModuleNotInTheBuildIsAbsent(t *testing.T) {
	cfg := []byte(`{` + coreOnly + `, "verbs": {"publish": true, "say": true, "ask": true, "ray.extract": true}, "listen": {"rules": []}}`)
	k := checkKeys(cfg, nil)
	if len(k.Unknown) != 0 {
		t.Errorf("unknown: %+v", k.Unknown)
	}
	if len(k.Absent) != 2 {
		t.Fatalf("absent: %+v, want verbs.ray.extract and listen", k.Absent)
	}
	got := map[string]Absent{}
	for _, a := range k.Absent {
		got[a.Key] = a
	}
	l := got["listen"]
	if l.Module != "listen" || !strings.Contains(l.Reason, "module listen is not in this build") ||
		!strings.Contains(l.Reason, "lanes") || !strings.Contains(l.Reason, "cockpit build --with listen") {
		t.Errorf("listen: %+v", l)
	}
	if r := got["verbs.ray.extract"]; r.Module != "ray" || !strings.Contains(r.Reason, "module ray is not in this build") {
		t.Errorf("ray.extract: %+v", r)
	}

	linked := []module.UnitConfig{{Unit: "listen", Config: module.Config{Sections: []module.Section{{Name: "listen", Schema: []byte(`{}`)}}}}}
	if k := checkKeys([]byte(`{`+coreOnly+`, "listen": {}}`), linked); len(k.Absent)+len(k.Unknown) != 0 {
		t.Errorf("a linked module's section is reported: %+v", k)
	}
	if k := checkKeys([]byte(`{`+coreOnly+`, "zz": {}, "verbs": {"zz.go": true}}`), zz); len(k.Absent)+len(k.Unknown) != 0 {
		t.Errorf("a linked unit outside the catalog is reported: %+v", k)
	}
}

// A key nothing declares is unknown, with the known key it is nearest to (ADR-033 section 1.2: refused by
// doctor, warned about elsewhere). The core's own keys are neither absent nor unknown.
func TestCheckKeys_AKeyNothingDeclaresIsUnknown(t *testing.T) {
	k := checkKeys([]byte(`{`+coreOnly+`, "verbs": {"pubish": true}, "lisen": {}, "persist": {}, "zzzzzzzzzzzz": 1}`), nil)
	if len(k.Absent) != 0 {
		t.Errorf("absent: %+v", k.Absent)
	}
	want := map[string]string{"verbs.pubish": "verbs.publish", "lisen": "listen", "zzzzzzzzzzzz": ""}
	if len(k.Unknown) != len(want) {
		t.Fatalf("unknown: %+v, want %v", k.Unknown, want)
	}
	for _, u := range k.Unknown {
		if n, ok := want[u.Key]; !ok || n != u.Nearest {
			t.Errorf("unknown %+v, want nearest %q", u, n)
		}
	}
	if !strings.Contains(Unknown{Key: "lisen", Nearest: "listen"}.Text(), "lisen is no setting of the core or of any module (did you mean listen?)") {
		t.Errorf("text: %s", Unknown{Key: "lisen", Nearest: "listen"}.Text())
	}
}

// Load warns once per file of a key nothing declares, and only where the command line asked for it.
func TestWarnUnknown_OncePerKey(t *testing.T) {
	var w bytes.Buffer
	Warnings = &w
	defer func() { Warnings = nil }()
	b := []byte(`{` + coreOnly + `, "lisen": {}}`)
	warnUnknown("/x/warn-once.json", b)
	warnUnknown("/x/warn-once.json", b)
	if n := strings.Count(w.String(), "lisen is no setting"); n != 1 {
		t.Errorf("warned %d times: %q", n, w.String())
	}
}

// A module's verbs enter the verbs ceiling through its own configuration (ADR-036 section 2): read into
// Modules, off unless true, written back whole.
func TestVerbs_ModuleVerbsAreOffUnlessTrue(t *testing.T) {
	var v Verbs
	if err := json.Unmarshal([]byte(`{"publish": true, "say": false, "ask": true, "ray.extract": true, "ray.export": false}`), &v); err != nil {
		t.Fatal(err)
	}
	for name, want := range map[string]bool{"publish": true, "say": false, "ask": true, "identity": false,
		"ray.extract": true, "ray.export": false, "ray.install": false} {
		if v.On(name) != want {
			t.Errorf("%s on = %v, want %v", name, v.On(name), want)
		}
	}
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	var back Verbs
	if err := json.Unmarshal(b, &back); err != nil || !back.On("ray.extract") || back.On("ray.export") || !back.Publish {
		t.Errorf("round trip %s: %+v %v", b, back, err)
	}
	if err := json.Unmarshal([]byte(`{"publish": true, "say": true, "ask": true, "ray.extract": "yes"}`), &v); err == nil {
		t.Errorf("a module verb that is not true or false was taken")
	}
}
