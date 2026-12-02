package packages

import (
	"path/filepath"
	"sync"
	"sync/atomic"

	"github.com/gitmick/ktonpkg/scope"

	"github.com/kton-protocol/kton-cockpit/internal/filestamp"
)

// Verify is p.Verify — the package's structural check (every record signed by a key it carries, every
// part present and matching its hash, every seal naming its revision) — remembered by the package
// directory's position: one call of the cockpit reads the vocabulary more than once (ask sparql --name,
// then the templates for the projection, then the row templates), and a long-running process (MCP,
// serve) reads it on every call.
//
// The position is internal/filestamp's stamp of the whole directory: every file's path, size,
// modification and change time. Only a check that found nothing is remembered, under the stamp taken
// BEFORE it ran, so
//   - a package reinstalled, replaced or touched in any file is checked again;
//   - a file rewritten while the check ran leaves a stamp that no longer matches, and is checked again;
//   - a failure is never remembered: a fix is seen on the next call whatever it does to the stamp;
//   - a directory that cannot be stamped soundly (an unreadable entry, a symbolic link, a file written
//     within filestamp.Settle, whose next same-size write could keep its stamp) is checked every time.
//
// Within the process only: nothing is written, and a new process checks again.
func Verify(p *scope.Package) []string {
	dir, err := filepath.Abs(p.Dir)
	if err != nil {
		return verifyNow(p)
	}
	stamp, ok := filestamp.Tree(dir)
	if ok {
		verifiedMu.Lock()
		hit := verified[dir] == stamp
		verifiedMu.Unlock()
		if hit {
			return nil
		}
	}
	probs := verifyNow(p)
	if ok && len(probs) == 0 {
		verifiedMu.Lock()
		verified[dir] = stamp
		verifiedMu.Unlock()
	}
	return probs
}

var (
	verifiedMu sync.Mutex
	verified   = map[string]string{} // absolute package directory -> stamp of its last clean check
	// verifyRuns counts the checks actually run, for the tests that hold the cache to "once".
	verifyRuns atomic.Int64
)

func verifyNow(p *scope.Package) []string {
	verifyRuns.Add(1)
	return p.Verify()
}
