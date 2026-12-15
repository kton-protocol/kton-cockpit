package cockpit

import (
	"context"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/kton-protocol/kton-cockpit/cockpit/backend"
	"github.com/kton-protocol/kton-cockpit/internal/binaries"
	"github.com/kton-protocol/kton-cockpit/internal/config"
	"github.com/kton-protocol/kton-cockpit/internal/recordhook"
)

// AfterStored is the context a write runs under once its record or claims are stored: the caller's
// values without its cancel or deadline. What is stored is then committed, never left uncommitted
// because the caller gave up, and git is never killed mid-commit, which would leave .git/index.lock
// behind for every later write (SPEC §6). The steps that go to the network bound themselves instead:
// the hooks by hookWait (runHooks), git push by gitops' pushWait. Every other step is local.
// Every write that stores and then persists takes it, a module's too (a ray's claim, an install, a
// query run), so it is exported.
func AfterStored(ctx context.Context) context.Context { return context.WithoutCancel(ctx) }

// hookWait bounds the record hooks (evidence, the anchor) of one record after it is stored. The anchor's
// Rekor round trip is bounded by the kernel per request (30 s, kton's sigstore client); this bounds what
// honours its context, four such requests' worth, so a hook that never answers refuses (with the stored
// fields) rather than holding the write. A variable so a test can shorten it.
var hookWait = 2 * time.Minute

// runHooks runs the record hooks on a stored record under hookWait.
func runHooks(ctx context.Context, cfg *config.Config, r *binaries.Runner, id string, kind recordhook.Kind) (recordhook.Result, error) {
	ctx, cancel := context.WithTimeout(ctx, hookWait)
	defer cancel()
	return recordhook.Run(ctx, cfg, r, id, kind)
}

// persist makes paths durable through the backend repo.mode selected (ADR-008). The verbs do not
// know whether that is a commit and a push, a check-in, or nothing at all.
//
// Nothing under .kton/local/ is ever persisted, by any backend: it is this checkout's own (identity,
// kept/ and blobs/, which may hold licensed outputs, loaded-marks.json, the jobs journal), and the refusal does not rest
// on .gitignore (ADR-016, kton-review L1). Nor is .kton/ as a whole, which would include it.
//
// The public keys of tier self (.kton/keys/self/*.pub) go with every write: they are what a peer
// verifies this checkout's signatures with, and `trust add` on the peer reads them from there. keygen
// and init only write them into the working tree; the first write that carries a signature by them
// makes them durable with it (SPEC §5.6). Only regular files named *.pub are taken, never anything else
// in the folder; private keys live in the key folder outside the repository (ADR-016), and a
// configuration whose tier folder holds one, by extension or as this checkout's own key, does not load.
// A public key the repository's owner keeps out of it (git: ignored and not tracked) is neither taken nor
// forced: the write goes through, and one warning per write names the keys left out. Persist prints that
// warning on stderr; the verbs that answer with warnings (say, a batch, a seal) carry it there instead.
func Persist(ctx context.Context, cfg *config.Config, paths []string, message string) (backend.Revision, error) {
	rev, warning, err := persistWarned(ctx, cfg, paths, message)
	warnOnStderr(warning)
	return rev, err
}

// warnOut is where Persist and PersistStrict print a write's warning; a variable so a test can read it.
var warnOut io.Writer = os.Stderr

func warnOnStderr(warning string) {
	if warning != "" {
		fmt.Fprintln(warnOut, "warning: "+warning)
	}
}

