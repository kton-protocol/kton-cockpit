package workflowmod

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/gitmick/ktonpkg/scope"

	"github.com/kton-protocol/kton-cockpit/cockpit"
	"github.com/kton-protocol/kton-cockpit/cockpit/module"
	"github.com/kton-protocol/kton-cockpit/internal/binaries"
	"github.com/kton-protocol/kton-cockpit/internal/cliargs"
	"github.com/kton-protocol/kton-cockpit/internal/config"
	"github.com/kton-protocol/kton-cockpit/internal/packages"
	"github.com/kton-protocol/kton-cockpit/internal/termsafe"
)

// Installing is where the two nektons meet. The package is its author's nekton; what this
// repository does with it is written into this repository's own. Install keeps the package whole
// under packages/<name>@<revision>/ (so it stays checkable as received), takes its records into
// this repository's registries (federation: union by hash, nothing rewritten), opens this
// repository's scope for it — named <name>@<revision>, the seed carries only the name — and says,
// in that scope, what was installed: the revision and the seal that fixes its state.

// InstallRequest names the package to install: a directory in the scope format.
type InstallRequest struct {
	Path string `json:"path" jsonschema:"the package directory to install (scope format), absolute or relative to the repository"`
	// Allow also admits the package in this repository's configuration (claims.allowedPackages), so
	// its templates and queries are in use. The operator's decision, made explicitly.
	Allow bool `json:"allow,omitempty" jsonschema:"also add the package to claims.allowedPackages, so its templates and queries are used"`
	// As names the key of identity.keyring that signs what the install signs (its scope's seed and the
	// installed claim), as say --as takes it (SPEC §8.7); empty for the checkout's own key.
	As string `json:"as,omitempty" jsonschema:"optional: sign the scope seed and the installed claim as this key of identity.keyring (<name>-claims.key), as say --as takes it"`
	// Via is the module installing the package (ADR-015 section 1). A package whose profile a linked
	// module claims is that module's to install: plain install refuses it and names the command.
	Via string `json:"-"`
}

// InstallResult reports an installation.
type InstallResult struct {
	Package  string `json:"package"`
	Name     string `json:"name"`
	Label    string `json:"label"`
	Revision string `json:"revision"`
	Profile  string `json:"profile,omitempty"`
	Seal     string `json:"seal"`
	Head     string `json:"head"`
	Ray      string `json:"ray,omitempty"`
	Dir      string `json:"dir"`
	Scope    string `json:"scope"`
	// ClaimID is the `installed` claim. Empty when no allowed package brings that template yet —
	// then Note says what to allow; the package is installed regardless.
	ClaimID string `json:"claimId,omitempty"`
	// AlreadyInstalled means this exact package was installed before; nothing was copied again.
	AlreadyInstalled bool `json:"alreadyInstalled,omitempty"`
	// Allowed reports whether claims.allowedPackages names this package, so its templates and
	// queries are in use here.
	Allowed bool `json:"allowed"`
	// AllowedNow means this call added the package to claims.allowedPackages (--allow).
	AllowedNow bool   `json:"allowedNow,omitempty"`
	Note       string `json:"note,omitempty"`
	// Warnings are what the install did not stop: an allowed package that brings a template or query
	// name another allowed package brings, so neither is offered under the plain name.
	Warnings []string `json:"warnings,omitempty"`
}

const installedTemplate = "installed"

