package cli

// readiness.go is the end of `doctor`: whether this repository is ready for the three verbs, and if
// not, the next steps in the order they are needed. The lines above it say what is configured; this
// says what that means for the person who just ran `init`.

import (
	"context"
	"encoding/hex"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"

	"github.com/kton-protocol/kton-cockpit/cockpit"
	"github.com/kton-protocol/kton-cockpit/cockpit/backend"
	"github.com/kton-protocol/kton-cockpit/cockpit/module"
	"github.com/kton-protocol/kton-cockpit/cockpit/show"
	"github.com/kton-protocol/kton-cockpit/internal/binaries"
	"github.com/kton-protocol/kton-cockpit/internal/config"
	"github.com/kton-protocol/kton-cockpit/internal/keyload"
	"github.com/kton-protocol/kton-cockpit/internal/packages"
	"github.com/kton-protocol/kton-cockpit/internal/termsafe"
)

type nextStep struct {
	must bool // the verbs fail or mislead until this is done
	text string
}

func readiness(ctx context.Context, cfg *config.Config) []nextStep {
	var steps []nextStep

	// What the configuration names that this build does not hold (ADR-033 section 1.2): a key nothing
	// declares is refused here (every other command only warns); a section or verb of a module this binary
	// does not link is said with module.absent's reason, and the verbs that do not need it still run.
	if b, err := os.ReadFile(config.ConfigPath(cfg.RepoRoot)); err == nil {
		keys := config.CheckKeys(b)
		for _, u := range keys.Unknown {
			steps = append(steps, nextStep{true, u.Text() + " — fix or remove it"})
		}
		for _, a := range keys.Absent {
			steps = append(steps, nextStep{false, "configured but absent: " + a.Reason})
		}
	}

	// The signing keys, and whether the repository trusts their public halves. Compared by key,
	// not by file name: a tier entry pointing at a copy is as good as one pointing at the original.
	trusted := map[string]bool{}
	for _, k := range cfg.TrustedKeys() {
		if k.ReadErr == nil {
			trusted[k.Hex] = true
		}
	}
	if cfg.Identity.SessionID == "" {
		steps = append(steps, nextStep{true, fmt.Sprintf("this checkout has no signing identity (%s) — run `cockpit keygen <name>`",
			config.Rel("local/"+config.IdentityFile))})
	}
	for _, k := range []struct{ path, what string }{
		{cfg.PlanktonKey, "fotons"}, {cfg.NektonKey, "claims"},
	} {
		if k.path == "" {
			continue
		}
		pub, err := publicOf(k.path)
		if err != nil {
			steps = append(steps, nextStep{true, fmt.Sprintf("no signing key for %s at %s — run `cockpit keygen <name>`",
				k.what, k.path)})
			continue
		}
		if !trusted[pub] {
			steps = append(steps, nextStep{true, fmt.Sprintf("this repository's own %s will not verify here: no trust tier holds the public half of %s (`cockpit keygen` names the line to add)",
				k.what, rel(cfg.RepoRoot, k.path))})
		}
	}

	// A template say serves: the repository's own, or one an admitted package brings (SPEC §9.11).
	// When that set cannot be read, say refuses every template, so doctor says that once rather than
	// name a missing file per template (kton-review N1 on #180).
	offered, offeredErr := binaries.New(cfg).Templates()
	if offeredErr != nil && len(cfg.Raw.Claims.AllowedTemplates) > 0 {
		steps = append(steps, nextStep{false, fmt.Sprintf("`say` will refuse every template: the vocabulary cannot be read (%v)", offeredErr)})
	}
	for _, t := range cfg.Raw.Claims.AllowedTemplates {
		if offeredErr != nil {
			break
		}
		if _, ok := offered.Get(t); ok {
			continue
		}
		if _, err := os.Stat(filepath.Join(cfg.TemplatesDir, t+".json")); err != nil {
			steps = append(steps, nextStep{false, fmt.Sprintf("`say` with template %s will be refused: no %s/%s.json",
				t, rel(cfg.RepoRoot, cfg.TemplatesDir), t)})
		}
	}

	// What the store holds, asked of the backend. One that cannot say (local mode) has nothing a
	// peer could read either, so there is nothing to warn about.
	{
		keys := privateKeyFiles(cfg)
		want := append([]string{config.Rel(config.ConfigFile)}, tierFilesIn(cfg)...)
		if sts, err := cockpit.StatusOf(ctx, cfg, append(keys, want...)); err == nil {
			st := map[string]string{}
			for _, s := range sts {
				st[s.Path] = s.State
			}
			var leaked, missing []string
			for _, p := range keys {
				if st[p] != backend.Untracked.String() {
					leaked = append(leaked, p)
				}
			}
			for _, p := range want {
				if st[p] == backend.Untracked.String() {
					missing = append(missing, p)
				}
			}
			if len(leaked) > 0 {
				steps = append(steps, nextStep{true, fmt.Sprintf("PRIVATE keys are persisted (%s) — remove them from the store's history and make new ones",
					strings.Join(leaked, ", "))})
			}
			if len(missing) > 0 {
				steps = append(steps, nextStep{false, fmt.Sprintf("not persisted yet: %s — a peer needs them to verify your records (%s backend: persist and share them)",
					strings.Join(missing, ", "), cfg.Raw.Repo.ModeOrDefault())})
			}
		}
	}

	// An admitted package signed by a key of the trusted ring: show leaves its label out, ring wins.
	if _, collisions, err := show.Packages(cfg); err == nil {
		for _, c := range collisions {
			steps = append(steps, nextStep{false, c})
		}
	}

	if why := binaries.MisplacedAliases(cfg); why != "" {
		steps = append(steps, nextStep{true, why})
	}
	if !cfg.Raw.Execution.Enabled() {
		steps = append(steps, nextStep{false, "optional: `cockpit pin <image>` runs every publish in a digest-pinned container, so the environment is observed, not asserted"})
	}
	// What a module says about itself (the index daemon near its memory limit, the machine's shared
	// index); an index.kind the binary has no module for is said too.
	if _, ok := module.Lookup("index"); !ok && cfg.Raw.Index.Kind == "oxigraph" {
		steps = append(steps, nextStep{false, "index.kind is oxigraph and this binary does not link the index module: import cockpit/defaults (or cockpit/indexmod) in the binary that embeds the cockpit"})
	}
	for _, m := range module.All() {
		if m.Notes != nil {
			for _, n := range m.Notes(ctx, cfg.RepoRoot) {
				steps = append(steps, nextStep{false, n})
			}
		}
	}

	// The admitted packages that contribute nothing, and the names offered only qualified: the rest
	// of the vocabulary works, so these are said, not blocking.
	if voc, err := packages.Allowed(cfg.RepoRoot, cfg.Raw.Claims.AllowedPackages, cfg.Raw.Claims.AllowedModules); err == nil {
		for _, r := range voc.Refused {
			if r.Superseded {
				// Another install of the package is used; this one is not (the reason ui list gives).
				steps = append(steps, nextStep{false, fmt.Sprintf("the allowed package %s at %s is not used: %s", orDefault(r.Name, r.Package), r.Dir, r.Reason)})
				continue
			}
			steps = append(steps, nextStep{false, fmt.Sprintf("the allowed package %s contributes nothing: %s", orDefault(r.Name, r.Package), r.Reason)})
		}
		for _, c := range voc.Clashes {
			steps = append(steps, nextStep{false, c})
		}
		for _, c := range binaries.New(cfg).TemplateClashes() {
			steps = append(steps, nextStep{false, c})
		}
		for _, line := range refusedTemplateLines(cfg) {
			steps = append(steps, nextStep{false, line})
		}
	}
	return steps
}

