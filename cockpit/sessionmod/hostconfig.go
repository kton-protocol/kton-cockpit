package sessionmod

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
)

// The window's host config (.kton/local/host.json, ui-shell FORMATS-host.md section 4): the workgroup package
// (packages/workgroup, revision 4) carries ids and shapes only; this file of the window maps its host source and
// acts to command lines of this module. argv only, never a shell string; ${name} is filled by the window inside
// one argv element. Host acts run where the window runs, so every path must exist there. The file is local to
// the checkout: never committed, never signed. A window offers only the ids it maps.

// HostConfigPath is the window config, relative to the checkout's root (the extension's HOST_CONFIG_PATH).
const HostConfigPath = ".kton/local/host.json"

// HostLine is one mapped command line: what the window runs, with these variables added to its environment.
type HostLine struct {
	Argv []string          `json:"argv"`
	Env  map[string]string `json:"env"`
	// Machines: the line knows the other machines (machines.go). On the source: it lists every machine (list
	// --json --machines). On an act: on a row of another machine the window adds `--machine <name>` after its argv
	// (nothing on this machine's rows). Only when the home's config.json names machines.
	Machines bool `json:"machines,omitempty"`
}

// WorkgroupHost is what workgroup@4 needs mapped: its host source and its three acts, each a line of `<cockpit>
// session …` against the session module instance at home (its KTON_SESSION_HOME). When that home's config.json
// names other machines, the source lists every machine and each line says machines (HostLine.Machines); without,
// the lines are as before.
func WorkgroupHost(cockpit, home string) (sources, actions map[string]HostLine) {
	env := map[string]string{"KTON_SESSION_HOME": home}
	machines := false
	if c, err := readConfig(home); err == nil && len(c.Machines) > 0 {
		machines = true
	}
	s := func(a ...string) HostLine {
		if machines && a[0] == "list" {
			a = append(a, "--machines")
		}
		return HostLine{Argv: append([]string{cockpit, "session"}, a...), Env: env, Machines: machines}
	}
	sources = map[string]HostLine{"workgroup/sessions": s("list", "--json")}
	actions = map[string]HostLine{
		"workgroup/start":  s("start", "${name}"),
		"workgroup/stop":   s("stop", "${name}"),
		"workgroup/attach": s("attach", "${name}"),
	}
	return sources, actions
}

// CheckoutRoot is the nearest ancestor of dir (dir included) holding .kton/cockpit.config.json, the kton
// checkout a window opens; an error saying so when there is none.
func CheckoutRoot(dir string) (string, error) {
	abs, err := filepath.Abs(dir)
	if err != nil {
		return "", err
	}
	for d := abs; ; d = filepath.Dir(d) {
		if st, err := os.Stat(filepath.Join(d, ".kton", "cockpit.config.json")); err == nil && !st.IsDir() {
			return d, nil
		}
		if filepath.Dir(d) == d {
			return "", fmt.Errorf("%s is not in a kton checkout (no .kton/cockpit.config.json here or above): the host config belongs to the folder a window opens", abs)
		}
	}
}

// MergeHostConfig is the host config old (nil: no file) with the lines given set and everything else kept as
// it is: other top-level keys (reviewsWaiting, …) and other ids under sources and actions. The answer is the file's
// bytes, indented by two spaces with one newline at the end; the same input gives the same bytes. A file that is
// not a JSON object, or whose sources or actions is not an object, is refused: nothing in it is guessed over.
func MergeHostConfig(old []byte, sources, actions map[string]HostLine) ([]byte, error) {
	top := map[string]json.RawMessage{}
	if old != nil {
		if err := json.Unmarshal(old, &top); err != nil || top == nil {
			if err == nil {
				err = errors.New("null")
			}
			return nil, fmt.Errorf("is not a JSON object (%v): fix or remove it", err)
		}
	}
	for _, part := range []struct {
		key   string
		lines map[string]HostLine
	}{{"sources", sources}, {"actions", actions}} {
		group := map[string]json.RawMessage{}
		if raw, ok := top[part.key]; ok && string(raw) != "null" {
			if err := json.Unmarshal(raw, &group); err != nil {
				return nil, fmt.Errorf("%s is not an object (%v): fix or remove it", part.key, err)
			}
		}
		for id, l := range part.lines {
			b, err := json.Marshal(l)
			if err != nil {
				return nil, err
			}
			group[id] = b
		}
		b, err := json.Marshal(group)
		if err != nil {
			return nil, err
		}
		top[part.key] = b
	}
	var buf bytes.Buffer
	if err := encodeJSON(&buf, top); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// WriteHostConfig maps workgroup@4's ids in the host config of the checkout root: written only when that
// changes the file (changed false: it already was so).
func WriteHostConfig(root, cockpit, home string) (path string, changed bool, err error) {
	path = filepath.Join(root, filepath.FromSlash(HostConfigPath))
	b, err := hostConfigBytes(path, cockpit, home)
	if err != nil {
		return path, false, err
	}
	if old, rerr := os.ReadFile(path); rerr == nil && bytes.Equal(old, b) {
		return path, false, nil
	}
	return path, true, writeFileAtomic(path, b)
}

// hostConfigBytes is the file at path with workgroup@4's ids mapped.
func hostConfigBytes(path, cockpit, home string) ([]byte, error) {
	old, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		old = nil
	} else if err != nil {
		return nil, err
	}
	s, a := WorkgroupHost(cockpit, home)
	b, err := MergeHostConfig(old, s, a)
	if err != nil {
		return nil, fmt.Errorf("%s %w", path, err)
	}
	return b, nil
}

