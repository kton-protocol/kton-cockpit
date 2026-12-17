// Package buildgen decides what a cockpit binary holds (ADR-033): the catalog of units and presets, the
// resolution of a build (a preset plus changes), the main and go.mod a build is generated from, the build
// itself and the check of what the built binary says it holds.
//
// It is Go first (PRINCIPLES.md 3) with two thin callers: `cockpit build` (the build module, cockpit/buildmod)
// and `go run ./cmd/buildgen` (CI, release.yml and a checkout without a cockpit binary yet). It imports no unit
// and nothing of the core: a build is a separate process (`go build`), and what it holds is read back from the
// binary it made.
package buildgen

//go:generate go run ../../cmd/buildgen gen --root ../..

import (
	"bytes"
	_ "embed"
	"encoding/json"
	"fmt"
	"slices"
	"sort"
	"strings"
)

// Root is the cockpit's root Go module.
const Root = "github.com/kton-protocol/kton-cockpit"

//go:embed catalog.json
var catalogJSON []byte

// The ports a unit registers on (catalog "port"). Only a unit on PortModule registers a module.Module, and its
// name is Module.Name; the others take their name from the catalog.
const (
	PortModule   = "module"   // module.Register
	PortBackend  = "backend"  // backend.Register
	PortHost     = "host"     // the git backend's hosts
	PortExecutor = "executor" // executor.Register
	PortHook     = "hook"     // recordhook.Register
	PortVocab    = "vocab"    // vocab.Register
	PortLibrary  = "library"  // registers nothing
)

// Unit is one entry of the catalog: a Go package that registers itself from init on one of the core's ports.
type Unit struct {
	Name   string   `json:"-"`
	Path   string   `json:"path,omitempty"`   // the import path
	Module string   `json:"module,omitempty"` // the Go module that holds it; Root when empty
	Needs  []string `json:"needs,omitempty"`  // the units it imports or needs, added to a build that holds it
	Port   string   `json:"port,omitempty"`
	// Absent says why a name is in the catalog but no build can hold it yet (ray until ADR-036's module is built).
	Absent string `json:"absent,omitempty"`
	Note   string `json:"note,omitempty"`
	// Sections are the top-level sections of cockpit.config.json the unit owns, and Verbs the verbs it brings
	// under the `verbs` ceiling (ADR-033 section 1.2, ADR-036 section 2), as the unit registers them
	// (module.Config). A binary that does not link the unit tells such a section from a typo by this list.
	Sections []string `json:"sections,omitempty"`
	Verbs    []string `json:"verbs,omitempty"`
	// Extra marks a unit from elsewhere (`--with name=path@version`), at Version; its Go module is the
	// builder's, resolved by the go command.
	Extra   bool   `json:"-"`
	Version string `json:"-"`
}

// GoModule is the Go module the unit lives in.
func (u Unit) GoModule() string {
	if u.Module == "" {
		return Root
	}
	return u.Module
}

// Preset is a named combination: unit names, other presets' names, or "*" for every unit of the catalog.
type Preset struct {
	Name  string
	Units []string
}

// Catalog is cockpit/buildgen/catalog.json: every unit and every preset, in the order the file lists them.
type Catalog struct {
	Go        string            // the go directive a generated go.mod carries (the root go.mod's)
	Modules   map[string]string // Go module → its folder in the repository ("" for the root)
	Units     []Unit
	Presets   []Preset
	Platforms []string // GOOS/GOARCH every preset is released for
}

// Load is the catalog embedded in this package.
func Load() (*Catalog, error) { return Parse(catalogJSON) }

// Parse reads a catalog and checks it: no name twice, every module, needs and preset entry known, no preset
// that names itself.
func Parse(b []byte) (*Catalog, error) {
	var raw struct {
		Go        string            `json:"go"`
		Modules   map[string]string `json:"modules"`
		Units     json.RawMessage   `json:"units"`
		Presets   json.RawMessage   `json:"presets"`
		Platforms []string          `json:"platforms"`
	}
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&raw); err != nil {
		return nil, fmt.Errorf("catalog: %w", err)
	}
	c := &Catalog{Go: raw.Go, Modules: raw.Modules, Platforms: raw.Platforms}
	names, vals, err := orderedObject(raw.Units)
	if err != nil {
		return nil, fmt.Errorf("catalog units: %w", err)
	}
	for i, n := range names {
		var u Unit
		d := json.NewDecoder(bytes.NewReader(vals[i]))
		d.DisallowUnknownFields()
		if err := d.Decode(&u); err != nil {
			return nil, fmt.Errorf("catalog unit %s: %w", n, err)
		}
		u.Name = n
		c.Units = append(c.Units, u)
	}
	names, vals, err = orderedObject(raw.Presets)
	if err != nil {
		return nil, fmt.Errorf("catalog presets: %w", err)
	}
	for i, n := range names {
		var p Preset
		if err := json.Unmarshal(vals[i], &p.Units); err != nil {
			return nil, fmt.Errorf("catalog preset %s: %w", n, err)
		}
		p.Name = n
		c.Presets = append(c.Presets, p)
	}
	return c, c.validate()
}

