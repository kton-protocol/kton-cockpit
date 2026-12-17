package fetchmod

// locations.go says which claims are locations. The cockpit holds no vocabulary of its own (PRINCIPLES.md 4), so
// the predicate is not a term built in here, as `kton fetch`'s dcat:downloadURL was: an installed claim template
// that declares a field named `url` describes a location, its predicate (resolved through the alias file, as say
// signs it) is the predicate of such a claim, and the claim's `url` value is where the bytes are suggested to be.
// The cockpit's located-at template (.kton/templates/located-at.json) is one; every installed template that
// declares the field counts, each with its own predicate.

import (
	"errors"
	"strings"

	ntemplate "kton.dev/nekton/template"
)

// URLField is the template field a location claim carries its URL in.
const URLField = "url"

// locationTemplate is one installed template that describes a location: its name, its resolved predicate and the
// object field the URL is in.
type locationTemplate struct {
	Name, Predicate, Field string
}

// locationTemplates are the templates of set that describe a location, by name.
func locationTemplates(set ntemplate.Set) []locationTemplate {
	var out []locationTemplate
	for _, name := range set.Names() {
		t, ok := set.Get(name)
		if !ok || strings.TrimSpace(t.Predicate) == "" || t.IsSeed() {
			continue
		}
		if f, has := t.Fields[URLField]; !has || f.Type == "file" {
			continue
		}
		out = append(out, locationTemplate{Name: t.Name, Predicate: set.Resolve(t.Predicate), Field: URLField})
	}
	return out
}

// errNoLocationTemplate is the refusal where no installed template describes a location.
var errNoLocationTemplate = errors.New("no installed claim template describes a location, so no claim can say where " +
	"bytes are: fetch reads the claims of a template that declares a `" + URLField + "` field (such as the located-at " +
	"template, .kton/templates/located-at.json); install one")

func kindNames(kinds []locationTemplate) string {
	names := make([]string, len(kinds))
	for i, k := range kinds {
		names[i] = k.Name
	}
	return strings.Join(names, ", ")
}
