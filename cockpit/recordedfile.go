package cockpit

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"kton.dev/plankton/core"
)

// ReadRecorded reads the bytes a record names by its path and hash. A record's paths are relative to
// the directory the work ran in: the repository root, or the base a publish was given, which is not
// part of the record (SPEC §7.8: the same call elsewhere has the same action key). So the file is
// looked for at root/rel first and, failing that, at any <dir>/rel in the repository; only a file
// whose content has the recorded hash is taken, so a path never stands in for the bytes.
func ReadRecorded(root, rel, hash string) ([]byte, error) {
	rel = filepath.ToSlash(filepath.Clean(filepath.FromSlash(rel)))
	if b, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(rel))); err == nil && core.HashBytes(b) == hash {
		return b, nil
	}
	var found []byte
	stop := errors.New("found")
	err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil // an unreadable corner is not where the file is
		}
		if d.IsDir() {
			if d.Name() == ".git" {
				return fs.SkipDir
			}
			return nil
		}
		if !d.Type().IsRegular() {
			return nil
		}
		slash := filepath.ToSlash(p)
		if !strings.HasSuffix(slash, "/"+rel) {
			return nil
		}
		b, err := os.ReadFile(p)
		if err != nil || core.HashBytes(b) != hash {
			return nil
		}
		found = b
		return stop
	})
	if found != nil {
		return found, nil
	}
	if err != nil && !errors.Is(err, stop) {
		return nil, err
	}
	return nil, fmt.Errorf("%s with content %s is neither at %s nor under any directory of this repository "+
		"(a step published with --base keeps its paths relative to that base)", rel, hash, rel)
}
