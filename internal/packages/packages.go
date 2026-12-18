// Package packages is what this repository has installed: packages in the scope format (ktonpkg/
// scope), each kept whole under packages/<name>@<revision>/ — registries, bytes, keys and the
// readable view — so an installed package stays checkable as the document it was received as.
//
// It reads; it decides nothing about trust beyond the one rule the operator sets in the
// configuration: templates and queries come only from packages named in claims.allowedPackages, and
// only from their latest sealed revision.
package packages

import (
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"path"
	"path/filepath"
	"slices"
	"sort"
	"strings"

	"github.com/gitmick/ktonpkg/scope"

	"github.com/kton-protocol/kton-cockpit/cockpit/module"
	"github.com/kton-protocol/kton-cockpit/internal/termsafe"
	"github.com/kton-protocol/kton-cockpit/internal/vocab"
)

// Dir is where installed packages live, relative to the repository root.
const Dir = ".kton/packages"

// Installed is one installed package.
type Installed struct {
	Dir      string // repo-relative, packages/<name>@<label>
	Package  *scope.Package
	Revision *scope.Revision // the latest sealed revision
	Seal     scope.ClaimInfo
	Profile  string
}

// Entry is one directory under .kton/packages that holds a package: the package, or why it could
// not be read (Err). A listing that must show a broken package rather than fail uses ListEach.
type Entry struct {
	Dir string // repo-relative
	Installed
	Err error
}

// ListEach returns every installed package directory, sorted, each with its package or its error. A
// directory that is not a package in the scope format — a source package of this repo's own, an
// old-format one — is skipped, as List skips it.
//
// A package is installed at <name>@<label>, and ktonpkg names a package <publisher>/<tool>, so most
// sit one folder down, in their publisher's folder (<publisher>/<tool>@<label>); a name from before
// that rule sits at the top. Both are read (SPEC §5.6).
func ListEach(repoRoot string) ([]Entry, error) {
	root := filepath.Join(repoRoot, Dir)
	entries, err := os.ReadDir(root)
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var names []string
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		if strings.Contains(e.Name(), "@") {
			names = append(names, e.Name())
			continue
		}
		// A publisher's folder, or a source package (no label), whose folders hold no installation.
		sub, err := os.ReadDir(filepath.Join(root, e.Name()))
		if err != nil {
			return nil, err
		}
		for _, s := range sub {
			if s.IsDir() && strings.Contains(s.Name(), "@") {
				names = append(names, e.Name()+"/"+s.Name())
			}
		}
	}
	var out []Entry
	for _, name := range names {
		abs := filepath.Join(root, filepath.FromSlash(name))
		if _, err := os.Stat(filepath.Join(abs, scope.NektonDir)); err != nil {
			continue
		}
		rel := Dir + "/" + name
		entry := Entry{Dir: rel}
		p, err := scope.Open(abs)
		if err != nil {
			entry.Err = err
			out = append(out, entry)
			continue
		}
		r, seal, err := p.Sealed()
		if err != nil {
			entry.Err = err
			out = append(out, entry)
			continue
		}
		prof, _ := r.Profile()
		entry.Installed = Installed{Dir: rel, Package: p, Revision: r, Seal: seal, Profile: prof}
		out = append(out, entry)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Dir < out[j].Dir })
	return out, nil
}

// At is how an installation is named where a person reads or types it: its directory under Dir,
// <name>@<label>, with the publisher's folder when the name has one (org.example/r@4.4.3). dir is
// repo-relative or absolute; one not under Dir is named by its last element.
func At(dir string) string {
	d := filepath.ToSlash(dir)
	if i := strings.LastIndex(d, Dir+"/"); i >= 0 {
		return d[i+len(Dir)+1:]
	}
	return path.Base(d)
}

