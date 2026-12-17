package raymod

import (
	"context"
	"os"
	"path/filepath"

	"github.com/gitmick/ktonpkg"
	"github.com/gitmick/ktonpkg/scope"

	"github.com/kton-protocol/kton-cockpit/cockpit"
	"github.com/kton-protocol/kton-cockpit/cockpit/workflowmod"
	"github.com/kton-protocol/kton-cockpit/internal/config"
	"github.com/kton-protocol/kton-cockpit/internal/packages"
)

// InstallRequest names the package to install and where it becomes runnable.
type InstallRequest struct {
	Path  string `json:"path" jsonschema:"the package directory (scope format), absolute or relative to the repository"`
	Allow bool   `json:"allow,omitempty" jsonschema:"also add the package to claims.allowedPackages"`
	As    string `json:"as,omitempty" jsonschema:"optional: sign the scope seed and the installed claim as this key of identity.keyring, as say --as takes it"`
	// Into is the target: only repo (the default); federation sources are never written.
	Into string `json:"into,omitempty" jsonschema:"optional: where the package becomes runnable; only repo (the default)"`
	// DryRun reads and checks the package and writes nothing (what the bridge's ray.read did).
	DryRun bool `json:"dryRun,omitempty" jsonschema:"optional: read and check the package, write and sign nothing"`
}

// InstallResult is the general install's report and where the target placed the package; for a dry run, what
// would be installed.
type InstallResult struct {
	*workflowmod.InstallResult
	Where  string `json:"where,omitempty"`
	DryRun bool   `json:"dryRun,omitempty"`
}

// Install installs a ray's package (cockpit ray install): the general install of packages (kept whole under
// .kton/packages/<name>@<revision>, its records taken in, its scope opened, the installed claim), then the
// target's own placing. Only the scope format is read: an old Bundle (kton-package/1) is refused package.format.
func Install(ctx context.Context, c *cockpit.Cockpit, in InstallRequest) (*InstallResult, error) {
	cfg, err := c.Config(ctx)
	if err != nil {
		return nil, err
	}
	if err := verb(cfg, "install"); err != nil {
		return nil, err
	}
	target, err := openTarget(c, cfg, in.Into)
	if err != nil {
		return nil, err
	}
	if in.Path == "" {
		return nil, cockpit.Refuse("argument", "", "ray install needs the package directory")
	}
	p, err := openScope(cfg, in.Path)
	if err != nil {
		return nil, err
	}
	if in.DryRun {
		return dryRun(p)
	}
	gen, err := workflowmod.Install(ctx, c, workflowmod.InstallRequest{Path: in.Path, Allow: in.Allow, As: in.As})
	if err != nil {
		return nil, err
	}
	kept, err := scope.Open(filepath.Join(cfg.RepoRoot, filepath.FromSlash(gen.Dir)))
	if err != nil {
		return nil, cockpit.Refuse("io", "", "%v", err)
	}
	where, err := target.Install(cockpit.AfterStored(ctx), kept)
	if err != nil {
		return nil, cockpit.Refuse("ray.target", "SPEC §12.11", "the package is installed, but the target did not place it: %v", err)
	}
	return &InstallResult{InstallResult: gen, Where: where}, nil
}

// openScope opens a package in the scope format; a Bundle (kton-package/1) is package.format, naming the
// conversion, and anything else package.unreadable.
func openScope(cfg *config.Config, dir string) (*scope.Package, error) {
	abs := dir
	if !filepath.IsAbs(abs) {
		abs = filepath.Join(cfg.RepoRoot, abs)
	}
	p, err := scope.Open(abs)
	if err == nil {
		return p, nil
	}
	if _, berr := ktonpkg.Open(abs); berr == nil {
		return nil, cockpit.Refuse("package.format", "SPEC §12.11",
			"%s is an old Bundle package (kton-package/1), which rays no longer read: convert it to the scope format "+
				"(ktonpkg scope.FromBundle, as ray extract writes) and install that", dir)
	}
	return nil, cockpit.Refuse("package.unreadable", "", "%s is not a package in the scope format: %v", dir, err)
}

// dryRun is what installing p would install, checked as Install checks it, with nothing written.
func dryRun(p *scope.Package) (*InstallResult, error) {
	if probs := p.Verify(); len(probs) > 0 {
		return nil, cockpit.Refuse("package.invalid", "", "the package fails its structural check (%d finding(s)), first: %s", len(probs), probs[0])
	}
	rev, seal, err := p.Sealed()
	if err != nil {
		return nil, cockpit.Refuse("package.unsealed", "", "%v — only a sealed revision can be installed", err)
	}
	gen := &workflowmod.InstallResult{Package: p.ID, Name: p.Name, Label: rev.Label, Revision: rev.ID, Seal: seal.ID,
		Dir: filepath.ToSlash(filepath.Join(packages.Dir, p.Name+"@"+rev.Label))}
	gen.Profile, _ = rev.Profile()
	gen.Ray, _ = rev.RayID()
	return &InstallResult{InstallResult: gen, DryRun: true}, nil
}

