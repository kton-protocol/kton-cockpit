package recordermod

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/kton-protocol/kton-cockpit/cockpit"
)

// recorded fetches the bytes a foton recorded for a path, checked against the recorded hash.
func recorded(ctx context.Context, c *cockpit.Cockpit, path, id string) (cockpit.FotonFile, []byte, error) {
	ff, b, _, err := recordedIn(ctx, c, path, id)
	return ff, b, err
}

func recordedIn(ctx context.Context, c *cockpit.Cockpit, path, id string) (cockpit.FotonFile, []byte, *cockpit.Foton, error) {
	f, err := resolveFoton(ctx, c, id)
	if err != nil {
		return cockpit.FotonFile{}, nil, nil, err
	}
	path = filepath.ToSlash(filepath.Clean(path))
	for _, ff := range f.Files {
		if ff.Path == path {
			b, _, err := cockpit.FetchVerified(ctx, ff.Hash, ff.Locators)
			return ff, b, f, err
		}
	}
	return cockpit.FotonFile{}, nil, f, fmt.Errorf("foton %s records no file %s", short(id), path)
}

func cmdOpen(ctx context.Context, args []string) error {
	_, pos, err := parse("open", args) // no flags
	if err != nil {
		return err
	}
	if len(pos) != 1 || !strings.Contains(pos[0], "@") {
		return usage("open")
	}
	i := strings.LastIndex(pos[0], "@")
	path, id := pos[0][:i], pos[0][i+1:]
	c, err := open(ctx)
	if err != nil {
		return err
	}
	defer c.Close()
	ff, b, err := recorded(ctx, c, path, id)
	if err != nil {
		return fmt.Errorf("recorder open: %w", err)
	}
	cache, err := os.UserCacheDir()
	if err != nil {
		return err
	}
	dir := filepath.Join(cache, "kton-cockpit", "recorder", "open", short(ff.Hash))
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	to := filepath.Join(dir, filepath.Base(ff.Path))
	if old, err := os.ReadFile(to); err != nil || !bytes.Equal(old, b) {
		os.Chmod(to, 0o644)
		if err := os.WriteFile(to, b, 0o444); err != nil {
			return err
		}
	}
	if err := os.Chmod(to, 0o444); err != nil {
		return err
	}
	abs, err := filepath.Abs(to)
	if err != nil {
		return err
	}
	fmt.Println(abs)
	return nil
}

// comparison is compare's answer.
type comparison struct {
	Path     string `json:"path"`
	Version  string `json:"version"`
	Recorded string `json:"recorded"`       // the hash the step recorded
	Here     string `json:"here,omitempty"` // the hash of the file here; empty when there is none
	Same     bool   `json:"same"`
	// Environment and EnvRef are what the step recorded it ran in.
	Environment string `json:"environment"`
	EnvRef      string `json:"envRef,omitempty"`
	Diff        string `json:"diff,omitempty"` // a unified diff, recorded → here
}

func cmdCompare(ctx context.Context, args []string) error {
	o, pos, err := parse("compare", args)
	if err != nil {
		return err
	}
	if len(pos) != 2 {
		return usage("compare")
	}
	path, id := pos[0], pos[1]
	c, err := open(ctx)
	if err != nil {
		return err
	}
	defer c.Close()
	ff, b, f, err := recordedIn(ctx, c, path, id)
	if err != nil {
		return fmt.Errorf("recorder compare: %w", err)
	}
	cmp := comparison{Path: ff.Path, Version: id, Recorded: ff.Hash, Environment: f.Environment, EnvRef: f.EnvRef}
	here, herr := os.ReadFile(path)
	if herr == nil {
		h, _ := fileHash(path)
		cmp.Here = h
		cmp.Same = sameHash(h, ff.Hash)
		if !cmp.Same {
			cmp.Diff = diff(ff.Path+"@"+short(id), ff.Path+" (here)", b, here)
		}
	}
	if o.json {
		return printJSON(cmp)
	}
	switch {
	case herr != nil:
		fmt.Printf("%s is not here; %s recorded %s\n", path, short(id), short(ff.Hash))
	case cmp.Same:
		fmt.Printf("%s here is what %s recorded\n", path, short(id))
	default:
		fmt.Print(cmp.Diff)
	}
	return nil
}

// diff is a unified diff by git diff --no-index, which every git checkout has.
func diff(nameA, nameB string, a, b []byte) string {
	dir, err := os.MkdirTemp("", "recorder-compare-")
	if err != nil {
		return ""
	}
	defer os.RemoveAll(dir)
	pa, pb := filepath.Join(dir, "a"), filepath.Join(dir, "b")
	if os.WriteFile(pa, a, 0o600) != nil || os.WriteFile(pb, b, 0o600) != nil {
		return ""
	}
	out, _ := exec.Command("git", "diff", "--no-index", "--no-color", "--src-prefix=", "--dst-prefix=", pa, pb).Output()
	s := string(out)
	s = strings.ReplaceAll(s, pa, nameA)
	s = strings.ReplaceAll(s, pb, nameB)
	return s
}
