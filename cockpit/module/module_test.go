package module

import (
	"context"
	"slices"
	"strings"
	"testing"
	"testing/fstest"
)

func noop(context.Context, []string) error { return nil }

// registerT registers m for the length of one test.
func registerT(t *testing.T, m Module) error {
	t.Helper()
	err := register(m)
	if err == nil {
		t.Cleanup(func() {
			mu.Lock()
			delete(modules, m.Name)
			mu.Unlock()
			cmu.Lock()
			delete(configs, m.Name)
			cmu.Unlock()
		})
	}
	return err
}

// The door refuses what would make two things answer to one name: a core command, a module twice, a
// command twice, a profile claimed by two modules, and words that are neither templates nor queries
// (ADR-015 section 1).
func TestRegister_RefusesWhatWouldBeAmbiguous(t *testing.T) {
	if err := registerT(t, Module{Name: "alpha", Profiles: []string{"https://kton.dev/profile/x"},
		Commands: []Command{{Name: "go", Run: noop}}}); err != nil {
		t.Fatal(err)
	}
	for name, m := range map[string]Module{
		"core command":    {Name: "install"},
		"taken twice":     {Name: "alpha"},
		"empty name":      {Name: ""},
		"command twice":   {Name: "beta", Commands: []Command{{Name: "a", Run: noop}, {Name: "a", Run: noop}}},
		"command no run":  {Name: "beta", Commands: []Command{{Name: "a"}}},
		"core method":     {Name: "beta", Methods: map[string]Method{"say": {}}},
		"profile claimed": {Name: "beta", Profiles: []string{"https://kton.dev/profile/x"}},
		"stray word":      {Name: "beta", Words: fstest.MapFS{"notes.txt": {Data: []byte("x")}}},
		"wrong suffix":    {Name: "beta", Words: fstest.MapFS{"queries/q.sparql": {Data: []byte("x")}}},
	} {
		if err := registerT(t, m); err == nil {
			t.Errorf("%s: registered, want a refusal", name)
		}
	}
	if m, ok := ForProfile("https://kton.dev/profile/x"); !ok || m.Name != "alpha" {
		t.Errorf("ForProfile = %q %v, want alpha", m.Name, ok)
	}
	if _, ok := ForProfile("https://kton.dev/profile/y"); ok {
		t.Error("an unclaimed profile has a module")
	}
	defer func() {
		if r := recover(); r == nil || !strings.Contains(r.(string), "core command") {
			t.Errorf("Register of a core command name should panic, got %v", r)
		}
	}()
	Register(Module{Name: "doctor"})
}

// Words are read by kind and named by file: templates/<name>.json, queries/<name>.rq.
func TestWords_ByKindAndName(t *testing.T) {
	m := Module{Name: "gamma", Words: fstest.MapFS{
		"templates/schedules.json": {Data: []byte(`{"name":"schedules"}`)},
		"queries/jobs-in-force.rq": {Data: []byte("SELECT * WHERE { ?s ?p ?o }")},
	}}
	if err := registerT(t, m); err != nil {
		t.Fatal(err)
	}
	got, _ := Lookup("gamma")
	ts, err := got.Templates()
	if err != nil || string(ts["schedules"]) != `{"name":"schedules"}` || len(ts) != 1 {
		t.Errorf("templates = %v %v", ts, err)
	}
	qs, err := got.Queries()
	if err != nil || len(qs) != 1 || qs["jobs-in-force"] == nil {
		t.Errorf("queries = %v %v", qs, err)
	}
}

// A module's feature words are listed after the core's, so a word must name one thing: a word the core
// lists or another module declares is refused naming both, and so is a word that is not lowercase and dotted
// or is declared twice (SPEC §6).
func TestRegister_RefusesAFeatureWordTakenOrMalformed(t *testing.T) {
	if err := registerT(t, Module{Name: "feat-a", Features: []string{"feat-a.open"}}); err != nil {
		t.Fatal(err)
	}
	for name, c := range map[string]struct {
		m    Module
		want []string
	}{
		"the core's":      {Module{Name: "feat-b", Features: []string{"say.batch"}}, []string{"say.batch", "the core", `"feat-b"`}},
		"another's":       {Module{Name: "feat-b", Features: []string{"feat-a.open"}}, []string{"feat-a.open", `"feat-a"`, `"feat-b"`}},
		"declared twice":  {Module{Name: "feat-b", Features: []string{"feat-b.x", "feat-b.x"}}, []string{"feat-b.x", "twice"}},
		"upper case":      {Module{Name: "feat-b", Features: []string{"Session.open"}}, []string{`"Session.open"`, "not a feature word"}},
		"a space":         {Module{Name: "feat-b", Features: []string{"session open"}}, []string{"not a feature word"}},
		"empty":           {Module{Name: "feat-b", Features: []string{""}}, []string{"not a feature word"}},
		"a leading dot":   {Module{Name: "feat-b", Features: []string{".open"}}, []string{"not a feature word"}},
		"a trailing dot":  {Module{Name: "feat-b", Features: []string{"session."}}, []string{"not a feature word"}},
		"an underscore":   {Module{Name: "feat-b", Features: []string{"session_open"}}, []string{"not a feature word"}},
		"a leading digit": {Module{Name: "feat-b", Features: []string{"1session"}}, []string{"not a feature word"}},
	} {
		err := registerT(t, c.m)
		if err == nil {
			t.Errorf("%s: registered, want a refusal", name)
			continue
		}
		for _, w := range c.want {
			if !strings.Contains(err.Error(), w) {
				t.Errorf("%s: the refusal %q does not name %s", name, err, w)
			}
		}
	}
	if _, ok := Lookup("feat-b"); ok {
		t.Error("a refused module is registered")
	}
	for _, w := range []string{"session.open", "say.stored-fields", "a1.b-2.c"} {
		if !ValidFeature(w) {
			t.Errorf("ValidFeature(%q) = false", w)
		}
	}
	defer func() {
		if r := recover(); r == nil || !strings.Contains(r.(string), "the core") {
			t.Errorf("Register of a core feature word should panic, got %v", r)
		}
	}()
	Register(Module{Name: "feat-c", Features: []string{"identity"}})
}

// Features lists the modules by name and each module's words as it declared them, and keeps a copy: a
// caller that changes its Module's slice after registering changes nothing.
func TestFeatures_ModulesByNameWordsAsDeclared(t *testing.T) {
	zeta := []string{"zeta.second", "zeta.first"}
	for _, m := range []Module{{Name: "feat-zeta", Features: zeta}, {Name: "feat-eta", Features: []string{"eta.only"}}, {Name: "feat-none"}} {
		if err := registerT(t, m); err != nil {
			t.Fatal(err)
		}
	}
	zeta[0] = "zeta.changed"
	var got []string
	for _, f := range Features() {
		if strings.HasPrefix(f, "zeta.") || strings.HasPrefix(f, "eta.") {
			got = append(got, f)
		}
	}
	if want := []string{"eta.only", "zeta.second", "zeta.first"}; !slices.Equal(got, want) {
		t.Errorf("Features() = %v, want %v", got, want)
	}
}