func (c *Catalog) validate() error {
	if c.Go == "" {
		return fmt.Errorf("catalog: no go version")
	}
	if _, ok := c.Modules[Root]; !ok {
		return fmt.Errorf("catalog: the root module %s is not among the modules", Root)
	}
	for _, u := range c.Units {
		if u.Absent != "" {
			if u.Path != "" || len(u.Needs) > 0 {
				return fmt.Errorf("catalog unit %s: an absent unit has no path and no needs", u.Name)
			}
			continue
		}
		if u.Path == "" {
			return fmt.Errorf("catalog unit %s: no path", u.Name)
		}
		if _, ok := c.Modules[u.GoModule()]; !ok {
			return fmt.Errorf("catalog unit %s: module %s is not among the modules", u.Name, u.GoModule())
		}
		if !inModule(u.Path, u.GoModule()) || c.deepestModule(u.Path) != u.GoModule() {
			return fmt.Errorf("catalog unit %s: %s is not a package of module %s", u.Name, u.Path, u.GoModule())
		}
		switch u.Port {
		case PortModule, PortBackend, PortHost, PortExecutor, PortHook, PortVocab, PortLibrary:
		default:
			return fmt.Errorf("catalog unit %s: unknown port %q", u.Name, u.Port)
		}
		for _, n := range u.Needs {
			if nu, ok := c.Unit(n); !ok || nu.Absent != "" {
				return fmt.Errorf("catalog unit %s needs %s, which is no buildable unit", u.Name, n)
			}
		}
	}
	owner := map[string]string{}
	for _, u := range c.Units {
		for _, s := range u.Sections {
			if o, dup := owner[s]; dup {
				return fmt.Errorf("catalog: the section %s is listed for both %s and %s", s, o, u.Name)
			}
			owner[s] = u.Name
		}
		for _, v := range u.Verbs {
			if !strings.HasPrefix(v, u.Name+".") {
				return fmt.Errorf("catalog unit %s: the verb %s does not start with %s.", u.Name, v, u.Name)
			}
			if o, dup := owner["verbs."+v]; dup {
				return fmt.Errorf("catalog: the verb %s is listed for both %s and %s", v, o, u.Name)
			}
			owner["verbs."+v] = u.Name
		}
	}
	for _, p := range c.Presets {
		if _, err := c.expandPreset(p.Name, nil); err != nil {
			return err
		}
	}
	return nil
}

// SectionOwner is the unit of the catalog that owns the configuration section of this name.
func (c *Catalog) SectionOwner(section string) (Unit, bool) {
	for _, u := range c.Units {
		if slices.Contains(u.Sections, section) {
			return u, true
		}
	}
	return Unit{}, false
}

// VerbOwner is the unit of the catalog that brings the verb of this name ("ray.extract").
func (c *Catalog) VerbOwner(verb string) (Unit, bool) {
	for _, u := range c.Units {
		if slices.Contains(u.Verbs, verb) {
			return u, true
		}
	}
	return Unit{}, false
}

// PresetsHolding are the presets, in catalog order, whose build holds the unit (its needs included).
func (c *Catalog) PresetsHolding(unit string) []string {
	var out []string
	for _, p := range c.Presets {
		r, err := c.Resolve(Spec{Preset: p.Name})
		if err == nil && slices.ContainsFunc(r.Units, func(u Unit) bool { return u.Name == unit }) {
			out = append(out, p.Name)
		}
	}
	return out
}

// NotInThisBuild is the reason module.absent gives for a unit a binary does not link (ADR-033 sections 1.2
// and 7): "module X is not in this build", then the released presets that hold it and the build that adds it.
func NotInThisBuild(unit string) string {
	reason := fmt.Sprintf("module %s is not in this build", unit)
	c, err := Load()
	if err != nil {
		return reason
	}
	if u, ok := c.Unit(unit); ok && u.Absent != "" {
		return reason + "; no build can hold it yet: " + u.Absent
	}
	if ps := c.PresetsHolding(unit); len(ps) > 0 {
		reason += fmt.Sprintf("; the presets %s hold it", strings.Join(ps, ", "))
	}
	return reason + fmt.Sprintf("; or build one with it: cockpit build --with %s", unit)
}

