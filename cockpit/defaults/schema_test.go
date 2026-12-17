package defaults_test

// The schema of cockpit.config.json is the core's plus the fragments of the units a build links (ADR-033
// section 1.2, SPEC §5). This package links the full build's units of the root Go module (cockpit/defaults
// and the units it does not import), so its tests hold the root schema file to the full build's schema and
// the catalog's sections to what the units register.

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/google/jsonschema-go/jsonschema"

	_ "github.com/kton-protocol/kton-cockpit/cockpit/asif"
	"github.com/kton-protocol/kton-cockpit/cockpit/buildgen"
	_ "github.com/kton-protocol/kton-cockpit/cockpit/buildmod"
	_ "github.com/kton-protocol/kton-cockpit/cockpit/defaults"
	"github.com/kton-protocol/kton-cockpit/cockpit/module"
	_ "github.com/kton-protocol/kton-cockpit/cockpit/raymod"
	_ "github.com/kton-protocol/kton-cockpit/cockpit/sessionmod"
	_ "github.com/kton-protocol/kton-cockpit/cockpit/tool"
	"github.com/kton-protocol/kton-cockpit/internal/config"
)

const rootSchema = "../../cockpit.config.schema.json"

// TestRootSchema_IsTheFullBuilds keeps cockpit.config.schema.json, which editors and tools read, equal to
// what `cockpit config schema` prints in the full build. COCKPIT_WRITE_SCHEMA=1 writes it.
func TestRootSchema_IsTheFullBuilds(t *testing.T) {
	got, err := config.Schema()
	if err != nil {
		t.Fatal(err)
	}
	if os.Getenv("COCKPIT_WRITE_SCHEMA") == "1" {
		if err := os.WriteFile(rootSchema, got, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	want, err := os.ReadFile(rootSchema)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, want) {
		t.Errorf("cockpit.config.schema.json is not the full build's schema: regenerate it with "+
			"COCKPIT_WRITE_SCHEMA=1 go test ./cockpit/defaults -run TestRootSchema (got %d bytes, file %d)", len(got), len(want))
	}
}

// TestCatalog_SectionsAreWhatTheUnitsRegister: a binary tells a section of a module it does not link from a
// typo by the catalog, so the catalog must name exactly the sections and verbs each unit registers. Units in
// another Go module (the recorder's) cannot be linked here, so the catalog may name none for them.
func TestCatalog_SectionsAreWhatTheUnitsRegister(t *testing.T) {
	cat, err := buildgen.Load()
	if err != nil {
		t.Fatal(err)
	}
	registered := map[string]module.Config{}
	for _, u := range module.Configs() {
		registered[u.Unit] = u.Config
	}
	for _, u := range cat.Units {
		r := registered[u.Name]
		var names []string
		for _, s := range r.Sections {
			names = append(names, s.Name)
		}
		if u.Absent != "" {
			continue // no build holds it yet; the catalog names its sections so a configuration with them is absent, not unknown
		}
		if u.GoModule() != buildgen.Root {
			if len(u.Sections)+len(u.Verbs) > 0 {
				t.Errorf("catalog unit %s is in %s, which this test cannot link: it may name no sections or verbs until a test there checks them", u.Name, u.GoModule())
			}
			continue
		}
		if !slices.Equal(names, u.Sections) || !slices.Equal(r.Verbs, u.Verbs) {
			t.Errorf("catalog unit %s names sections %v verbs %v; the unit registers %v and %v", u.Name, u.Sections, u.Verbs, names, r.Verbs)
		}
		delete(registered, u.Name)
	}
	for unit := range registered {
		t.Errorf("unit %s registers configuration but is not in the catalog", unit)
	}
}

// samples are a section as a repository writes it, one per section the full build's units own: each must
// validate against its unit's fragment, and a whole configuration holding all of them against the schema.
var samples = map[string]string{
	"listen":   `{"rules": ["listen"]}`,
	"index":    `{"kind": "memory", "memory": "4g", "derived": {"enabled": true}}`,
	"query":    `{"image": "oci://example.org/oxigraph@sha256:` + zeros + `", "memory": "4g"}`,
	"anchor":   `{"enabled": true}`,
	"material": `{"attach": [{"scheme": "pgp-detached", "mediaType": "application/pgp-signature", "file": "keys/a.asc"}]}`,
	"ray":      `{"sources": ["repo"]}`,
	"shims":    `{"nmfe75": {"collector": "nonmem", "image": "oci://example.org/nonmem@sha256:` + zeros + `"}}`,
}

const zeros = "0000000000000000000000000000000000000000000000000000000000000000"

func resolve(t *testing.T, b []byte) *jsonschema.Resolved {
	t.Helper()
	var s jsonschema.Schema
	if err := json.Unmarshal(b, &s); err != nil {
		t.Fatalf("not a JSON schema: %v", err)
	}
	r, err := s.Resolve(nil)
	if err != nil {
		t.Fatalf("schema does not resolve: %v", err)
	}
	return r
}

func instance(t *testing.T, s string) any {
	t.Helper()
	var v any
	if err := json.Unmarshal([]byte(s), &v); err != nil {
		t.Fatal(err)
	}
	return v
}

// TestFragments_AreSchemasTheirSectionsMeet: every registered fragment is a JSON schema, a section as a
// repository writes it validates against it, and a section that breaks it does not (the fragment applies).
func TestFragments_AreSchemasTheirSectionsMeet(t *testing.T) {
	for _, u := range module.Configs() {
		for _, s := range u.Sections {
			r := resolve(t, s.Schema)
			sample, ok := samples[s.Name]
			if !ok {
				t.Errorf("unit %s: no sample of section %s in this test", u.Unit, s.Name)
				continue
			}
			if err := r.Validate(instance(t, sample)); err != nil {
				t.Errorf("unit %s: section %s %s does not validate: %v", u.Unit, s.Name, sample, err)
			}
			if err := r.Validate(instance(t, `{"notASetting": 1}`)); err == nil {
				t.Errorf("unit %s: section %s takes a key its schema does not name", u.Unit, s.Name)
			}
		}
	}

	whole := map[string]any{}
	if err := json.Unmarshal(must(os.ReadFile(filepath.Join("..", "..", "examples", "lib", "cockpit.config.json"))), &whole); err != nil {
		t.Fatal(err)
	}
	for name, s := range samples {
		whole[name] = instance(t, s)
	}
	full := resolve(t, must(config.Schema()))
	if err := full.Validate(whole); err != nil {
		t.Errorf("a configuration with every module's section does not validate against the full build's schema: %v", err)
	}
	if err := full.Validate(map[string]any{"repo": map[string]any{}, "verbs": map[string]any{"publish": true, "say": true, "ask": true},
		"claims": map[string]any{"allowedTemplates": []any{}}, "trust": map[string]any{"tiers": []any{}},
		"reproduction": map[string]any{"requiredLevel": "L0", "normalizer": ""}, "lisen": map[string]any{}}); err == nil {
		t.Errorf("the full build's schema takes a top-level key nothing declares")
	}
}

func must[T any](v T, err error) T {
	if err != nil {
		panic(err)
	}
	return v
}
