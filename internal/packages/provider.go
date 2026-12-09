package packages

import (
	"context"
	"sort"

	"github.com/kton-protocol/kton-cockpit/internal/vocab"
)

// ModuleName is the name the packages module registers its template provider under, and the name a
// refusal gives when the configuration admits packages and no such module is linked.
const ModuleName = "packages"

// Provider adapts the installed packages (and the linked modules' words) to vocab.TemplateProvider. It
// does not register itself: cockpit/packagesmod does, so that a binary links package templates by
// importing that module while the core, which imports this package for the other package features, does
// not thereby get a provider.
type Provider struct{}

// Name is ModuleName.
func (Provider) Name() string { return ModuleName }

// Templates offers the templates of the packages and modules the selection admits, in the order the
// core's predicate-clash rule needs: the packages in the order the configuration admitted them
// (claims.allowedPackages), each one's templates by name. Each body has its package's own aliases
// applied to the predicate, context and signerRoles.
func (Provider) Templates(_ context.Context, sel vocab.Selection) (vocab.Provided, error) {
	voc, err := Allowed(sel.RepoRoot, sel.Packages, sel.Modules)
	if err != nil {
		return vocab.Provided{}, err
	}
	rank := map[string]int{}
	for i, id := range sel.Packages {
		if _, seen := rank[id]; !seen {
			rank[id] = i
		}
	}
	names := make([]string, 0, len(voc.Templates))
	for name := range voc.Templates {
		names = append(names, name)
	}
	sort.Slice(names, func(i, j int) bool {
		ri, rj := rank[voc.From["template:"+names[i]].Package], rank[voc.From["template:"+names[j]].Package]
		if ri != rj {
			return ri < rj
		}
		return names[i] < names[j]
	})
	var out vocab.Provided
	for _, name := range names {
		src := voc.From["template:"+name]
		al := voc.Aliases[src.Name]
		out.Templates = append(out.Templates, vocab.Template{
			Name:    name,
			Body:    ResolvedTemplate(voc.Templates[name], al),
			Origin:  vocab.Origin{Package: src.Package, Name: src.Name, Dir: src.Dir, Revision: src.Revision},
			Aliases: al,
		})
	}
	for _, r := range voc.Refused {
		if r.Superseded {
			out.Notes = append(out.Notes, "the package "+r.Name+" at "+r.Dir+" is not used: "+r.Reason)
			continue
		}
		out.Notes = append(out.Notes, "the package "+r.Name+" contributes nothing: "+r.Reason)
	}
	out.Notes = append(out.Notes, voc.Clashes...)
	for _, c := range voc.Collisions {
		out.Collisions = append(out.Collisions, vocab.Collision{Kind: c.Kind, Name: c.Name, Packages: c.Packages(), Reason: c.Reason()})
	}
	return out, nil
}