// List returns the installed packages, sorted by directory, and fails on the first one that cannot
// be read.
func List(repoRoot string) ([]Installed, error) {
	all, err := ListEach(repoRoot)
	if err != nil {
		return nil, err
	}
	var out []Installed
	for _, e := range all {
		if e.Err != nil {
			return nil, fmt.Errorf("%s: %w", e.Dir, e.Err)
		}
		out = append(out, e.Installed)
	}
	return out, nil
}

// Find returns the installed package with this name. With several installed, it is the one Usable
// picks for a package id: the installation whose revision chain contains every other's revision, so
// workflow run and result read the revision say and named queries use, whatever the directories are
// called. Several whose chains do not meet (two revisions neither of which follows the other, or two
// packages that share the name) are refused, as Usable refuses them.
func Find(repoRoot, name string) (*Installed, error) {
	all, err := List(repoRoot)
	if err != nil {
		return nil, err
	}
	var hits []Installed
	var names []string
	for i := range all {
		names = append(names, all[i].Package.Name)
		if all[i].Package.Name == name {
			hits = append(hits, all[i])
		}
	}
	if len(hits) == 0 {
		if len(names) == 0 {
			return nil, fmt.Errorf("nothing is installed here (%s/ is empty)", Dir)
		}
		return nil, fmt.Errorf("no installed package %q; installed: %s", name, strings.Join(names, ", "))
	}
	best, ok := follows(hits)
	if !ok {
		var dirs []string
		for _, in := range hits {
			dirs = append(dirs, in.Dir)
		}
		return nil, fmt.Errorf("%q is installed more than once, as revisions neither of which follows the other (%s)", name, strings.Join(dirs, ", "))
	}
	return &best, nil
}

// follows is the installation whose revision chain contains every other's revision; false when two of
// them do not meet (kton-review V3 on #162). Usable and Find decide by it, so they pick the same one.
func follows(ins []Installed) (Installed, bool) {
	best := ins[0]
	for _, in := range ins[1:] {
		switch {
		case contains(in, best.Revision.ID):
			best = in
		case contains(best, in.Revision.ID):
		default:
			return Installed{}, false
		}
	}
	return best, true
}

// Source says where a template or query came from.
type Source struct {
	Package  string // package id
	Name     string
	Dir      string
	Revision string // the sealed revision it came from (empty for a built-in module)
}

// Vocabulary is what the allowed packages contribute: templates and queries by name, and the MCP
// tools a verticle declares (ktonpkg v0.3.0, profile verticle).
type Vocabulary struct {
	Templates map[string][]byte
	Queries   map[string][]byte
	MCPTools  map[string]scope.MCPTool
	From      map[string]Source // "template:<name>" / "query:<name>" / "mcp:<name>" -> where it came from
	// Aliases are each contributing package's own prefixes and terms, by package name; they resolve
	// that package's templates and fields only (SPEC §9.11).
	Aliases map[string]Aliases
	// Refused are the admitted packages that contribute nothing: failing their check, unreadable, or
	// missing while some package directory cannot be read. The others keep working.
	Refused []Refused
	// Clashes are the names two sources bring, each offered only as <package>/<name>.
	Clashes []string
	// Collisions are the same, structured: the packages (or modules) that bring one template or query
	// name, for the refusals that name them and for ui list and install.
	Collisions []Collision
}

// Collision is a template or query name that two or more allowed sources bring. None of them is
// offered under the plain name (which one wins is the configuration's choice, not install order);
// each is still offered as <package>/<name>.
type Collision struct {
	Kind    string // "template" or "query"
	Name    string
	Sources []Source
}

// Display is how a source is named where a person reads it: name@label for an installed package, the
// module's name for a module. Graphic characters only: a package declares its own name.
func (s Source) Display() string {
	if base := filepath.Base(s.Dir); strings.Contains(base, "@") {
		return termsafe.Graphic(At(s.Dir))
	}
	return termsafe.Graphic(s.Name)
}

// Packages are the sources' display names, sorted.
func (c Collision) Packages() []string {
	var who []string
	for _, s := range c.Sources {
		who = append(who, s.Display())
	}
	sort.Strings(who)
	return who
}

