package cli

// initscaffold.go is what `init` sets up beyond the configuration, so that the three verbs work in
// the repository it was run in: the .kton/ tree (ADR-016), the claim templates the configuration
// allows, .kton/.gitignore, and the signing identity when the machine's key folder holds exactly one.
// It writes nothing that exists already.

import (
	"embed"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/kton-protocol/kton-cockpit/cockpit"
	"github.com/kton-protocol/kton-cockpit/internal/config"
)

// The same files as uat/participant-skeleton/templates; TestInitTemplates_MatchTheSkeleton keeps
// them so.
//
//go:embed skeleton/templates/*.json skeleton/gitignore
var skeletonTemplates embed.FS

// scaffold makes the .kton/ tree, writes the allowed templates that are missing and .kton/.gitignore,
// and binds an identity when ~/.kton-keys holds exactly one. It returns what a person should know or
// do next.
func scaffold(root string, raw *config.Raw) ([]string, error) {
	var notes []string
	lay := config.Layout(root, *raw)
	for _, d := range []string{lay.PlanktonDir, lay.NektonDir, lay.TemplatesDir, filepath.Join(lay.KeysDir, "self"), lay.LocalDir} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			return nil, err
		}
	}

	for _, name := range raw.Claims.AllowedTemplates {
		dst := filepath.Join(lay.TemplatesDir, name+".json")
		if _, err := os.Stat(dst); err == nil {
			continue
		}
		b, err := skeletonTemplates.ReadFile("skeleton/templates/" + name + ".json")
		if err != nil {
			continue // not one this binary carries; the operator brings it
		}
		if err := os.WriteFile(dst, b, 0o644); err != nil {
			return nil, err
		}
		notes = append(notes, fmt.Sprintf("wrote %s/%s.json", config.Rel("templates"), name))
	}

	ignore := filepath.Join(lay.KtonDir, ".gitignore")
	if _, err := os.Stat(ignore); os.IsNotExist(err) {
		b, _ := skeletonTemplates.ReadFile("skeleton/gitignore")
		if err := os.WriteFile(ignore, b, 0o644); err != nil {
			return nil, err
		}
		notes = append(notes, "wrote .kton/.gitignore (.kton/local/ is this checkout's own and never shared)")
	}

	if _, err := os.Stat(config.IdentityPath(root)); err == nil {
		return notes, nil // this checkout signs already
	}
	ring := cockpit.KeysDir()
	ids := cockpit.Identities(ring)
	switch len(ids) {
	case 1:
		pubs, err := cockpit.BindIdentity(root, ids[0], ring)
		if err != nil {
			return nil, err
		}
		notes = append(notes, fmt.Sprintf("signing as %s (%s), trusted in tier self", ids[0], filepath.Join(ring, ids[0]+".key")))
		notes = append(notes, fmt.Sprintf("public keys %s — commit them, a peer verifies with them", strings.Join(pubs, ", ")))
	case 0:
		notes = append(notes, "no signing identity yet: run `cockpit keygen <name>` — it binds itself here and trusts itself in tier self")
	default:
		notes = append(notes, fmt.Sprintf("several identities in %s (%s): run `cockpit keygen <name>` with the one this checkout signs with",
			ring, strings.Join(ids, ", ")))
	}
	return notes, nil
}