// Install installs a package.
func Install(ctx context.Context, c *cockpit.Cockpit, in InstallRequest) (*InstallResult, error) {
	cfg, err := c.Config(ctx)
	if err != nil {
		return nil, err
	}
	// The key that signs the scope's seed and the installed claim is named (--as, checked as say --as checks
	// it) and opened before anything is written: an unknown or untrusted name, or a locked key (no
	// passphrase, or a wrong one), refuses the install with the repository as it was (ADR-021 section 4).
	signKey, err := cockpit.KeyAs(cfg, in.As)
	if err != nil {
		return nil, err
	}
	if err := cockpit.UnlockKeys(binaries.New(cfg), signKey); err != nil {
		return nil, err
	}
	// An install writes the package folder, the configuration, the package's records, its scope's seed
	// and the claim that it was installed. It holds the claims lock throughout, so two installs at once
	// neither race on the folder nor seed two scopes of one name nor chain onto one head, and reads the
	// configuration again under it, so neither loses the other's admission (kton-review M2 on #183).
	unlockClaims, lerr := binaries.New(cfg).LockClaims()
	if lerr != nil {
		return nil, cockpit.Refuse("store", "", "%v", lerr)
	}
	defer unlockClaims()
	if cfg, err = c.Config(ctx); err != nil {
		return nil, err
	}
	if in.Path == "" {
		return nil, cockpit.Refuse("argument", "", "install needs the package directory")
	}
	src := in.Path
	if !filepath.IsAbs(src) {
		src = filepath.Join(cfg.RepoRoot, src)
	}
	p, err := scope.Open(src)
	if err != nil {
		return nil, cockpit.Refuse("package.unreadable", "", "%s is not a package in the scope format: %v", in.Path, err)
	}
	if probs := p.Verify(); len(probs) > 0 {
		return nil, cockpit.Refuse("package.invalid", "", "the package fails its structural check (%d finding(s)), first: %s", len(probs), probs[0])
	}
	rev, seal, err := p.Sealed()
	if err != nil {
		return nil, cockpit.Refuse("package.unsealed", "", "%v — only a sealed revision can be installed, since nothing else fixes what was installed", err)
	}
	// An act on another package's control is checked against the owner installed here (ktonpkg v0.9.13):
	// the owner is installed first, at the revision the act pins, and no later revision of it beside
	// (that one would be the one in use). Admission is not required here: it is the frontend's ceiling.
	// The packages it declares it requires (ktonpkg v0.10.0) are checked the same way: each installed here,
	// at the revision and head it names. Every unmet one is named, so one install shows all that is missing.
	installed, err := packages.Installations(cfg.RepoRoot)
	if err != nil {
		return nil, cockpit.Refuse("io", "", "reading the installed packages: %v", err)
	}
	if probs := packages.ForeignControlProblems(rev, packages.Latest(installed), installed); len(probs) > 0 {
		return nil, cockpit.Refuse("package.foreign", "", "%s acts on another package's control that is not installed as it pins (%d finding(s)), first: %s",
			p.Name, len(probs), probs[0])
	}
	if probs := packages.RequireProblems(rev, installed); len(probs) > 0 {
		return nil, cockpit.Refuse("package.requires", "SPEC §6", "%s requires packages that are not installed as it declares (%d finding(s)): %s",
			p.Name, len(probs), strings.Join(probs, "; "))
	}
	profile, _ := rev.Profile()
	if m, ok := module.ForProfile(profile); ok && in.Via != m.Name {
		return nil, cockpit.Refuse("package.module", "", "%s is a %s package, which the %s module installs: cockpit %s install %s",
			p.Name, strings.TrimPrefix(profile, "https://kton.dev/profile/"), m.Name, m.Name, in.Path)
	} else if !ok && in.Via != "" {
		return nil, cockpit.Refuse("package.module", "", "the %s module does not install %s packages; use cockpit install",
			in.Via, strings.TrimPrefix(profile, "https://kton.dev/profile/"))
	}
	out := &InstallResult{Package: p.ID, Name: p.Name, Label: rev.Label, Revision: rev.ID, Profile: profile,
		Seal: seal.ID, Head: fmt.Sprint(seal.Object["hash"])}
	out.Ray, _ = rev.RayID()
	out.Dir = filepath.ToSlash(filepath.Join(packages.Dir, p.Name+"@"+rev.Label))
	for _, id := range cfg.Raw.Claims.AllowedPackages {
		out.Allowed = out.Allowed || id == p.ID
	}

	dst := filepath.Join(cfg.RepoRoot, filepath.FromSlash(out.Dir))
	if have, err := scope.Open(dst); err == nil {
		if have.ID != p.ID {
			return nil, cockpit.Refuse("package.conflict", "", "%s is already taken by a different package (%s); this one is %s",
				out.Dir, have.ID, p.ID)
		}
		out.AlreadyInstalled = true
	} else if _, statErr := os.Stat(dst); statErr == nil {
		return nil, cockpit.Refuse("package.conflict", "", "%s exists and is not a package", out.Dir)
	} else if err := os.CopyFS(dst, os.DirFS(src)); err != nil {
		return nil, cockpit.Refuse("io", "", "copying the package: %v", err)
	}

	if in.Allow && !out.Allowed {
		if _, err := config.AllowPackage(cfg.RepoRoot, p.ID); err != nil {
			return nil, cockpit.Refuse("config", "", "adding %s to claims.allowedPackages: %v", p.ID, err)
		}
		cfg.Raw.Claims.AllowedPackages = append(cfg.Raw.Claims.AllowedPackages, p.ID)
		out.Allowed, out.AllowedNow = true, true
	}

	// The records go into this repository's registries from the copy, which is what stays here.
	kept, err := scope.Open(dst)
	if err != nil {
		return nil, cockpit.Refuse("io", "", "%v", err)
	}
	r := binaries.New(cfg)
	if err := cockpit.UnlockKeys(r, signKey); err != nil {
		return nil, err
	}
	if _, err := kept.Install(rev.Label, cfg.PlanktonDir, cfg.NektonDir); err != nil {
		return nil, cockpit.Refuse("kernel", "", "taking the package's records into this registry: %v", err)
	}
	// The package's records are in the registries: the rest (the scope, the installed claim, the commit)
	// runs to its end whatever the caller cancels (SPEC §6).
	ctx = cockpit.AfterStored(ctx)

	scopeName := p.Name + "@" + rev.Label
	scopeID, err := r.OwnScope(ctx, scopeName, signKey)
	if err != nil {
		return nil, cockpit.Refuse("scope.ambiguous", "", "%v", err)
	}
	if scopeID == "" {
		if scopeID, err = r.SeedScope(ctx, scopeName, signKey, ""); err != nil {
			return nil, cockpit.Refuse("kernel", "", "opening the scope %s: %v", scopeName, err)
		}
	}
	out.Scope = scopeID

	recorded := ""
	if chain, err := r.ScopeChain(ctx, scopeID); err == nil {
		for _, cl := range chain {
			if cl.Subject == out.Revision && strings.HasSuffix(cl.Predicate, "/"+installedTemplate) {
				recorded = cl.ID
			}
		}
	}
	if recorded != "" {
		out.ClaimID = recorded // installed before and said so; saying it again would only repeat it
	} else if cockpit.AllowsTemplate(cfg, installedTemplate) {
		said, err := cockpit.SayIn(ctx, cfg, r, signKey, out.Revision, installedTemplate, map[string]string{
			"package": out.Package, "seal": out.Seal, "head": out.Head, "ray": rayOrPackage(out),
			"name": out.Name, "label": out.Label,
		}, scopeName)
		if err != nil {
			return nil, err
		}
		out.ClaimID = said
	} else {
		out.Note = fmt.Sprintf("installed. No %q claim was written, which is fine: no allowed package brings that template. "+
			"Allow a vocabulary package that has it, and later installs are also recorded as claims", installedTemplate)
	}
	if !out.Allowed && bringsVocabulary(out.Profile) {
		out.Note = fmt.Sprintf("a vocabulary package: its templates and queries are used only once it is allowed — "+
			"run install again with --allow, or add %s to claims.allowedPackages", out.Package)
	}

	if out.Allowed {
		if voc, err := packages.Allowed(cfg.RepoRoot, cfg.Raw.Claims.AllowedPackages, cfg.Raw.Claims.AllowedModules); err == nil {
			for _, c := range voc.Collisions {
				for _, s := range c.Sources {
					if s.Package == out.Package {
						out.Warnings = append(out.Warnings, c.Reason())
						break
					}
				}
			}
		}
	}

	paths := []string{out.Dir, config.Rel("plankton"), config.Rel("nekton")}
	if out.AllowedNow {
		paths = append(paths, config.Rel(config.ConfigFile))
	}
	if _, err := cockpit.Persist(ctx, cfg, paths,
		"install: "+scopeName); err != nil {
		return nil, cockpit.Refuse(cockpit.StoreCode(err), "", "committing the installation failed: %v", err)
	}
	return out, nil
}