// writeFileAtomic writes b to path by a rename from a temp file of its own: two processes writing one file at once
// (two hooks, list.json) never share one, and a reader (a window and its host.json) never sees half a file.
func writeFileAtomic(path string, b []byte) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(path), "."+filepath.Base(path)+".*")
	if err != nil {
		return err
	}
	_, werr := f.Write(b)
	if cerr := f.Close(); werr == nil {
		werr = cerr
	}
	if werr == nil {
		werr = os.Chmod(f.Name(), 0o644)
	}
	if werr == nil {
		werr = os.Rename(f.Name(), path)
	}
	if werr != nil {
		os.Remove(f.Name())
	}
	return werr
}

var plainWord = regexp.MustCompile(`^[A-Za-z0-9_@%+=:,./-]+$`)

// shellWord is s as a POSIX shell reads it back as one word: as it is when it is plain, else in single quotes.
func shellWord(s string) string {
	if plainWord.MatchString(s) {
		return s
	}
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

// DisplayLine is a mapped line as a person would type it in a shell (the window fills ${name} itself).
func DisplayLine(l HostLine) string {
	var w []string
	keys := make([]string, 0, len(l.Env))
	for k := range l.Env {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		w = append(w, k+"="+shellWord(l.Env[k]))
	}
	for _, a := range l.Argv {
		w = append(w, shellWord(a))
	}
	if l.Machines && l.Argv[len(l.Argv)-1] == "${name}" {
		w = append(w, "[--machine M]")
	}
	return strings.Join(w, " ")
}

func cmdHostConfig(_ context.Context, args []string) error {
	return hostConfig(args, os.Stdout)
}

func hostConfig(args []string, out io.Writer) error {
	var home, cockpit, dir string
	var printOnly bool
	fs := flag.NewFlagSet("session host-config", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	fs.StringVar(&home, "home", DefaultHome(), "")
	fs.StringVar(&cockpit, "cockpit", "", "")
	fs.StringVar(&dir, "dir", ".", "")
	fs.BoolVar(&printOnly, "print", false, "")
	if err := fs.Parse(args); err != nil {
		return fmt.Errorf("session host-config: %w", err)
	}
	if fs.NArg() > 0 {
		return fmt.Errorf("session host-config: takes no arguments, only flags (got %q)", fs.Arg(0))
	}
	root, err := CheckoutRoot(dir)
	if err != nil {
		return fmt.Errorf("session host-config: %w", err)
	}
	// the window runs these lines from its own folder: a relative path would name another place there
	if home, err = filepath.Abs(home); err != nil {
		return err
	}
	if cockpit == "" {
		if cockpit, err = os.Executable(); err != nil {
			return fmt.Errorf("session host-config: where this cockpit is: %w (name it with --cockpit)", err)
		}
	} else if strings.ContainsRune(cockpit, filepath.Separator) {
		if cockpit, err = filepath.Abs(cockpit); err != nil {
			return err
		}
	}
	if printOnly {
		b, err := hostConfigBytes(filepath.Join(root, filepath.FromSlash(HostConfigPath)), cockpit, home)
		if err != nil {
			return fmt.Errorf("session host-config: %w", err)
		}
		_, err = out.Write(b)
		return err
	}
	path, changed, err := WriteHostConfig(root, cockpit, home)
	if err != nil {
		return fmt.Errorf("session host-config: %w", err)
	}
	if changed {
		fmt.Fprintf(out, "wrote %s\n", path)
	} else {
		fmt.Fprintf(out, "%s already maps these lines: unchanged\n", path)
	}
	s, a := WorkgroupHost(cockpit, home)
	for _, part := range []map[string]HostLine{s, a} {
		ids := make([]string, 0, len(part))
		for id := range part {
			ids = append(ids, id)
		}
		sort.Strings(ids)
		for _, id := range ids {
			fmt.Fprintf(out, "  %s: %s\n", id, DisplayLine(part[id]))
		}
	}
	return nil
}