// printReadiness ends the text output, and returns errNotReady when a step marked ! is left.
func printReadiness(ctx context.Context, cfg *config.Config) error {
	steps := readiness(ctx, cfg)
	blocking := blocked(steps)
	if !blocking {
		fmt.Printf("\nready:          publish · say · ask\n")
	} else {
		fmt.Printf("\nnot ready:      the verbs fail or mislead until the steps marked ! are done\n")
	}
	for i, s := range steps {
		mark := " "
		if s.must {
			mark = "!"
		}
		fmt.Printf("  %s %d. %s\n", mark, i+1, graphicOnly(s.text))
	}
	if blocking {
		return errNotReady
	}
	return nil
}

func blocked(steps []nextStep) bool {
	for _, s := range steps {
		if s.must {
			return true
		}
	}
	return false
}

// publicOf is the hex public key of a private key file in either form the kernel reads, without a
// passphrase: an encrypted key shows its public half (ADR-021 section 1).
func publicOf(keyPath string) (string, error) {
	pub, err := keyload.PublicKey(keyPath)
	if err != nil {
		return "", err
	}
	return hex.EncodeToString(pub), nil
}

// tierFilesIn are the configured public keys that live inside the repository, repo-relative.
func tierFilesIn(cfg *config.Config) []string {
	var out []string
	for p := range cfg.TierPubkeys() {
		r, err := filepath.Rel(cfg.RepoRoot, p)
		if err != nil || strings.HasPrefix(r, "..") {
			continue
		}
		out = append(out, filepath.ToSlash(r))
	}
	sort.Strings(out)
	return out
}