// persistWarned is Persist that returns the write's warning instead of printing it: "" when every self
// public key went with the write.
func persistWarned(ctx context.Context, cfg *config.Config, paths []string, message string) (backend.Revision, string, error) {
	for _, p := range paths {
		if err := shareable(p); err != nil {
			return backend.Revision{}, "", err
		}
	}
	var warning string
	if len(paths) > 0 {
		keys := selfPublicKeys(cfg)
		if ig, ok := cfg.Backend.(backend.Ignorer); ok && len(keys) > 0 && cfg.Repo.Commit {
			// Never a reason for the write to fail: a key that cannot be judged is left out of it.
			switch ignored, err := ig.Ignored(ctx, cfg.Repo, keys); {
			case err != nil:
				warning = fmt.Sprintf("%s not committed: whether this repository ignores it could not be read (%v); "+
					"a peer's `trust add` does not find this checkout's key there until it is committed", strings.Join(keys, ", "), err)
				keys = nil
			case len(ignored) > 0:
				keys = slices.DeleteFunc(keys, func(k string) bool { return slices.Contains(ignored, k) })
				warning = fmt.Sprintf("%s not committed: this repository ignores it (.gitignore), so a peer's `trust add` "+
					"does not find this checkout's key there until it is committed", strings.Join(ignored, ", "))
			}
		}
		paths = append(slices.Clone(paths), keys...)
	}
	rev, err := cfg.Backend.Persist(ctx, cfg.Repo, paths, message)
	for _, n := range rev.Notes {
		fmt.Fprintln(warnOut, n)
	}
	return rev, warning, err
}

// selfPublicKeys are the repo-relative paths of tier self's public keys: the regular files named *.pub
// directly in .kton/keys/self/. A symlink, a folder, or a file of any other name is not one.
func selfPublicKeys(cfg *config.Config) []string {
	if cfg.RepoRoot == "" || cfg.KeysDir == "" {
		return nil
	}
	var out []string
	for _, p := range cfg.TierKeys("self") {
		fi, err := os.Lstat(p)
		if err != nil || !fi.Mode().IsRegular() {
			continue
		}
		rel, err := filepath.Rel(cfg.RepoRoot, p)
		if err != nil || strings.HasPrefix(rel, "..") {
			continue
		}
		out = append(out, filepath.ToSlash(rel))
	}
	return out
}

// shareable refuses a repo-relative path that is, or contains, .kton/local/.
func shareable(p string) error {
	// A leading ':' is git pathspec magic (':(top)…', ':/…'). git runs with literal pathspecs, so it
	// would name a file of that name; it is refused here too, so the guard rests on neither alone.
	if strings.HasPrefix(p, ":") {
		return fmt.Errorf("%q starts with ':', which git reads as pathspec magic — refusing", p)
	}
	c := strings.ToLower(path.Clean(filepath.ToSlash(p)))
	local := strings.ToLower(config.Rel("local"))
	if c == "." || c == strings.ToLower(config.Dir) || c == local || strings.HasPrefix(c, local+"/") {
		return fmt.Errorf("%s is never persisted: %s/ is this checkout's own and never shared", p, local)
	}
	return nil
}

// locators are the "path=uri" pairs for a revision, in the form the kernel's author step takes.
// A backend that has no locator for a path gives none, and the record carries none for it.
func locators(cfg *config.Config, rev backend.Revision, paths []string) []string {
	var out []string
	for _, p := range paths {
		if uri, ok := cfg.Backend.Locate(cfg.Repo, rev, p); ok {
			out = append(out, p+"="+uri)
		}
	}
	return out
}

// persistStrict is persist for the writes that have always treated a rejected push as a failure:
// a claim or a scope that did not reach the shared place is reported, as it was before backends.
// Only publish carries on, because it has a record and possibly a container run to keep.
func PersistStrict(ctx context.Context, cfg *config.Config, paths []string, message string) (backend.Revision, error) {
	rev, warning, err := persistStrictWarned(ctx, cfg, paths, message)
	warnOnStderr(warning)
	return rev, err
}

// persistStrictWarned is PersistStrict that returns the write's warning instead of printing it.
func persistStrictWarned(ctx context.Context, cfg *config.Config, paths []string, message string) (backend.Revision, string, error) {
	rev, warning, err := persistWarned(ctx, cfg, paths, message)
	if err == nil && rev.Rejected {
		short := rev.ID
		if len(short) > 8 {
			short = short[:8]
		}
		return rev, warning, fmt.Errorf("committed as %s, but the push was rejected: %s", short, rev.Reason)
	}
	return rev, warning, err
}