// Reason is the refusal text for a person who used the plain name.
func (c Collision) Reason() string {
	return fmt.Sprintf("%s %s is brought by %s; neither is offered under that name: remove one from claims.allowedPackages (each is still offered as <package>/%s)",
		c.Kind, termsafe.Graphic(c.Name), strings.Join(c.Packages(), " and "), termsafe.Graphic(c.Name))
}

// Collision returns the collision on a template or query name, if there is one.
func (v *Vocabulary) Collision(kind, name string) (Collision, bool) {
	for _, c := range v.Collisions {
		if c.Kind == kind && c.Name == name {
			return c, true
		}
	}
	return Collision{}, false
}

// Usable are the admitted installed packages a vocabulary or a frontend may use, and the admitted ones
// it may not, with why: one per package id, the latest revision (an installation whose revision the
// other's chain contains is older; two whose chains do not meet are both refused; kton-review V3 on
// #162); one per package name, since the name qualifies a clashing word (two admitted packages of one
// name are both refused; V1); and each passing its check. A broken directory nobody admitted takes
// nothing away (U2 on #152); an admitted package missing while some directory is broken may be that
// package, so it is refused and names them.
func Usable(repoRoot string, allowed []string) (usable []Installed, refused []Refused, err error) {
	ok := map[string]bool{}
	for _, id := range allowed {
		ok[id] = true
	}
	entries, err := ListEach(repoRoot)
	if err != nil {
		return nil, nil, err
	}
	var broken []string
	seen := map[string]bool{}
	// The admitted, readable installations, then: one per package id, the latest revision (an
	// installation of the same package whose revision the other's chain contains is older; two whose
	// chains do not meet are both refused; kton-review V3 on #162); and one per package name, since
	// the name qualifies a clashing word: two admitted packages of one name are both refused, so a
	// qualified name can never mean another key's package (kton-review V1 on #162).
	var admitted []Installed
	for _, e := range entries {
		if e.Err != nil {
			broken = append(broken, e.Dir+": "+e.Err.Error())
			continue
		}
		if ok[e.Package.ID] {
			seen[e.Package.ID] = true
			admitted = append(admitted, e.Installed)
		}
	}
	source := func(in Installed) Source { return Source{Package: in.Package.ID, Name: in.Package.Name, Dir: in.Dir} }
	byID := map[string][]Installed{}
	for _, in := range admitted {
		byID[in.Package.ID] = append(byID[in.Package.ID], in)
	}
	// The reason for an install left unused names the other install (kton-review on #505): ui list and
	// doctor both read it from here.
	var latest []Installed
	for _, ins := range byID {
		best, ok := follows(ins)
		if !ok {
			// The latest installs, which no other's chain contains, are the ones that do not meet; an
			// earlier revision beside them says so.
			var tops []Installed
			for _, in := range ins {
				if !slices.ContainsFunc(ins, func(o Installed) bool { return o.Revision.ID != in.Revision.ID && contains(o, in.Revision.ID) }) {
					tops = append(tops, in)
				}
			}
			at, apart := joinDirs(otherDirs(tops, "")), noneFollows(len(tops))
			for _, in := range ins {
				why := fmt.Sprintf("installed more than once, at %s, as revisions %s", at, apart)
				if !slices.ContainsFunc(tops, func(o Installed) bool { return o.Dir == in.Dir }) {
					// Later are only the latest installs whose chain holds this revision; one that forks
					// before it is not (kton-review F1 on #516).
					var later []Installed
					for _, o := range tops {
						if contains(o, in.Revision.ID) {
							later = append(later, o)
						}
					}
					why = fmt.Sprintf("later revisions are installed at %s, %s", at, apart)
					if len(later) < len(tops) {
						what := "a later revision is"
						if len(later) > 1 {
							what = "later revisions are"
						}
						why = fmt.Sprintf("%s installed at %s; the latest installs, at %s, are revisions %s", what, joinDirs(otherDirs(later, "")), at, apart)
					}
				}
				refused = append(refused, Refused{Source: source(in), Reason: why})
			}
			continue
		}
		for _, in := range ins {
			if in.Dir == best.Dir {
				continue
			}
			why := "a later revision is installed at " + best.Dir
			if in.Revision.ID == best.Revision.ID {
				why = "the same revision is installed at " + best.Dir
			}
			refused = append(refused, Refused{Source: source(in), Reason: why, Superseded: true})
		}
		latest = append(latest, best)
	}
	byName := map[string][]Installed{}
	for _, in := range latest {
		byName[in.Package.Name] = append(byName[in.Package.Name], in)
	}
	for name, ins := range byName {
		if len(ins) == 1 {
			usable = append(usable, ins[0])
			continue
		}
		for _, in := range ins {
			others := otherDirs(ins, in.Dir)
			what := "another package named %s is"
			if len(others) > 1 {
				what = "other packages named %s are"
			}
			refused = append(refused, Refused{Source: source(in), Reason: fmt.Sprintf(what+" installed at %s: a name must say which package it is", name, joinDirs(others))})
		}
	}
	sort.Slice(usable, func(i, j int) bool { return usable[i].Dir < usable[j].Dir })
	var readable []Installed
	for _, e := range entries {
		if e.Err == nil {
			readable = append(readable, e.Installed)
		}
	}
	var checked []Installed
	for _, in := range usable {
		if probs := Verify(in.Package); len(probs) > 0 {
			refused = append(refused, Refused{Source: source(in), Reason: "fails its check: " + probs[0]})
			continue
		}
		checked = append(checked, in)
	}
	// An act on another package's control needs that package in use at the revision it pins (ktonpkg
	// v0.9.13): its owner is resolved among the packages served here, so a view is refused, not shown
	// with an act that would sign with another revision's control. Refusing a view can take away the
	// owner of another, so this runs until nothing more is refused.
	for changed := true; changed; {
		changed = false
		var kept []Installed
		for _, in := range checked {
			if probs := ForeignControlProblems(in.Revision, checked, readable); len(probs) > 0 {
				refused = append(refused, Refused{Source: source(in), Reason: "acts on another package's control: " + probs[0]})
				changed = true
				continue
			}
			kept = append(kept, in)
		}
		checked = kept
	}
	if len(broken) > 0 {
		for _, id := range allowed {
			if !seen[id] {
				refused = append(refused, Refused{Source: Source{Package: id}, Reason: "not among the readable installed packages; some cannot be read: " + strings.Join(broken, "; ")})
			}
		}
	}
	return checked, refused, nil
}

