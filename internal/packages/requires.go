package packages

import (
	"github.com/gitmick/ktonpkg/scope"
)

// RequireProblems checks every package rev declares it requires (ktonpkg v0.10.0, requires.json)
// against the packages installed here, with ktonpkg's scope.PackageRequireProblems: the package must be
// installed, at the revision the requirement names when it names one, sealed at the head it names when
// it names one. It is checked against the installed revision of that name at the label it names, else
// the latest installed one: another revision installed beside it does not matter, since a requirement
// names what must be here, not what is used. A requires claim that cannot be read is a problem.
func RequireProblems(rev *scope.Revision, installed []Installed) []string {
	reqs, err := rev.PackageRequires()
	if err != nil {
		return []string{err.Error()}
	}
	var out []string
	for _, q := range reqs {
		var named []Installed
		for _, in := range installed {
			if in.Package.Name == q.Package {
				named = append(named, in)
			}
		}
		if len(named) == 0 {
			out = append(out, scope.PackageRequireProblems(q, nil, scope.ClaimInfo{})...)
			continue
		}
		closest := named[0]
		if latest := Latest(named); len(latest) > 0 {
			closest = latest[len(latest)-1]
		}
		for _, in := range named {
			if q.At != "" && in.Revision.Label == q.At {
				closest = in
			}
		}
		out = append(out, scope.PackageRequireProblems(q, closest.Revision, closest.Seal)...)
	}
	return out
}
