package raymod

import (
	_ "embed"
	"encoding/json"
	"slices"

	"github.com/kton-protocol/kton-cockpit/cockpit"
	"github.com/kton-protocol/kton-cockpit/cockpit/module"
	"github.com/kton-protocol/kton-cockpit/cockpit/source"
	"github.com/kton-protocol/kton-cockpit/internal/config"
)

// The ray section and the module's verbs (ADR-036 sections 2 and 4): the section turns the module on, as
// claims.allowedModules naming ray does; the three words that sign are verbs, each off until verbs names it.
//
//go:embed ray.schema.json
var raySchema []byte

var moduleConfig = module.Config{
	Sections: []module.Section{{Name: "ray", Schema: raySchema}},
	Verbs:    []string{"ray.extract", "ray.install", "ray.export"},
}

// onLine is the configuration line module.off names.
const onLine = `"ray": {"sources": ["repo"]}`

// repoSource is the name of the repository as a source and a target.
const repoSource = "repo"

// section is the ray section as written.
type section struct {
	Sources []string `json:"sources,omitempty"`
}

// on refuses every ray word where the module is off (ADR-033 section 7): module.off, naming the line.
func on(cfg *config.Config) error {
	if !cockpit.ModuleOn(cfg, "ray") {
		return cockpit.ModuleOff("ray", onLine)
	}
	return nil
}

// verb refuses a ray word that signs where verbs does not name it (ADR-036 section 2, ADR-009).
func verb(cfg *config.Config, word string) error {
	if err := on(cfg); err != nil {
		return err
	}
	if !cockpit.ModuleVerbOn(cfg, "ray."+word) {
		return cockpit.Refuse("verb.disabled", "SPEC §12.11",
			"ray %s signs, so it is a verb (ADR-009): it is off until the configuration's verbs names \"ray.%s\": true", word, word)
	}
	return nil
}

// sectionOf reads the ray section; a name in sources that is neither repo nor a federation source is a
// configuration this module cannot act on, refused as the configuration's binding is.
func sectionOf(cfg *config.Config) (section, error) {
	var s section
	if raw := cfg.Section("ray"); raw != nil {
		if err := json.Unmarshal(raw, &s); err != nil {
			return s, cockpit.Refuse("binding", "SPEC §12.11", "the ray section of cockpit.config.json: %v", err)
		}
	}
	for _, n := range s.Sources {
		if n != repoSource && federationSource(cfg, n) == nil {
			return s, cockpit.Refuse("binding", "SPEC §12.11",
				"ray.sources names %q, which is neither repo nor a name of federation.sources", n)
		}
	}
	return s, nil
}

func federationSource(cfg *config.Config, name string) *SourceSpec {
	i := slices.IndexFunc(cfg.Raw.Federation.Sources, func(s source.Spec) bool { return s.Name == name })
	if i < 0 {
		return nil
	}
	s := cfg.Raw.Federation.Sources[i]
	return &SourceSpec{Name: s.Name, Kind: s.Kind, Block: s.Block}
}

// openSource opens the source --from names: "" or repo, the repository by its repo.mode; otherwise a federation
// source ray.sources lists, by its kind. A name not listed is ray.source.off; a kind no linked unit brings a
// source for is ray.source.absent.
func openSource(c *cockpit.Cockpit, cfg *config.Config, from string) (RaySource, error) {
	sec, err := sectionOf(cfg)
	if err != nil {
		return nil, err
	}
	spec := SourceSpec{Name: repoSource, Kind: cfg.Raw.Repo.ModeOrDefault()}
	if from != "" && from != repoSource {
		if !slices.Contains(sec.Sources, from) {
			return nil, cockpit.Refuse("ray.source.off", "SPEC §12.11",
				"--from %s: ray.sources does not list it (it lists %s)", from, listed(sec.Sources))
		}
		spec = *federationSource(cfg, from)
	}
	open, ok := sourceOf(spec.Kind)
	if !ok {
		return nil, absentPlace("source", spec)
	}
	return open(c, spec)
}

// openTarget opens the target --into names: only the repository (federation sources are never written).
func openTarget(c *cockpit.Cockpit, cfg *config.Config, into string) (RayTarget, error) {
	if into != "" && into != repoSource {
		return nil, cockpit.Refuse("argument", "SPEC §12.11",
			"--into %s: a ray is installed only into the repository (repo); federation sources are never written", into)
	}
	spec := SourceSpec{Name: repoSource, Kind: cfg.Raw.Repo.ModeOrDefault()}
	open, ok := targetOf(spec.Kind)
	if !ok {
		return nil, absentPlace("target", spec)
	}
	return open(c, spec)
}

func absentPlace(what string, spec SourceSpec) error {
	hint := ""
	if spec.Kind == "improve" {
		hint = ": cockpit-improve brings it"
	}
	return cockpit.Refuse("ray.source.absent", "SPEC §12.11",
		"this build has no ray %s for %s (kind %s)%s", what, spec.Name, spec.Kind, hint)
}

func listed(names []string) string {
	all := append([]string{repoSource}, names...)
	out := ""
	for i, n := range all {
		if i > 0 {
			out += ", "
		}
		out += n
	}
	return out
}