// contains reports whether in's package chain holds the revision id.
func contains(in Installed, rev string) bool {
	revs, err := in.Package.Revisions()
	if err != nil {
		return false
	}
	for _, r := range revs {
		if r.ID == rev {
			return true
		}
	}
	return false
}

// declaredNameProblem says why a package's templates cannot be offered: one declaring a name other
// than the one it is filed under, or a name with '/'.
func declaredNameProblem(ts map[string][]byte) string {
	names := slices.Sorted(maps.Keys(ts))
	for _, file := range names {
		var t struct {
			Name string `json:"name"`
		}
		_ = json.Unmarshal(ts[file], &t)
		switch {
		case strings.Contains(file, "/") || strings.Contains(t.Name, "/"):
			return fmt.Sprintf("its template %q declares a name with '/', which is the cockpit's qualified form", file)
		case t.Name != "" && t.Name != file:
			return fmt.Sprintf("its template %s declares the name %q: a template declares the name it is filed under", file, t.Name)
		}
	}
	return ""
}

// Refused is an admitted package that contributes nothing, and why. Superseded is an install left
// unused because another install of the same package (the same or a later revision) is used.
type Refused struct {
	Source
	Reason     string
	Superseded bool
}

// joinDirs lists dirs as "A and B" or "A, B and C".
func joinDirs(dirs []string) string {
	if len(dirs) < 3 {
		return strings.Join(dirs, " and ")
	}
	return strings.Join(dirs[:len(dirs)-1], ", ") + " and " + dirs[len(dirs)-1]
}

