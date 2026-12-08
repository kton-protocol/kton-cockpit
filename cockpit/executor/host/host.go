// Package host is an executor that runs a step on the machine the cockpit runs on, in a temporary
// copy of what the step declares (ADR-028). It is general: it runs Step.Cmd with sh -c and knows nothing of
// what the command does, so a browser driven against a test server and an ssh to a VM are both just
// commands.
//
// It is not a sandbox. The copy keeps the trust base out of reach through the repository, which is
// what the core relies on when it runs the substrate on the host right after; a host process can
// still read whatever the user can. What it records is where it ran, host:<name> with the name the
// configuration gives (never the machine's own), and the signature says who ran it.
//
// The core does not import this package; cockpit/defaults registers it (PRINCIPLES.md, principle 1).
// It is off until execution.executor names it.
package host

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/kton-protocol/kton-cockpit/cockpit/executor"
)

// Name is what execution.executor names to run steps on the host.
const Name = "host"

func init() { executor.Register(Name, Executor{}) }

// Executor runs steps on the host, in a copy of the checkout.
type Executor struct{}

// NeedsNoImage: the host executor runs without an image, so execution.executor alone turns it on
// (executor.ImageFree).
func (Executor) NeedsNoImage() bool { return true }

// Options is the host executor's execution.options block.
type Options struct {
	// Name is what the records say the command ran on, host:<name>. Required, and never taken from
	// the machine (ADR-028 item 7): it is published with every record, and a hostname is neither
	// chosen nor stable.
	Name string `json:"name"`
	// Env names the environment variables passed to the command besides PATH, HOME, LANG and TMPDIR
	// (SSH_AUTH_SOCK, say). Every other variable of the cockpit's environment is withheld. The
	// names are in the configuration; the values are not recorded.
	Env []string `json:"env,omitempty"`
}

// always are the variables every command gets.
var always = []string{"PATH", "HOME", "LANG", "TMPDIR"}

var envName = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)

