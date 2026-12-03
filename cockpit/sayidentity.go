package cockpit

import (
	"github.com/kton-protocol/kton-cockpit/internal/binaries"
	"github.com/kton-protocol/kton-cockpit/internal/config"
)

// IdentityField names who is speaking. A claim is signed, so the signature already says it; asking
// for it again only invites a value that disagrees with the signature. When a template declares it
// and the request leaves it out, say fills it with the identity it signs as (SPEC §8.7): the
// session of .kton/local/identity.json, or the key name a request acts as. Given explicitly, it is
// kept. Every form of say gets this: the shell, the JSON argument and the MCP tool.
const IdentityField = "by-session"

// FillIdentity sets fields[IdentityField] when template declares it and it is empty, and reports
// whether it did.
func FillIdentity(cfg *config.Config, template, as string, fields map[string]string) bool {
	return fillIdentity(binaries.New(cfg), cfg, template, as, fields)
}

// fillIdentity is FillIdentity over the template set of the call's Runner, which say resolves once.
func fillIdentity(r *binaries.Runner, cfg *config.Config, template, as string, fields map[string]string) bool {
	if fields == nil || fields[IdentityField] != "" || !templateDeclares(r, template, IdentityField) {
		return false
	}
	who := cfg.Identity.SessionID
	if as != "" {
		who = as
	}
	if who == "" {
		return false
	}
	fields[IdentityField] = who
	return true
}

// templateDeclares reports whether the template name of the set say signs with has a field called field:
// the repository's own and an admitted package's, as binaries.Runner.Templates offers them.
func templateDeclares(r *binaries.Runner, name, field string) bool {
	set, err := r.Templates()
	if err != nil {
		return false
	}
	t, ok := set.Get(name)
	_, has := t.Fields[field]
	return ok && has
}