// privateKeyFiles are private key files found anywhere under .kton/, repo-relative. There should be
// none (ADR-016: keys live in ~/.kton-keys); any that is persisted is reported as leaked.
func privateKeyFiles(cfg *config.Config) []string {
	var out []string
	filepath.WalkDir(cfg.KtonDir, func(p string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() && strings.EqualFold(filepath.Ext(d.Name()), ".key") {
			out = append(out, filepath.ToSlash(rel(cfg.RepoRoot, p)))
		}
		return nil
	})
	return out
}

func rel(root, p string) string {
	if r, err := filepath.Rel(root, p); err == nil {
		return filepath.ToSlash(r)
	}
	return p
}

// checkMadePath is checkPath for a directory publish or say creates when it first writes.
func checkMadePath(p string) string {
	if pathState(p) != stateOK {
		return graphicOnly(p) + "  [made on first write]"
	}
	return graphicOnly(p) + "  [ok]"
}

// refusedTemplateLines names each template the set refused, sorted, so a template that does not load
// is said where its author looks (doctor, say's overview), not only left out (kton-review N3 on #260).
func refusedTemplateLines(cfg *config.Config) []string {
	refused := binaries.New(cfg).RefusedTemplates()
	names := slices.Sorted(maps.Keys(refused))
	out := make([]string, 0, len(names))
	for _, n := range names {
		out = append(out, fmt.Sprintf("the template %s is refused, say cannot use it: %s", graphicOnly(n), graphicOnly(refused[n])))
	}
	return out
}

// graphicOnly writes each rune of s that is not graphic (C0 and C1 controls, DEL, a newline, a tab,
// a format character) as a Go escape, so text from someone else's template cannot move the cursor,
// recolour or forge a line of the output it is printed into (kton-review R1 on #262).
func graphicOnly(s string) string { return termsafe.Graphic(s) }

var graphicList = termsafe.GraphicList

// graphicLines escapes text made of several lines the renderer chose to keep (a multi-line answer):
// each line goes through graphicOnly, tabs stay, and the newlines between lines are kept. A newline
// that is only inside a value cannot be told apart here, so callers that print one value use graphicOnly.
func graphicLines(s string) string {
	lines := strings.Split(s, "\n")
	for i, l := range lines {
		parts := strings.Split(l, "\t")
		for j, p := range parts {
			parts[j] = graphicOnly(p)
		}
		lines[i] = strings.Join(parts, "\t")
	}
	return strings.Join(lines, "\n")
}