// hostName is a name a record can carry: no spaces, no control characters, nothing a shell or a
// terminal would read as more than a name.
var hostName = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]*$`)

// Validate takes an options block with name, required, and env, a list of variable names.
func (Executor) Validate(options json.RawMessage) error {
	_, err := parse(options)
	return err
}

func parse(options json.RawMessage) (Options, error) {
	var o Options
	if b := bytes.TrimSpace(options); len(b) > 0 && string(b) != "null" {
		d := json.NewDecoder(bytes.NewReader(options))
		d.DisallowUnknownFields()
		if err := d.Decode(&o); err != nil {
			return o, fmt.Errorf("the host executor takes {\"name\": <name>, \"env\": [names]} and nothing else: %w", err)
		}
	}
	if o.Name == "" {
		return o, errors.New("the host executor needs name: what its records say the command ran on (host:<name>). " +
			"It is published with every record, so it is chosen, never the machine's own name")
	}
	if !hostName.MatchString(o.Name) {
		return o, fmt.Errorf("name %q is not a name: letters, digits, '.', '_' and '-', starting with a letter or digit", o.Name)
	}
	for _, n := range o.Env {
		if !envName.MatchString(n) {
			return o, fmt.Errorf("env: %q is not an environment variable name", n)
		}
	}
	return o, nil
}

// Run copies what the step declares (Step.Paths) to a temporary directory outside the checkout, runs
// the command there and, when it succeeded, copies back what the command wrote outside the hidden
// paths.
func (Executor) Run(ctx context.Context, s executor.Step) (executor.Result, error) {
	if err := refuse(s); err != nil {
		return executor.Result{}, err
	}
	opts, err := parse(s.Options)
	if err != nil {
		return executor.Result{}, fmt.Errorf("execution.options: %w", err)
	}
	root, err := filepath.Abs(s.Root)
	if err != nil {
		return executor.Result{}, err
	}

	tmp, err := os.MkdirTemp("", "cockpit-host-")
	if err != nil {
		return executor.Result{}, fmt.Errorf("the copy for the step: %w", err)
	}
	defer os.RemoveAll(tmp)
	if inside(root, tmp) {
		return executor.Result{}, fmt.Errorf("the temporary directory %s is inside the repository %s — the copy must be outside it (set TMPDIR elsewhere)", tmp, root)
	}
	work := filepath.Join(tmp, "work")
	h := hidden{dirs: clean(s.Hide), files: clean(s.HideFiles)}
	before, err := copyPaths(root, work, s.Paths, h)
	if err != nil {
		return executor.Result{}, fmt.Errorf("the copy of the checkout: %w", err)
	}

	c := exec.CommandContext(ctx, "sh", "-c", s.Cmd)
	c.Dir = work
	c.Env = environ(opts.Env)
	var out, errBuf executor.Capture
	c.Stdout, c.Stderr = &out, &errBuf
	ref := executor.HostPrefix + opts.Name
	if err := c.Run(); err != nil {
		// A failed run copies nothing back (SPEC §10.2): the copy goes with whatever it left.
		return executor.Result{}, fmt.Errorf(
			"the command failed on %s: %w\n--- stderr ---\n%s\n--- stdout ---\n%s%s",
			ref, err, strings.TrimSpace(errBuf.String()), strings.TrimSpace(out.String()), cutNote(&out, &errBuf))
	}

	removed, err := copyBack(work, root, before, h)
	if err != nil {
		return executor.Result{}, fmt.Errorf("copying the run's changes back into the checkout: %w", err)
	}
	return executor.Result{
		Stdout:          strings.TrimSpace(out.String()),
		Stderr:          strings.TrimSpace(errBuf.String()),
		StdoutTruncated: out.Truncated(), StderrTruncated: errBuf.Truncated(),
		Image:   ref,
		Removed: removed,
	}, nil
}

// refuse is what the host executor cannot do as the step asks.
func refuse(s executor.Step) error {
	switch {
	case s.Image != "":
		// SPEC §7.5: a step that names its image runs in it or not at all.
		return fmt.Errorf("the step runs in %s, and the host executor runs steps on the machine, in no image — it runs there or not at all", s.Image)
	case !s.Network:
		return errors.New("the host executor cannot keep a command off the network, and the configuration says it must be: " +
			"a repository that runs on the host sets execution.network to true")
	case len(s.ReadOnly) > 0:
		return errors.New("the host executor mounts nothing read-only: a file placed in the copy would be writable and could be copied back")
	}
	return nil
}

// environ is PATH, HOME, LANG and TMPDIR and the named variables, as far as they are set.
func environ(extra []string) []string {
	var env []string
	for _, n := range append(slices.Clone(always), extra...) {
		if v, ok := os.LookupEnv(n); ok && !slices.ContainsFunc(env, func(e string) bool { return strings.HasPrefix(e, n+"=") }) {
			env = append(env, n+"="+v)
		}
	}
	return env
}

// inside reports that path is root or under it, links resolved.
func inside(root, path string) bool {
	if r, err := filepath.EvalSymlinks(root); err == nil {
		root = r
	}
	if p, err := filepath.EvalSymlinks(path); err == nil {
		path = p
	}
	rel, err := filepath.Rel(root, path)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

func clean(rels []string) []string {
	var out []string
	for _, r := range rels {
		if r != "" {
			out = append(out, filepath.ToSlash(filepath.Clean(r)))
		}
	}
	return out
}

// hidden are the repository-relative paths the command finds empty and whose changes are dropped.
type hidden struct{ dirs, files []string }

// dir reports a path at or under a hidden directory.
func (h hidden) dir(rel string) bool {
	return slices.ContainsFunc(h.dirs, func(d string) bool { return rel == d || strings.HasPrefix(rel, d+"/") })
}

func (h hidden) hides(rel string) bool { return h.dir(rel) || slices.Contains(h.files, rel) }

// entry is what a copied path was: a file's content hash and mode, or a link's target.
type entry struct {
	sum  [sha256.Size]byte
	mode fs.FileMode
	link string
}

// copyPaths places in dst what the step declares and returns what it copied, by repository-relative
// path (ADR-028 item 3). A path is a file, copied, or, ending in "/", a directory the step works in,
// made present without its files. A link on the way is copied as a link, with its target, and not
// followed. Every hidden directory is present and empty, every hidden file empty; nothing else of
// the checkout is there.
func copyPaths(root, dst string, paths []string, h hidden) (map[string]entry, error) {
	seen := map[string]entry{}
	if err := os.MkdirAll(dst, 0o755); err != nil {
		return nil, err
	}
	// The hidden places first: only directories exist yet, so making them follows no link.
	for _, d := range h.dirs {
		if err := os.MkdirAll(filepath.Join(dst, filepath.FromSlash(d)), 0o755); err != nil {
			return nil, err
		}
	}
	for _, f := range h.files {
		to := filepath.Join(dst, filepath.FromSlash(f))
		if err := os.MkdirAll(filepath.Dir(to), 0o755); err != nil {
			return nil, err
		}
		if err := os.WriteFile(to, nil, 0o644); err != nil {
			return nil, err
		}
	}
	for _, p := range paths {
		isDir := strings.HasSuffix(p, "/")
		rel := filepath.ToSlash(filepath.Clean(strings.TrimSuffix(p, "/")))
		if filepath.IsAbs(p) || rel == ".." || strings.HasPrefix(rel, "../") {
			return nil, fmt.Errorf("the step declares %q, which is not in the repository", p)
		}
		if rel == "." || h.hides(rel) {
			continue
		}
		parts := strings.Split(rel, "/")
		cur := ""
		for i, seg := range parts {
			cur = path.Join(cur, seg)
			if h.hides(cur) {
				break
			}
			if _, placed := seen[cur]; placed {
				break // a link already placed, or the file itself
			}
			last := i == len(parts)-1
			src, to := filepath.Join(root, filepath.FromSlash(cur)), filepath.Join(dst, filepath.FromSlash(cur))
			fi, err := os.Lstat(src)
			switch {
			case errors.Is(err, fs.ErrNotExist):
				if last && !isDir {
					break // an input that is not there: the core says so, not the copy
				}
				if err := mkdir(to, 0o755); err != nil {
					return nil, err
				}
				continue
			case err != nil:
				return nil, err
			case fi.Mode()&fs.ModeSymlink != 0:
				target, err := os.Readlink(src)
				if err != nil {
					return nil, err
				}
				if err := os.Symlink(retarget(target, root, dst), to); err != nil {
					return nil, err
				}
				seen[cur] = entry{link: target, mode: fs.ModeSymlink}
			case fi.IsDir():
				if err := mkdir(to, fi.Mode().Perm()|0o700); err != nil {
					return nil, err
				}
				continue
			case fi.Mode().IsRegular() && last:
				sum, err := copyFile(src, to, fi.Mode().Perm())
				if err != nil {
					return nil, err
				}
				seen[cur] = entry{sum: sum, mode: fi.Mode().Perm()}
			}
			break
		}
	}
	return seen, nil
}

// mkdir makes a directory unless one is there.
func mkdir(p string, perm fs.FileMode) error {
	if fi, err := os.Lstat(p); err == nil && fi.IsDir() {
		return nil
	}
	return os.Mkdir(p, perm)
}

// retarget is a link's target with an absolute path under from moved under to, so a link that names
// a place in the checkout by its absolute path names the same place in the copy (a hidden one there
// is the emptied one), and the other way round on the copy-back. Any other target is kept as it is:
// a link is copied as a link and never followed.
func retarget(target, from, to string) string {
	if !filepath.IsAbs(target) {
		return target
	}
	inside := func(base, t string) (string, bool) {
		rel, err := filepath.Rel(base, t)
		return rel, err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
	}
	if rel, ok := inside(from, filepath.Clean(target)); ok {
		return filepath.Join(to, rel)
	}
	// The same directory under another spelling (a symlinked parent, /tmp -> /private/tmp): compare the
	// resolved forms, resolving the target's directory only, since the target itself may be a hidden path.
	rFrom, err1 := filepath.EvalSymlinks(from)
	rDir, err2 := filepath.EvalSymlinks(filepath.Dir(filepath.Clean(target)))
	if err1 == nil && err2 == nil {
		if rel, ok := inside(rFrom, filepath.Join(rDir, filepath.Base(target))); ok {
			return filepath.Join(to, rel)
		}
	}
	return target
}

// copyFile copies a regular file and returns the hash of what it copied.
func copyFile(from, to string, perm fs.FileMode) ([sha256.Size]byte, error) {
	var sum [sha256.Size]byte
	in, err := os.Open(from)
	if err != nil {
		return sum, err
	}
	defer in.Close()
	out, err := os.OpenFile(to, os.O_WRONLY|os.O_CREATE|os.O_EXCL, perm)
	if err != nil {
		return sum, err
	}
	hash := sha256.New()
	if _, err := io.Copy(io.MultiWriter(out, hash), in); err != nil {
		out.Close()
		return sum, err
	}
	copy(sum[:], hash.Sum(nil))
	return sum, out.Close()
}

func hashFile(p string) ([sha256.Size]byte, error) {
	var sum [sha256.Size]byte
	f, err := os.Open(p)
	if err != nil {
		return sum, err
	}
	defer f.Close()
	hash := sha256.New()
	if _, err := io.Copy(hash, f); err != nil {
		return sum, err
	}
	copy(sum[:], hash.Sum(nil))
	return sum, nil
}

// copyBack writes into root every file or link the command created or changed in work outside the
// hidden paths, and returns, sorted, what it deleted there. A link goes back as a link, wherever it
// points; nothing is written through one (place). A deletion is reported, not carried out:
// the core counts it as gone (executor.Result.Removed).
func copyBack(work, root string, before map[string]entry, h hidden) ([]string, error) {
	after := map[string]bool{}
	err := filepath.WalkDir(work, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(work, p)
		if err != nil {
			return err
		}
		rel = filepath.ToSlash(rel)
		if rel == "." {
			return nil
		}
		if h.hides(rel) {
			// What the command wrote there is dropped, as a container's masks drop it.
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if d.IsDir() {
			return nil
		}
		was, had := before[rel]
		switch {
		case d.Type()&fs.ModeSymlink != 0:
			after[rel] = true
			target, err := os.Readlink(p)
			if err != nil {
				return err
			}
			target = retarget(target, work, root)
			if had && was.link == target {
				return nil
			}
			return place(root, rel, func(tmp string) error { return os.Symlink(target, tmp) })
		case d.Type().IsRegular():
			after[rel] = true
			info, err := d.Info()
			if err != nil {
				return err
			}
			sum, err := hashFile(p)
			if err != nil {
				return err
			}
			if had && was.link == "" && was.sum == sum && was.mode == info.Mode().Perm() {
				return nil
			}
			return place(root, rel, func(tmp string) error {
				_, err := copyFile(p, tmp, info.Mode().Perm())
				return err
			})
		}
		return nil // neither a file nor a link: not something a record holds
	})
	if err != nil {
		return nil, err
	}
	var removed []string
	for rel := range before {
		if !after[rel] {
			removed = append(removed, rel)
		}
	}
	slices.Sort(removed)
	return removed, nil
}

// place puts a path into root by making it beside its destination and renaming it there, so a link
// already at the destination is replaced rather than written through. A directory on the way that is
// a link is refused: writing through it would write outside the repository.
func place(root, rel string, make func(tmp string) error) error {
	dir := root
	parts := strings.Split(rel, "/")
	for _, seg := range parts[:len(parts)-1] {
		dir = filepath.Join(dir, seg)
		fi, err := os.Lstat(dir)
		switch {
		case errors.Is(err, fs.ErrNotExist):
			if err := os.Mkdir(dir, 0o755); err != nil {
				return err
			}
		case err != nil:
			return err
		case fi.Mode()&fs.ModeSymlink != 0:
			return fmt.Errorf("%s: %s is a link in the checkout, and nothing is written through one", rel, dir)
		case !fi.IsDir():
			if err := os.Remove(dir); err != nil {
				return err
			}
			if err := os.Mkdir(dir, 0o755); err != nil {
				return err
			}
		}
	}
	dst := filepath.Join(dir, parts[len(parts)-1])
	if fi, err := os.Lstat(dst); err == nil && fi.IsDir() {
		if err := os.RemoveAll(dst); err != nil {
			return err
		}
	}
	tmp := filepath.Join(dir, ".cockpit-host-"+parts[len(parts)-1]+".tmp")
	_ = os.Remove(tmp)
	if err := make(tmp); err != nil {
		os.Remove(tmp)
		return err
	}
	return os.Rename(tmp, dst)
}

// cutNote says in a failure text that what it quotes was cut at the limit.
func cutNote(out, errBuf *executor.Capture) string {
	if !out.Truncated() && !errBuf.Truncated() {
		return ""
	}
	return fmt.Sprintf("\n[output cut at %d bytes per stream]", executor.OutputLimit)
}