// noneFollows says that n installs do not follow one another: two as neither, more as none.
func noneFollows(n int) string {
	if n > 2 {
		return "none of which follows another"
	}
	return "neither of which follows the other"
}

// otherDirs are the directories of ins other than dir, sorted; every one of them for dir "".
func otherDirs(ins []Installed, dir string) []string {
	var dirs []string
	for _, in := range ins {
		if in.Dir != dir {
			dirs = append(dirs, in.Dir)
		}
	}
	sort.Strings(dirs)
	return dirs
}

// Allowed reads the templates and queries of the installed packages named in allowed. A package
// that fails its structural check contributes nothing and is reported: a vocabulary taken from a
// package whose signatures or bytes do not hold would be words nobody stands behind. Two allowed
// packages offering the same name is refused rather than resolved by order.
//
// modules are the linked modules the configuration admits (claims.allowedModules): their Words join
// the vocabulary as an allowed package's do, under the same rule that a name offered twice is
// refused. A module the configuration names but this binary does not link is an error, not a
// vocabulary quietly missing words.
func Allowed(repoRoot string, allowed, modules []string) (*Vocabulary, error) {
	v := &Vocabulary{Templates: map[string][]byte{}, Queries: map[string][]byte{}, MCPTools: map[string]scope.MCPTool{}, From: map[string]Source{}}
	if err := v.addModules(modules); err != nil {
		return nil, err
	}
	if len(allowed) == 0 {
		return v, nil
	}
	ok := map[string]bool{}
	for _, id := range allowed {
		ok[id] = true
	}
	// Each admitted package on its own (userinterface's PR 2 (3), S6 (3)): one that fails its check or
	// cannot be read is listed under Refused and contributes nothing, and the others keep working. A
	// name two of them bring is offered under each one's qualified name, <package>/<name>, and under no
	// plain name, rather than refusing the whole vocabulary.
	type offer struct {
		src  Source
		body []byte
	}
	offers := map[string]map[string][]offer{"template": {}, "query": {}}
	tools := map[string][]struct {
		src  Source
		tool scope.MCPTool
	}{}
	usable, refused, err := Usable(repoRoot, allowed)
	if err != nil {
		return nil, err
	}
	v.Refused = append(v.Refused, refused...)
	for _, in := range usable {
		src := Source{Package: in.Package.ID, Name: in.Package.Name, Dir: in.Dir, Revision: in.Revision.ID}
		refuse := func(reason string) { v.Refused = append(v.Refused, Refused{Source: src, Reason: reason}) }
		ts, err := in.Revision.Templates()
		if err != nil {
			refuse(err.Error())
			continue
		}
		// A template declares the name it is filed under, and no '/': the qualified form is the
		// cockpit's to give, and a declared one would make the kernel's set refuse every say
		// (kton-review V2 on #162).
		if why := declaredNameProblem(ts); why != "" {
			refuse(why)
			continue
		}
		qs, err := in.Revision.Queries()
		if err != nil {
			refuse(err.Error())
			continue
		}
		ms, err := in.Revision.MCPTools()
		if err != nil {
			refuse(err.Error())
			continue
		}
		var al Aliases
		if body, err := in.Revision.Aliases(); err != nil {
			refuse(err.Error())
			continue
		} else if len(body) > 0 {
			if al, err = parseAliases(body); err != nil {
				refuse(err.Error())
				continue
			}
		}
		if !al.Empty() {
			if v.Aliases == nil {
				v.Aliases = map[string]Aliases{}
			}
			v.Aliases[in.Package.Name] = al
		}
		for name, t := range ms {
			tools[name] = append(tools[name], struct {
				src  Source
				tool scope.MCPTool
			}{src, t})
		}
		for name, body := range ts {
			offers["template"][name] = append(offers["template"][name], offer{src, body})
		}
		for name, body := range qs {
			offers["query"][name] = append(offers["query"][name], offer{src, body})
		}
	}
	for kind, byName := range offers {
		dst := v.Templates
		if kind == "query" {
			dst = v.Queries
		}
		for name, offs := range byName {
			_, module := v.From[kind+":"+name]
			if len(offs) == 1 && !module {
				dst[name] = offs[0].body
				v.From[kind+":"+name] = offs[0].src
				continue
			}
			col := Collision{Kind: kind, Name: name}
			for _, o := range offs {
				q := o.src.Name + "/" + name
				body := o.body
				if kind == "template" {
					body = vocab.Renamed(body, q)
				}
				dst[q] = body
				v.From[kind+":"+q] = o.src
				col.Sources = append(col.Sources, o.src)
			}
			if module {
				col.Sources = append(col.Sources, v.From[kind+":"+name])
			}
			v.Collisions = append(v.Collisions, col)
			v.Clashes = append(v.Clashes, fmt.Sprintf("the %s %q is brought by %s: neither is offered as %q; use <package>/%s, or remove one from claims.allowedPackages",
				kind, name, strings.Join(col.Packages(), " and "), name, name))
		}
	}
	for name, ts := range tools {
		if len(ts) > 1 {
			var who []string
			for _, t := range ts {
				who = append(who, t.src.Name)
			}
			sort.Strings(who)
			v.Clashes = append(v.Clashes, fmt.Sprintf("the MCP tool %q is offered by %s: neither is served", name, strings.Join(who, " and ")))
			continue
		}
		v.MCPTools[name] = ts[0].tool
		v.From["mcp:"+name] = ts[0].src
	}
	sort.Strings(v.Clashes)
	sort.Slice(v.Collisions, func(i, j int) bool {
		a, b := v.Collisions[i], v.Collisions[j]
		if a.Kind != b.Kind {
			return a.Kind < b.Kind
		}
		return a.Name < b.Name
	})
	return v, nil
}

