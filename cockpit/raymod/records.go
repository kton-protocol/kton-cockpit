package raymod

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"

	"github.com/gitmick/ktonpkg/scope"

	"github.com/kton-protocol/kton-cockpit/cockpit"
	"github.com/kton-protocol/kton-cockpit/internal/binaries"
	"github.com/kton-protocol/kton-cockpit/internal/config"
	"github.com/kton-protocol/kton-cockpit/internal/packages"
)

// records is the built-in source and target (ADR-036 section 3): for repo modes git and local and federation
// kinds dir and git. It reads the cockpit's union, which holds the repository's records and every federation
// source's: a source adds a mapping and bytes, never trust.
type records struct {
	cfg *config.Config
	r   binaries.Reader
}

// recordKinds are the places records serves.
var recordKinds = []string{"git", "local", "dir"}

func init() {
	for _, k := range recordKinds {
		RegisterSource(k, func(c *cockpit.Cockpit, _ SourceSpec) (RaySource, error) { return openRecords(c) })
	}
	for _, k := range []string{"git", "local"} {
		RegisterTarget(k, func(c *cockpit.Cockpit, _ SourceSpec) (RayTarget, error) { return openRecords(c) })
	}
}

func openRecords(c *cockpit.Cockpit) (*records, error) {
	cfg, err := c.Config(context.Background())
	if err != nil {
		return nil, err
	}
	return &records{cfg: cfg, r: binaries.New(cfg)}, nil
}

// Resolve maps each end point to records: a foton id, or a unique start of one, is that record; a hash, or a
// repository file, is every record that produced those bytes. An end point with no record is ray.unrecorded.
func (s *records) Resolve(ctx context.Context, ends []string) ([]string, error) {
	var out []string
	for _, end := range ends {
		ids, err := s.resolve(ctx, end)
		if err != nil {
			return nil, err
		}
		out = append(out, ids...)
	}
	return out, nil
}

func (s *records) resolve(ctx context.Context, end string) ([]string, error) {
	hash := ""
	if strings.HasPrefix(end, "sha256:") {
		if f, err := s.r.FotonByID(ctx, end); err == nil && f != nil && f.ID == end {
			return []string{end}, nil
		}
		hash = end
	} else {
		id, err := s.byPrefix(ctx, end)
		if err != nil {
			return nil, err
		}
		if id != "" {
			return []string{id}, nil
		}
		h, _, err := cockpit.HashLocalFile(ctx, s.cfg, s.r, end)
		if err != nil || h == "" {
			return nil, cockpit.Refuse("argument", "", "%s is neither a hash, a foton id (or a unique start of one) nor a file in this repo", end)
		}
		hash = h
	}
	res, err := s.r.Producer(ctx, hash)
	if err != nil {
		return nil, cockpit.Refuse("kernel", "", "%v", err)
	}
	var ids []string
	for _, rec := range res.Records {
		ids = append(ids, rec.ID)
	}
	if len(ids) == 0 {
		return nil, cockpit.Refuse("ray.unrecorded", "SPEC §12.11", "no record produced %s: a ray is read only from recorded runs", end)
	}
	return ids, nil
}

// byPrefix is the one foton id starting with p ("" when none does); several are refused.
func (s *records) byPrefix(ctx context.Context, p string) (string, error) {
	if len(p) < 4 || strings.ContainsAny(p, "/.") {
		return "", nil
	}
	all, err := s.r.Records(ctx)
	if err != nil {
		return "", cockpit.Refuse("kernel", "", "%v", err)
	}
	var hit []string
	for _, rec := range all {
		if rec.FotonID != "" && strings.HasPrefix(strings.TrimPrefix(rec.FotonID, "sha256:"), p) {
			hit = append(hit, rec.FotonID)
		}
	}
	switch len(hit) {
	case 0:
		return "", nil
	case 1:
		return hit[0], nil
	}
	return "", cockpit.Refuse("argument", "", "%s starts %d foton ids: give more of the id", p, len(hit))
}

// Fetch gives the bytes of a file by hash, from where a record names it: the working tree or the repository's
// kept blobs, checked against the hash.
func (s *records) Fetch(ctx context.Context, hash string) ([]byte, error) {
	var paths []string
	for _, rel := range []func(context.Context, string) (*binaries.LineageResult, error){s.r.Producer, s.r.Uses} {
		res, err := rel(ctx, hash)
		if err != nil {
			return nil, err
		}
		for _, rec := range res.Records {
			f, err := s.r.FotonByID(ctx, rec.ID)
			if err != nil {
				continue
			}
			for _, file := range append(append([]binaries.FotonFile{}, f.Inputs...), f.Outputs...) {
				if file.Hash == hash {
					paths = append(paths, file.Path)
				}
			}
		}
	}
	var last error = fmt.Errorf("no record names a file with this hash")
	for _, p := range paths {
		b, err := cockpit.ReadRecorded(s.cfg.RepoRoot, p, hash)
		if err == nil {
			return b, nil
		}
		last = err
	}
	return nil, last
}

// Install places nothing beyond the general install: an installed package is runnable where packages' Install
// put it, .kton/packages/<name>@<revision>.
func (s *records) Install(_ context.Context, pkg *scope.Package) (string, error) {
	rel, err := filepath.Rel(s.cfg.RepoRoot, pkg.Dir)
	if err != nil {
		return "", err
	}
	return filepath.ToSlash(rel), nil
}

// Export is an installed package, by name or <name>@<revision>, as it was installed: its seal verified.
func (s *records) Export(_ context.Context, where string) (*scope.Package, error) {
	all, err := packages.List(s.cfg.RepoRoot)
	if err != nil {
		return nil, cockpit.Refuse("io", "", "reading the installed packages: %v", err)
	}
	var hit []packages.Installed
	for _, in := range all {
		if in.Package.Name == where || filepath.Base(in.Dir) == where {
			hit = append(hit, in)
		}
	}
	switch len(hit) {
	case 0:
		return nil, cockpit.Refuse("argument", "SPEC §12.11", "no installed package is %s", where)
	case 1:
	default:
		return nil, cockpit.Refuse("argument", "SPEC §12.11", "%s names %d installed revisions: give <name>@<revision>", where, len(hit))
	}
	p, err := scope.Open(filepath.Join(s.cfg.RepoRoot, filepath.FromSlash(hit[0].Dir)))
	if err != nil {
		return nil, cockpit.Refuse("package.unreadable", "", "%v", err)
	}
	if probs := p.Verify(); len(probs) > 0 {
		return nil, cockpit.Refuse("package.invalid", "", "the installed package fails its check, first: %s", probs[0])
	}
	if _, _, err := p.Sealed(); err != nil {
		return nil, cockpit.Refuse("package.unsealed", "", "%v", err)
	}
	return p, nil
}
