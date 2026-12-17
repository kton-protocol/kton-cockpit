package module

// config.go is a unit's part of cockpit.config.json (ADR-033 section 1.2): each unit owns its top-level
// sections and their JSON schema fragments, and may bring verbs under the `verbs` ceiling (ADR-036 section 2).
// A unit that registers a Module declares them in Module.Config; a unit on another port (a record hook, a
// library such as asif) calls RegisterConfig from its init.
//
// The core's schema holds only the core's sections; the schema of a build is the core's plus the fragments
// of the units in it (internal/config Schema, `cockpit config schema`).

import (
	"bytes"
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
	"sort"
	"strings"
	"sync"
)

// Config is what a unit declares of cockpit.config.json.
type Config struct {
	// Sections are the top-level sections the unit owns, each with its schema fragment.
	Sections []Section
	// Verbs are the unit's verbs (ADR-009): "<unit>.<word>". Each is off until the configuration's `verbs`
	// names it true, as the core's are; the schema of a build lists them under `verbs` as booleans.
	Verbs []string
}

// Section is one top-level section of cockpit.config.json and the JSON schema (draft 2020-12) its value is
// held to, as the section's entry under the root schema's "properties".
type Section struct {
	Name   string
	Schema []byte
}

// UnitConfig is a registered unit's Config, under the unit's name.
type UnitConfig struct {
	Unit string
	Config
}

var (
	cmu     sync.RWMutex
	configs = map[string]Config{}
)

// sectionName is the shape of a section's name: a JSON key as the core's are (index, allowedModules).
var sectionName = regexp.MustCompile(`^[a-z][A-Za-z0-9]*$`)

// RegisterConfig adds the configuration a unit on another port than module owns. It is called from init,
// so a mistake panics, as Register's do.
func RegisterConfig(unit string, c Config) {
	if _, err := AddConfig(unit, c); err != nil {
		panic("cockpit module: " + err.Error())
	}
}

// AddConfig is RegisterConfig returning its refusal, and a function that takes the registration back (for
// a test that links a unit for its length).
func AddConfig(unit string, c Config) (remove func(), err error) {
	cmu.Lock()
	defer cmu.Unlock()
	if err := checkConfig(unit, c); err != nil {
		return nil, err
	}
	addConfig(unit, c)
	return func() { cmu.Lock(); delete(configs, unit); cmu.Unlock() }, nil
}

func addConfig(unit string, c Config) {
	if len(c.Sections) == 0 && len(c.Verbs) == 0 {
		return
	}
	c.Sections, c.Verbs = slices.Clone(c.Sections), slices.Clone(c.Verbs)
	configs[unit] = c
}

// checkConfig refuses a configuration two units would answer to: a section or a verb another unit owns, a
// unit registering twice, a name of the wrong shape, a fragment that is not a JSON object, a verb that does
// not start with the unit's name. Whether a section is the core's is internal/config's to check (Schema),
// as this package knows nothing of the core. The caller holds cmu.
func checkConfig(unit string, c Config) error {
	if len(c.Sections) == 0 && len(c.Verbs) == 0 {
		return nil
	}
	if _, dup := configs[unit]; dup {
		return fmt.Errorf("unit %q: its configuration is registered twice", unit)
	}
	seen := map[string]bool{}
	for _, s := range c.Sections {
		if !sectionName.MatchString(s.Name) {
			return fmt.Errorf("unit %q: %q is not a section name (a JSON key such as listen or allowedModules)", unit, s.Name)
		}
		if seen[s.Name] {
			return fmt.Errorf("unit %q: the section %s is declared twice", unit, s.Name)
		}
		seen[s.Name] = true
		var obj map[string]json.RawMessage
		if err := json.Unmarshal(s.Schema, &obj); err != nil || bytes.TrimSpace(s.Schema)[0] != '{' {
			return fmt.Errorf("unit %q: the schema fragment of section %s is not a JSON object", unit, s.Name)
		}
		for other, oc := range configs {
			if slices.ContainsFunc(oc.Sections, func(o Section) bool { return o.Name == s.Name }) {
				return fmt.Errorf("the section %s is claimed by both %q and %q", s.Name, other, unit)
			}
		}
	}
	for _, v := range c.Verbs {
		word, ok := strings.CutPrefix(v, unit+".")
		if !ok || !ValidFeature(word) || strings.Contains(word, ".") {
			return fmt.Errorf("unit %q: the verb %q is not %s.<word>", unit, v, unit)
		}
		if seen["verb "+v] {
			return fmt.Errorf("unit %q: the verb %s is declared twice", unit, v)
		}
		seen["verb "+v] = true
	}
	return nil
}

// Configs returns the configuration the linked units declared, sorted by unit name.
func Configs() []UnitConfig {
	cmu.RLock()
	defer cmu.RUnlock()
	out := make([]UnitConfig, 0, len(configs))
	for u, c := range configs {
		out = append(out, UnitConfig{u, c})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Unit < out[j].Unit })
	return out
}
