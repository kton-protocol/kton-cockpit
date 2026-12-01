// Package vocab is the seam between the core and the vocabulary a module adds to the repository's own.
//
// The core reads the templates under .kton/templates and the alias file .kton/aliases.json of the
// repository; that is all a plain reader and writer of plankton and nekton needs. A module that brings
// more words (the packages module brings the templates of the installed packages the configuration
// admits) registers a TemplateProvider from its init, and a binary links it by importing the module
// (cockpit/defaults does). The core never imports a module. See PRINCIPLES.md at the repository root,
// principles 1 and 4.
//
// This is a leaf package: the standard library only, so the core, the index and a module all reach it
// without reaching each other.
package vocab

import (
	"context"
	"encoding/json"
	"strings"
	"sync"
)

// Aliases are one source's own CURIE prefixes and terms (its alias file, kton.dev/aliases/v0). They
// resolve that source's templates and fields only: no source's alias enters the set the repository's own
// templates resolve through, so one source cannot change what another's, or the repository's, words
// mean (kton-review A1 on #164).
// The index's view fingerprint marshals Aliases whole, so a field Resolve reads must be exported to
// reach it: an unexported one would change the view without a rebuild (kton-review on #265).
type Aliases struct {
	Prefixes map[string]string `json:"prefixes,omitempty"`
	Terms    map[string]string `json:"terms,omitempty"`
}

// Resolve is the kernel's resolution (nekton template.Set.Resolve) over these aliases alone: a term
// first, then a CURIE prefix; anything else, and an absolute IRI, as it is. An absolute IRI is the
// kernel's (isAbsoluteIRI): a valid scheme before "://", or one of urn, tag, did, mailto, http, https.
// "ex:a://b" is a CURIE of the prefix ex, not an IRI (kton #307).
func (a Aliases) Resolve(x string) string {
	if IsAbsoluteIRI(x) {
		return x
	}
	if v, ok := a.Terms[x]; ok {
		x = v
	}
	if i := strings.IndexByte(x, ':'); i >= 0 {
		if pfx, ok := a.Prefixes[x[:i]]; ok {
			return pfx + x[i+1:]
		}
	}
	return x
}

// fixedSchemes are the schemes the kernel signs as absolute IRIs without "//" (nekton template
// fixedSchemes, v0.5.1).
var fixedSchemes = map[string]bool{"urn": true, "tag": true, "did": true, "mailto": true, "http": true, "https": true}

// IsAbsoluteIRI mirrors nekton template.isAbsoluteIRI (v0.5.1; unexported there): an IRI no alias
// resolves further, scheme:// with a valid scheme or one of fixedSchemes.
func IsAbsoluteIRI(x string) bool {
	i := strings.IndexByte(x, ':')
	if i <= 0 || !validScheme(x[:i]) {
		return false
	}
	return strings.HasPrefix(x[i:], "://") || fixedSchemes[strings.ToLower(x[:i])]
}

// validScheme mirrors nekton template.validScheme (RFC 3986: a letter, then letters, digits, + - .).
func validScheme(sch string) bool {
	for i, r := range sch {
		letter := (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z')
		if !letter && (i == 0 || !((r >= '0' && r <= '9') || r == '+' || r == '-' || r == '.')) {
			return false
		}
	}
	return sch != ""
}

// Empty says the source defines no aliases.
func (a Aliases) Empty() bool { return len(a.Prefixes) == 0 && len(a.Terms) == 0 }

// Origin says where a provided template came from.
type Origin struct {
	Package  string // the source's id
	Name     string // the name it declares, which qualifies a clashing word: <Name>/<template>
	Dir      string
	Revision string // the sealed revision it came from (empty for a built-in module)
}

// Template is one template a provider offers.
type Template struct {
	// Name is the name the provider offers it under: the bare name its source declares, or the qualified
	// <Origin.Name>/<name> when two of the provider's own sources bring the same one.
	Name string
	// Body has the source's OWN aliases already applied to its predicate, context and signerRoles, so the
	// core compares predicates on resolved terms.
	Body   []byte
	Origin Origin
	// Aliases are the source's own; zero when it has none (its fields are resolved by them, SPEC §9.11).
	Aliases Aliases
}

// Selection is what the configuration admits (claims.allowedPackages, claims.allowedModules), copied so
// this package imports no configuration.
type Selection struct {
	RepoRoot string
	Packages []string
	Modules  []string
}

// Configured says the configuration admits something a provider would have to bring.
func (s Selection) Configured() bool { return len(s.Packages)+len(s.Modules) > 0 }

// Provided is what a provider offers.
type Provided struct {
	// Templates are in precedence order: the core's clash rule, one predicate and one template, keeps the
	// first.
	Templates []Template
	// Notes are sources the provider left out and why (refused packages, names two sources bring), for
	// doctor.
	Notes []string
	// Collisions are the template names two or more sources bring, none offered under the plain name.
	Collisions []Collision
}

// Collision is a name that several sources bring: Packages name them, for a refusal that says why the
// plain name is not offered.
type Collision struct {
	Kind     string
	Name     string
	Packages []string
	// Reason is the sentence a refusal gives.
	Reason string
}

// TemplateProvider adds templates to the repository's own. It never replaces or removes one: the core
// merges what it returns after the repository's templates.
type TemplateProvider interface {
	// Name is the module's name, which a refusal names when the configuration needs it and it is absent.
	Name() string
	Templates(ctx context.Context, sel Selection) (Provided, error)
}

var (
	mu        sync.RWMutex
	providers = map[string]TemplateProvider{}
)

// Register adds a provider. It is called from init, so a mistake is a programming error and panics.
func Register(p TemplateProvider) {
	mu.Lock()
	defer mu.Unlock()
	if p == nil || p.Name() == "" {
		panic("cockpit vocab: a provider needs a name")
	}
	if _, dup := providers[p.Name()]; dup {
		panic("cockpit vocab: the provider " + p.Name() + " is registered twice")
	}
	providers[p.Name()] = p
}

// Lookup is the provider registered under name.
func Lookup(name string) (TemplateProvider, bool) {
	mu.RLock()
	defer mu.RUnlock()
	p, ok := providers[name]
	return p, ok
}

// Renamed gives a template's JSON the name it is offered under: the kernel's template set keys a
// template by the name it declares, so a qualified name must be the declared one. A body that is not a
// JSON object is returned as it is, and the kernel reports it.
func Renamed(body []byte, name string) []byte {
	var m map[string]json.RawMessage
	if json.Unmarshal(body, &m) != nil {
		return body
	}
	n, _ := json.Marshal(name)
	m["name"] = n
	out, err := json.Marshal(m)
	if err != nil {
		return body
	}
	return out
}
