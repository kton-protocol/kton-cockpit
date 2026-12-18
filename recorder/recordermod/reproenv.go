package recordermod

import (
	"bytes"
	"context"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"

	"github.com/kton-protocol/kton-cockpit/cockpit"
)

// What a step needs that is no recorded input of it, as the extension's local reproduce brings it
// (reprolocal.js): the project's own tools (tools/nonmem/nmfe75, the licensed NONMEM container, and its
// normaliser) and its R settings (.Renviron). A recorded input of a step is fetched over them as it was read.
var environment = []string{"tools", ".Renviron"}

// normalizer is the project's own NONMEM normaliser, in the reproduction folder.
const normalizer = "tools/nonmem/normalize-nonmem.sh"

// nonmemText are the outputs the normaliser is for (as reprolocal.js's NONMEM_TEXT).
var nonmemText = regexp.MustCompile(`(?i)\.(lst|xml|cpu)$`)

// bringEnvironment copies the project's environment from root into the reproduction folder.
func bringEnvironment(root, into string) error {
	for _, e := range environment {
		if _, err := os.Lstat(filepath.Join(root, e)); err != nil {
			continue
		}
		if err := copyTree(filepath.Join(root, e), filepath.Join(into, e)); err != nil {
			return err
		}
	}
	return nil
}

// copyTree copies a file or a folder with the modes of its files; a link is copied as the link.
func copyTree(src, dst string) error {
	return filepath.WalkDir(src, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(src, p)
		to := filepath.Join(dst, rel)
		switch {
		case d.Type()&fs.ModeSymlink != 0:
			l, err := os.Readlink(p)
			if err != nil {
				return err
			}
			return os.Symlink(l, to)
		case d.IsDir():
			return os.MkdirAll(to, 0o755)
		}
		st, err := d.Info()
		if err != nil {
			return err
		}
		b, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		return os.WriteFile(to, b, st.Mode().Perm())
	})
}

// normalizeOutputs splits the outputs that differ into those that still differ and those that are the same
// once the project's normaliser ran over the recorded bytes and the rerun's. Without the normaliser in the
// folder, or for any other output, nothing changes. A normaliser that cannot run as a program (no #! line)
// changes nothing either, and why says so; the extension's local reproduction (reprolocal.js) says the same.
func normalizeOutputs(ctx context.Context, c *cockpit.Cockpit, f *cockpit.Foton, differs []string, into string) (still, same []string, why string) {
	norm := filepath.Join(into, normalizer)
	if _, err := os.Stat(norm); err != nil {
		return differs, nil, ""
	}
	if !slices.ContainsFunc(differs, nonmemText.MatchString) {
		return differs, nil, ""
	}
	if why := normalizerRunnable(norm); why != "" {
		return differs, nil, why
	}
	tmp, err := os.MkdirTemp("", "kton-recorded-")
	if err != nil {
		return differs, nil, ""
	}
	defer os.RemoveAll(tmp)
	for _, p := range differs {
		if !nonmemText.MatchString(p) {
			still = append(still, p)
			continue
		}
		rec := filepath.Join(tmp, "recorded")
		os.RemoveAll(rec)
		if _, err := fetch(ctx, c, cockpit.FetchFotonRequest{ID: f.ID, Paths: []string{p}, Dir: rec}); err != nil {
			still = append(still, p)
			continue
		}
		a, errA := runNormalizer(ctx, norm, filepath.Join(rec, p), into)
		b, errB := runNormalizer(ctx, norm, filepath.Join(into, p), into)
		if errA != nil || errB != nil || !bytes.Equal(a, b) {
			still = append(still, p)
			continue
		}
		same = append(same, p)
	}
	return still, same, ""
}

// normalizerRunnable: "" when the normaliser can run as the program it is (its #! line names what runs it), else
// why not. No sh in front (MH 18.12., no scripts): the copy in the folder is made executable and run itself.
func normalizerRunnable(norm string) string {
	b, err := os.ReadFile(norm)
	if err != nil {
		return "the normaliser " + normalizer + " cannot be read: " + err.Error()
	}
	if !bytes.HasPrefix(b, []byte("#!")) {
		return "the normaliser " + normalizer + " has no #! line, so it cannot run as a program: start it with one (e.g. #!/bin/sh)"
	}
	if st, err := os.Stat(norm); err == nil && st.Mode()&0o111 != 0o111 {
		os.Chmod(norm, st.Mode()|0o755) // the folder's copy; the project's file keeps its mode
	}
	return ""
}

// runNormalizer runs `<normaliser> <in> <out>` (the folder's copy, as the program it is) and gives what it wrote.
func runNormalizer(ctx context.Context, norm, in, dir string) ([]byte, error) {
	out, err := os.CreateTemp("", "kton-normalized-")
	if err != nil {
		return nil, err
	}
	out.Close()
	defer os.Remove(out.Name())
	cmd := exec.CommandContext(ctx, norm, in, out.Name())
	cmd.Dir = dir
	if err := cmd.Run(); err != nil {
		return nil, err
	}
	return os.ReadFile(out.Name())
}
