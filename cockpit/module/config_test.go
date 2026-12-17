package module

import (
	"strings"
	"testing"
)

var obj = []byte(`{"type": "object"}`)

// A unit's configuration is refused at registration where two units would answer to one key: a section
// another unit owns, a section or verb twice, a name of the wrong shape, a fragment that is not a JSON object,
// a verb outside the unit's name (ADR-033 section 1.2).
func TestConfig_RefusesWhatWouldBeAmbiguous(t *testing.T) {
	if err := registerT(t, Module{Name: "alpha", Config: Config{Sections: []Section{{Name: "alpha", Schema: obj}}, Verbs: []string{"alpha.go"}}}); err != nil {
		t.Fatal(err)
	}
	for name, c := range map[string]Config{
		"section claimed": {Sections: []Section{{Name: "alpha", Schema: obj}}},
		"section twice":   {Sections: []Section{{Name: "b", Schema: obj}, {Name: "b", Schema: obj}}},
		"section shape":   {Sections: []Section{{Name: "b.c", Schema: obj}}},
		"fragment array":  {Sections: []Section{{Name: "b", Schema: []byte(`[]`)}}},
		"fragment null":   {Sections: []Section{{Name: "b", Schema: []byte(`null`)}}},
		"fragment broken": {Sections: []Section{{Name: "b", Schema: []byte(`{`)}}},
		"fragment empty":  {Sections: []Section{{Name: "b"}}},
		"verb of another": {Verbs: []string{"alpha.go"}},
		"verb unprefixed": {Verbs: []string{"go"}},
		"verb twice":      {Verbs: []string{"beta.go", "beta.go"}},
		"verb two words":  {Verbs: []string{"beta.go.on"}},
	} {
		if err := registerT(t, Module{Name: "beta", Config: c}); err == nil {
			t.Errorf("%s: registered", name)
		}
		if _, err := AddConfig("beta", c); err == nil {
			t.Errorf("%s: added on another port", name)
		}
	}
	if _, err := AddConfig("alpha", Config{Sections: []Section{{Name: "gamma", Schema: obj}}}); err == nil || !strings.Contains(err.Error(), "twice") {
		t.Errorf("a unit's configuration registered twice: %v", err)
	}
}

// Configs lists what the linked units declared, by unit, and a removed registration is gone.
func TestConfigs_ListsTheLinkedUnits(t *testing.T) {
	if err := registerT(t, Module{Name: "zeta", Config: Config{Sections: []Section{{Name: "zeta", Schema: obj}}}}); err != nil {
		t.Fatal(err)
	}
	remove, err := AddConfig("eta", Config{Sections: []Section{{Name: "eta", Schema: obj}}, Verbs: []string{"eta.run"}})
	if err != nil {
		t.Fatal(err)
	}
	var units []string
	for _, u := range Configs() {
		units = append(units, u.Unit)
	}
	if strings.Join(units, ",") != "eta,zeta" {
		t.Errorf("Configs = %v, want eta,zeta", units)
	}
	remove()
	for _, u := range Configs() {
		if u.Unit == "eta" {
			t.Errorf("eta still listed after remove")
		}
	}
	if err := registerT(t, Module{Name: "theta"}); err != nil {
		t.Fatal(err)
	}
	for _, u := range Configs() {
		if u.Unit == "theta" {
			t.Errorf("a module with no configuration is listed")
		}
	}
}
