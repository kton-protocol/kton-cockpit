package buildgen

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"regexp"
	"slices"
	"strings"
)

// Refusal is a build declined, with a stable code (SPEC §6.3): build.unknown, build.needs, build.nogo,
// build.check. The build module hands it to the cockpit as its refusal of the same code.
type Refusal struct {
	Code   string
	Reason string
}

func (r *Refusal) Error() string { return r.Code + ": " + r.Reason }

func refuse(code, format string, args ...any) error {
	return &Refusal{Code: code, Reason: fmt.Sprintf(format, args...)}
}

// AsRefusal is err's refusal, if it is one.
func AsRefusal(err error) (*Refusal, bool) {
	var r *Refusal
	ok := errors.As(err, &r)
	return r, ok
}

// Spec is a build as a team writes it down (`cockpit build --file team.build.json`): a preset plus changes.
type Spec struct {
	Preset  string   `json:"preset,omitempty"`
	With    []string `json:"with,omitempty"`
	Without []string `json:"without,omitempty"`
	Extra   []Extra  `json:"extra,omitempty"`
}

// Extra is a unit that is not in the catalog: a module in another Go module, the builder's choice.
type Extra struct {
	Name    string `json:"name"`
	Path    string `json:"path"`
	Version string `json:"version,omitempty"`
}

// ReadSpec reads a build file.
func ReadSpec(path string) (Spec, error) {
	var s Spec
	b, err := os.ReadFile(path)
	if err != nil {
		return s, err
	}
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&s); err != nil {
		return s, fmt.Errorf("%s: %w", path, err)
	}
	return s, nil
}

// Resolved is what a build holds.
type Resolved struct {
	// Preset is the preset's name, or "custom" when --with, --without, --file's changes or an extra unit made
	// it something else.
	Preset string
	Units  []Unit // in catalog order, the extra units last
	// Added says which units came in because another needs them, one line each.
	Added []string
}

// Names are the units' names, sorted: version --json's modules.
func (r *Resolved) Names() []string { return sortedNames(r.Units) }

var unitName = regexp.MustCompile(`^[a-z][a-z0-9-]*$`)

// Resolve is the build s names: its preset (minimal when none) expanded, the units it adds and removes, and
// every unit a held unit needs. An unknown name is refused build.unknown, and a unit removed that another held
// unit needs build.needs, before anything is written.
func (c *Catalog) Resolve(s Spec) (*Resolved, error) {
	preset := s.Preset
	if preset == "" {
		preset = "minimal"
	}
	if _, ok := c.preset(preset); !ok {
		if _, isUnit := c.Unit(preset); isUnit {
			return nil, refuse("build.unknown", "%s is a unit, not a preset: --with %s", preset, preset)
		}
		return nil, c.unknown(preset)
	}
	base, err := c.expandPreset(preset, nil)
	if err != nil {
		return nil, err
	}
	base, _ = c.close(base)
	set := slices.Clone(base)
	extras := slices.Clone(s.Extra)
	for _, w := range s.With {
		if name, rest, ok := strings.Cut(w, "="); ok {
			path, version, _ := strings.Cut(rest, "@")
			extras = append(extras, Extra{Name: name, Path: path, Version: version})
			continue
		}
		us, err := c.expand(w, nil)
		if err != nil {
			return nil, err
		}
		for _, u := range us {
			if !slices.Contains(set, u) {
				set = append(set, u)
			}
		}
	}
	for _, w := range s.Without {
		us, err := c.expand(w, nil)
		if err != nil {
			return nil, err
		}
		set = slices.DeleteFunc(set, func(n string) bool { return slices.Contains(us, n) })
	}
	closed, added := c.close(set)
	for _, w := range s.Without {
		us, _ := c.expand(w, nil)
		for _, n := range us {
			if slices.Contains(closed, n) {
				return nil, refuse("build.needs", "--without %s: %s needs %s; leave out %s as well", w, added[n], n, added[n])
			}
		}
	}
	r := &Resolved{Preset: preset}
	for _, u := range c.Units { // catalog order
		if slices.Contains(closed, u.Name) {
			r.Units = append(r.Units, u)
		}
	}
	for _, n := range closed {
		if by, ok := added[n]; ok && !slices.Contains(base, n) {
			r.Added = append(r.Added, fmt.Sprintf("adding %s: %s needs it", n, by))
		}
	}
	for _, e := range extras {
		if !unitName.MatchString(e.Name) || e.Path == "" {
			return nil, refuse("build.unknown", "--with %s=%s: a unit from elsewhere is name=import/path@version, the name lowercase", e.Name, e.Path)
		}
		if _, ok := c.Unit(e.Name); ok {
			return nil, refuse("build.unknown", "--with %s=%s: %s is the catalog's unit; a unit from elsewhere takes a name of its own", e.Name, e.Path, e.Name)
		}
		if slices.ContainsFunc(r.Units, func(u Unit) bool { return u.Name == e.Name }) {
			return nil, refuse("build.unknown", "--with %s is given twice", e.Name)
		}
		r.Units = append(r.Units, Unit{Name: e.Name, Path: e.Path, Port: PortModule, Extra: true, Version: e.Version})
	}
	if len(extras) > 0 || !sameSet(closed, base) {
		r.Preset = "custom"
	}
	return r, nil
}

// close adds every unit a unit of set needs, transitively. added names, for each unit it added, the unit that
// needs it.
func (c *Catalog) close(set []string) ([]string, map[string]string) {
	out := slices.Clone(set)
	added := map[string]string{}
	for i := 0; i < len(out); i++ {
		u, _ := c.Unit(out[i])
		for _, n := range u.Needs {
			if !slices.Contains(out, n) {
				out = append(out, n)
				added[n] = u.Name
			}
		}
	}
	return out, added
}

func sameSet(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for _, x := range a {
		if !slices.Contains(b, x) {
			return false
		}
	}
	return true
}
