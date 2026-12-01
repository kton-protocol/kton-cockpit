package packages

import (
	"encoding/json"
	"fmt"

	"github.com/kton-protocol/kton-cockpit/internal/vocab"
)

// Aliases are one admitted package's own CURIE prefixes and terms (its alias file, kton.dev/aliases/v0,
// which ktonpkg carries since v0.7.0). The type lives in vocab, which the core and the index reach without
// reaching ktonpkg; it is the same type here.
type Aliases = vocab.Aliases

// parseAliases reads a package's alias file. Template short names are refused: the kernel prefers a
// template alias over a real template name, which is how one package could redirect another's say.
func parseAliases(body []byte) (Aliases, error) {
	var f struct {
		Aliases
		Templates map[string]string `json:"templates"`
	}
	if err := json.Unmarshal(body, &f); err != nil {
		return Aliases{}, fmt.Errorf("its alias file is not read: %w", err)
	}
	if len(f.Templates) > 0 {
		return Aliases{}, fmt.Errorf("its alias file names template short names; a package may not (they would apply across packages)")
	}
	return f.Aliases, nil
}

// ResolvedTemplate is a package template with its predicate, context and signerRoles resolved through
// the package's own aliases, so the shared template set receives full IRIs and needs no package alias
// (a role the set cannot resolve makes nekton refuse the template, kton-review F1 on #260). Every other
// member of the template is kept as it is.
func ResolvedTemplate(b []byte, a Aliases) []byte {
	if a.Empty() {
		return b
	}
	var m map[string]json.RawMessage
	if json.Unmarshal(b, &m) != nil {
		return b
	}
	changed := false
	for _, k := range []string{"predicate", "context"} {
		var s string
		if raw, ok := m[k]; !ok || json.Unmarshal(raw, &s) != nil || s == "" {
			continue
		}
		if r := a.Resolve(s); r != s {
			m[k], _ = json.Marshal(r)
			changed = true
		}
	}
	var roles []string
	if raw, ok := m["signerRoles"]; ok && json.Unmarshal(raw, &roles) == nil {
		rolesChanged := false
		for i, r := range roles {
			if full := a.Resolve(r); full != r {
				roles[i], rolesChanged = full, true
			}
		}
		if rolesChanged {
			m["signerRoles"], _ = json.Marshal(roles)
			changed = true
		}
	}
	if !changed {
		return b
	}
	out, err := json.Marshal(m)
	if err != nil {
		return b
	}
	return out
}