// addModules adds the Words of the admitted modules.
func (v *Vocabulary) addModules(names []string) error {
	for _, name := range names {
		m, ok := module.Lookup(name)
		if !ok {
			return fmt.Errorf("claims.allowedModules names the module %q, which this cockpit binary does not link", name)
		}
		src := Source{Package: "module:" + name, Name: "module " + name, Dir: "built in"}
		ts, err := m.Templates()
		if err != nil {
			return err
		}
		qs, err := m.Queries()
		if err != nil {
			return err
		}
		for kind, words := range map[string]map[string][]byte{"template": ts, "query": qs} {
			dst := v.Templates
			if kind == "query" {
				dst = v.Queries
			}
			for w, body := range words {
				key := kind + ":" + w
				if prev, dup := v.From[key]; dup {
					return fmt.Errorf("two allowed vocabularies offer the %s %q: %s and %s", kind, w, prev.Name, src.Name)
				}
				dst[w] = body
				v.From[key] = src
			}
		}
	}
	return nil
}

// PackageCollision is one name an allowed package shares with another allowed package: neither is
// offered under the plain name, each as <package>/<name>.
type PackageCollision struct {
	With string `json:"with"` // the other package, name@label
	Kind string `json:"kind"` // template or query
	Name string `json:"name"`
}

// CollisionsByPackage lists, per package id, the names it shares with each other package of voc: what a
// listing of packages shows beside each one (ui list; kton-review on #293, PRINCIPLES.md 3: the listing
// only attaches it).
func CollisionsByPackage(voc *Vocabulary) map[string][]PackageCollision {
	out := map[string][]PackageCollision{}
	if voc == nil {
		return out
	}
	for _, c := range voc.Collisions {
		for _, a := range c.Sources {
			for _, b := range c.Sources {
				if a.Package != b.Package {
					out[a.Package] = append(out[a.Package], PackageCollision{With: b.Display(), Kind: c.Kind, Name: c.Name})
				}
			}
		}
	}
	return out
}