// inModule reports whether the import path p is in the module m (or below it).
func inModule(p, m string) bool { return p == m || strings.HasPrefix(p, m+"/") }

// deepestModule is the catalog's module that holds the import path p: the longest one it is in.
func (c *Catalog) deepestModule(p string) string {
	best := ""
	for m := range c.Modules {
		if inModule(p, m) && len(m) > len(best) {
			best = m
		}
	}
	return best
}

// Unit is the catalog's unit of this name.
func (c *Catalog) Unit(name string) (Unit, bool) {
	for _, u := range c.Units {
		if u.Name == name {
			return u, true
		}
	}
	return Unit{}, false
}

func (c *Catalog) preset(name string) (Preset, bool) {
	for _, p := range c.Presets {
		if p.Name == name {
			return p, true
		}
	}
	return Preset{}, false
}

// Names are the catalog's unit names, then its preset names, each in catalog order.
func (c *Catalog) Names() (units, presets []string) {
	for _, u := range c.Units {
		units = append(units, u.Name)
	}
	for _, p := range c.Presets {
		presets = append(presets, p.Name)
	}
	return units, presets
}

// expand is the units a name stands for, before needs: "*" every buildable unit, a unit's name that unit, else
// a preset's name its units. A unit's name wins over a preset's of the same name (the recorder preset holds the
// recorder unit), so `--with recorder` adds the unit.
func (c *Catalog) expand(name string, seen []string) ([]string, error) {
	if name == "*" {
		var all []string
		for _, u := range c.Units {
			if u.Absent == "" {
				all = append(all, u.Name)
			}
		}
		return all, nil
	}
	if u, ok := c.Unit(name); ok {
		if u.Absent != "" {
			return nil, refuse("build.unknown", "%s is in the catalog but no build can hold it yet: %s", name, u.Absent)
		}
		return []string{name}, nil
	}
	return c.expandPreset(name, seen)
}

// expandPreset is the units of the preset of this name. seen holds the presets being expanded, so one that
// names itself through another is an error rather than a loop.
func (c *Catalog) expandPreset(name string, seen []string) ([]string, error) {
	p, ok := c.preset(name)
	if !ok {
		return nil, c.unknown(name)
	}
	if slices.Contains(seen, name) {
		return nil, fmt.Errorf("catalog: preset %s names itself (%s)", name, strings.Join(append(seen, name), " → "))
	}
	var out []string
	for _, e := range p.Units {
		us, err := c.expand(e, append(seen, name))
		if err != nil {
			return nil, err
		}
		for _, u := range us {
			if !slices.Contains(out, u) {
				out = append(out, u)
			}
		}
	}
	return out, nil
}

func (c *Catalog) unknown(name string) error {
	units, presets := c.Names()
	return refuse("build.unknown", "%q is no unit or preset of the catalog (cockpit/buildgen/catalog.json); units: %s; presets: %s; a unit from elsewhere is --with name=import/path@version",
		name, strings.Join(units, ", "), strings.Join(presets, ", "))
}

// orderedObject reads a JSON object's keys and values in the order written, refusing a key written twice
// (encoding/json would keep the last one silently).
func orderedObject(raw json.RawMessage) (keys []string, vals []json.RawMessage, err error) {
	dec := json.NewDecoder(bytes.NewReader(raw))
	t, err := dec.Token()
	if err != nil {
		return nil, nil, err
	}
	if d, ok := t.(json.Delim); !ok || d != '{' {
		return nil, nil, fmt.Errorf("not an object")
	}
	for dec.More() {
		t, err := dec.Token()
		if err != nil {
			return nil, nil, err
		}
		k := t.(string)
		if slices.Contains(keys, k) {
			return nil, nil, fmt.Errorf("%s is listed twice", k)
		}
		var v json.RawMessage
		if err := dec.Decode(&v); err != nil {
			return nil, nil, fmt.Errorf("%s: %w", k, err)
		}
		keys = append(keys, k)
		vals = append(vals, v)
	}
	return keys, vals, nil
}

// sortedNames is the units' names, sorted: what version --json lists as modules.
func sortedNames(us []Unit) []string {
	out := make([]string, 0, len(us))
	for _, u := range us {
		out = append(out, u.Name)
	}
	sort.Strings(out)
	return out
}