// rayOrPackage is what the installed claim's ray field names: the ray of a workflow, and for a
// package without one the package itself.
func rayOrPackage(in *InstallResult) string {
	if in.Ray != "" {
		return in.Ray
	}
	return in.Package
}

// bringsVocabulary says whether a package of this profile brings templates and queries that
// claims.allowedPackages admits: a templates package and a verticle, which brings them besides its
// viewers, controls and tools. The install report says whether such a package is allowed.
func bringsVocabulary(profile string) bool {
	return profile == scope.ProfileTemplates || profile == scope.ProfileVerticle
}

// FormatInstall is the human-readable report of an installation, the same for `cockpit install` and
// a module's install command.
func FormatInstall(out *InstallResult) string {
	g := termsafe.Graphic
	// Ids whole (sha256: and every hex digit): the claim, the seal and the scope are what a person copies into
	// the next command.
	whole := func(id string) string { return g(cliargs.ID(id)) }
	var b strings.Builder
	state := "installed"
	if out.AlreadyInstalled {
		state = "already installed"
	}
	fmt.Fprintf(&b, "%s %s, revision %s  →  %s\n", state, g(out.Name), g(out.Label), g(out.Dir))
	fmt.Fprintf(&b, "  package   %s\n", g(out.Package))
	fmt.Fprintf(&b, "  profile   %s\n", g(strings.TrimPrefix(out.Profile, "https://kton.dev/profile/")))
	fmt.Fprintf(&b, "  sealed    %s (head %s)\n", whole(out.Seal), whole(out.Head))
	if out.Ray != "" {
		fmt.Fprintf(&b, "  ray       %s\n", g(out.Ray))
	}
	fmt.Fprintf(&b, "  scope     %s@%s (%s)\n", g(out.Name), g(out.Label), whole(out.Scope))
	if out.ClaimID != "" {
		fmt.Fprintf(&b, "  recorded  installed, claim %s\n", whole(out.ClaimID))
	}
	if bringsVocabulary(out.Profile) {
		allowed := "no — its templates and queries are not in use"
		if out.AllowedNow {
			allowed = "yes, added to claims.allowedPackages — its templates and queries are in use"
		} else if out.Allowed {
			allowed = "yes — its templates and queries are in use"
		}
		fmt.Fprintf(&b, "  allowed   %s\n", allowed)
	}
	for _, w := range out.Warnings {
		fmt.Fprintf(&b, "\n  warning: %s\n", g(w))
	}
	if out.Note != "" {
		fmt.Fprintf(&b, "\n  note: %s\n", g(out.Note))
	}
	return b.String()
}