// ExportRequest names a potential a place holds and where its package goes.
type ExportRequest struct {
	From string `json:"from,omitempty" jsonschema:"where the potential is held: repo (the default) or a name ray.sources lists"`
	// Ref is the potential: for the repository an installed package, by name or <name>@<revision>.
	Ref   string `json:"ref" jsonschema:"the potential: for the repository an installed package, <name> or <name>@<revision>"`
	Name  string `json:"name" jsonschema:"the package's name"`
	Label string `json:"label,omitempty" jsonschema:"optional: the revision"`
	To    string `json:"to" jsonschema:"the directory the package is written to; must not exist"`
}

// ExportResult reports the package written.
type ExportResult struct {
	Dir      string `json:"dir"`
	Package  string `json:"package"`
	Name     string `json:"name"`
	Label    string `json:"label"`
	Revision string `json:"revision"`
	Seal     string `json:"seal"`
	Ray      string `json:"ray,omitempty"`
}

// Export writes a potential a place holds as a package in the scope format (cockpit ray export). For the
// repository it is an installed revision, copied out unchanged with its seal verified, so its name and
// revision are the package's own. It records no claim in the repository.
func Export(ctx context.Context, c *cockpit.Cockpit, in ExportRequest) (*ExportResult, error) {
	cfg, err := c.Config(ctx)
	if err != nil {
		return nil, err
	}
	if err := verb(cfg, "export"); err != nil {
		return nil, err
	}
	if in.Ref == "" || in.Name == "" || in.To == "" {
		return nil, cockpit.Refuse("argument", "", "ray export needs the potential, --name and --to")
	}
	to := in.To
	if !filepath.IsAbs(to) {
		to = filepath.Join(cfg.RepoRoot, filepath.FromSlash(to))
	}
	if _, err := os.Stat(to); err == nil {
		return nil, cockpit.Refuse("ray.exists", "SPEC §12.11", "%s already exists — an exported package is written new", in.To)
	}
	target, err := exportPlace(c, cfg, in.From)
	if err != nil {
		return nil, err
	}
	p, err := target.Export(ctx, in.Ref)
	if err != nil {
		return nil, err
	}
	rev, seal, err := p.Sealed()
	if err != nil {
		return nil, cockpit.Refuse("package.unsealed", "", "%v", err)
	}
	if in.Name != p.Name || (in.Label != "" && in.Label != rev.Label) {
		return nil, cockpit.Refuse("argument", "SPEC §12.11",
			"%s is copied out unchanged: it is %s revision %s, not %s %s", in.Ref, p.Name, rev.Label, in.Name, in.Label)
	}
	if err := os.CopyFS(to, os.DirFS(p.Dir)); err != nil {
		_ = os.RemoveAll(to)
		return nil, cockpit.Refuse("io", "", "writing the package: %v", err)
	}
	cp, err := scope.Open(to)
	if err == nil {
		if probs := cp.Verify(); len(probs) > 0 {
			err = cockpit.Refuse("package.invalid", "", "the copy fails its check, first: %s", probs[0])
		}
	}
	if err != nil {
		_ = os.RemoveAll(to)
		return nil, err
	}
	out := &ExportResult{Dir: in.To, Package: p.ID, Name: p.Name, Label: rev.Label, Revision: rev.ID, Seal: seal.ID}
	out.Ray, _ = rev.RayID()
	return out, nil
}

// exportPlace is the target a potential is read back from: the repository, or a place ray.sources lists whose
// kind a linked unit brings a target for.
func exportPlace(c *cockpit.Cockpit, cfg *config.Config, from string) (RayTarget, error) {
	if from == "" || from == repoSource {
		return openTarget(c, cfg, repoSource)
	}
	sec, err := sectionOf(cfg)
	if err != nil {
		return nil, err
	}
	if !contains(sec.Sources, from) {
		return nil, cockpit.Refuse("ray.source.off", "SPEC §12.11", "--from %s: ray.sources does not list it (it lists %s)", from, listed(sec.Sources))
	}
	spec := *federationSource(cfg, from)
	open, ok := targetOf(spec.Kind)
	if !ok {
		return nil, absentPlace("target", spec)
	}
	return open(c, spec)
}

func contains(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}
