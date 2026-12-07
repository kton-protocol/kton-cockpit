package verify

import (
	"fmt"
	"path/filepath"
	"strings"

	"github.com/kton-protocol/kton-cockpit/internal/config"
	"github.com/kton-protocol/kton-cockpit/internal/keyload"
	"kton.dev/plankton/core"
)

// OwnKeyWarnings names each signing key of this checkout whose public half no configured trust tier
// holds: what it signs verifies into no tier here, so every answer read here leaves it out, the index
// views included (userinterface W3: a clone that trusted only another lane's keys got 0 rows and no
// word why). It warns and never refuses. A key that cannot be read, or a tier that cannot, is not named
// here: doctor names those.
func OwnKeyWarnings(cfg *config.Config) []string {
	var out []string
	for _, k := range []struct{ path, what string }{
		{cfg.NektonKey, "claims"}, {cfg.PlanktonKey, "fotons"},
	} {
		if k.path == "" {
			continue
		}
		pub, err := keyload.PublicKey(k.path)
		if err != nil {
			continue
		}
		tier, err := TierOfKey(cfg, pub)
		if err != nil || tier != "" {
			continue
		}
		out = append(out, fmt.Sprintf("this checkout's own %s (key %s, %s) are left out of every answer here: no trust tier holds its public half (`cockpit keygen` puts its public half into tier self)",
			k.what, core.KeyIDHex(pub), relTo(cfg.RepoRoot, k.path)))
	}
	return out
}

func relTo(root, p string) string {
	if r, err := filepath.Rel(root, p); err == nil && !strings.HasPrefix(r, "..") {
		return filepath.ToSlash(r)
	}
	return p
}
