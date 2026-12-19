package recordermod

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
)

// The recorder's environment, built in Go: `cockpit recorder env` prints it for a shell (the rc line install
// writes evaluates it), `cockpit recorder exec -- <cmd>` starts one program with it, `cockpit recorder r` starts
// R with it, and every probe sets its shim through the same builder. A shell, R and a probe get the same
// variables from one place; there is no recorder.sh to source.

// envVar is one variable the recorder sets. A prepended one (LD_PRELOAD, PATH) puts value in front of what is
// there, unless an entry already holds it.
type envVar struct {
	name, value string
	prepend     bool
}

// recLayout is where install put the recording layer under a prefix, and the cache ktonwatch follows.
type recLayout struct {
	shim, share, bin, cache string // cache: <user cache>/kton-cockpit
}

func layoutOf(prefix, userCache string) recLayout {
	return recLayout{
		shim:  filepath.Join(prefix, "lib", "kton", "libktontrace.so"),
		share: filepath.Join(prefix, "share", "kton"),
		bin:   filepath.Join(prefix, "bin"),
		cache: filepath.Join(userCache, "kton-cockpit"),
	}
}

// vars are the variables that record the programs a process starts: logged into the trace folder ktonwatch
// follows (log names the file, %p the shim's pid), hashed under the folders record on lists (the file ktonwatch
// writes), R's profile and hooks, the shim preloaded, and bin (ktonwatch) on the PATH.
func (l recLayout) vars(log string) []envVar {
	return []envVar{
		{name: "KTON_TRACE_LOG", value: filepath.Join(l.cache, "trace", log)},
		{name: "KTON_TRACE_HASH", value: "@" + filepath.Join(l.cache, "watched")},
		{name: "R_PROFILE_USER", value: filepath.Join(l.share, "r", "Rprofile-kton.R")},
		{name: "KTON_R_HOME", value: filepath.Join(l.share, "r")},
		{name: "LD_PRELOAD", value: l.shim, prepend: true},
		{name: "PATH", value: l.bin, prepend: true},
	}
}

// buildEnv is environ with vars set: a plain one replaced (kept when keepGiven and environ has it set), a
// prepended one put in front once. Applied to its own result it changes nothing; a foreign LD_PRELOAD stays,
// after the shim.
func buildEnv(environ []string, vars []envVar, keepGiven bool) []string {
	out := make([]string, 0, len(environ)+len(vars))
	at := map[string]int{}
	for _, kv := range environ {
		k, _, _ := strings.Cut(kv, "=")
		if i, ok := at[k]; ok { // a name twice: the later one, once
			out[i] = kv
			continue
		}
		at[k] = len(out)
		out = append(out, kv)
	}
	for _, v := range vars {
		i, has := at[v.name]
		old := ""
		if has {
			_, old, _ = strings.Cut(out[i], "=")
		}
		val := v.value
		switch {
		case v.prepend && v.name == "LD_PRELOAD" && preloadsShim(old):
			val = old
		case v.prepend && hasEntry(old, v.value):
			val = old
		case v.prepend && old != "":
			val = v.value + ":" + old
		case keepGiven && old != "":
			val = old
		}
		if has {
			out[i] = v.name + "=" + val
		} else {
			at[v.name] = len(out)
			out = append(out, v.name+"="+val)
		}
	}
	return out
}

// preloadsShim: an LD_PRELOAD entry (colon or space separated) is a ktontrace shim already, ours or another's.
func preloadsShim(ld string) bool {
	for _, e := range strings.FieldsFunc(ld, func(r rune) bool { return r == ':' || r == ' ' }) {
		if strings.Contains(filepath.Base(e), "libktontrace") {
			return true
		}
	}
	return false
}

func hasEntry(list, e string) bool {
	for _, x := range strings.Split(list, ":") {
		if x == e {
			return true
		}
	}
	return false
}

func getenvIn(environ []string, name string) string {
	for i := len(environ) - 1; i >= 0; i-- {
		if k, v, _ := strings.Cut(environ[i], "="); k == name {
			return v
		}
	}
	return ""
}

// envLines are the export lines `recorder env` prints: one per variable, its value as buildEnv gives it from
// environ, quoted for sh.
func envLines(environ []string, vars []envVar) string {
	env := buildEnv(environ, vars, false)
	var b strings.Builder
	for _, v := range vars {
		b.WriteString("export " + v.name + "=" + shQuote(getenvIn(env, v.name)) + "\n")
	}
	return b.String()
}

// defaultPrefix is install's prefix when none is given: $KTON_PREFIX, else ~/.local.
func defaultPrefix(home string) string {
	if p := os.Getenv("KTON_PREFIX"); p != "" {
		return p
	}
	return filepath.Join(home, ".local")
}

// installedLayout is the layout under prefix ("" for the default), checked: the shim must be there (install
// places it; nothing is built here). It makes the trace folder.
func installedLayout(prefix string) (recLayout, error) {
	home, _ := os.UserHomeDir()
	if prefix == "" {
		prefix = defaultPrefix(home)
	}
	prefix, err := filepath.Abs(prefix)
	if err != nil {
		return recLayout{}, err
	}
	cache, err := os.UserCacheDir()
	if err != nil {
		cache = filepath.Join(home, ".cache")
	}
	l := layoutOf(prefix, cache)
	if st, err := os.Stat(l.shim); err != nil || !st.Mode().IsRegular() {
		return l, fmt.Errorf("no shim at %s: run cockpit recorder install", l.shim)
	}
	if err := os.MkdirAll(filepath.Join(l.cache, "trace"), 0o755); err != nil {
		return l, err
	}
	return l, nil
}

// envArgs reads [--prefix DIR] [--] [rest…]: the flags stop at the first word that is not one.
func envArgs(args []string) (prefix string, rest []string, err error) {
	for len(args) > 0 {
		switch a := args[0]; {
		case a == "--":
			return prefix, args[1:], nil
		case a == "--prefix" || a == "-prefix":
			if len(args) < 2 {
				return "", nil, errors.New("--prefix needs a folder")
			}
			prefix, args = args[1], args[2:]
		case strings.HasPrefix(a, "--prefix="):
			prefix, args = strings.TrimPrefix(a, "--prefix="), args[1:]
		default:
			return prefix, args, nil
		}
	}
	return prefix, nil, nil
}

// cmdEnv: `cockpit recorder env [--prefix DIR]` prints the export lines that record the programs a shell
// starts, and nothing else on stdout; `eval "$(cockpit recorder env)"` twice changes nothing more.
func cmdEnv(_ context.Context, args []string) error {
	prefix, rest, err := envArgs(args)
	if err != nil || len(rest) != 0 {
		return usage("env")
	}
	l, err := installedLayout(prefix)
	if err != nil {
		return fmt.Errorf("recorder env: %w", err)
	}
	fmt.Print(envLines(os.Environ(), l.vars("shell-%p.tsv")))
	return nil
}

// execFn replaces this process with the program (syscall.Exec); a test could stand in.
var execFn = syscall.Exec

// lookIn finds prog on the PATH of environ (a name with a slash as it is).
func lookIn(prog string, environ []string) (string, error) {
	if strings.Contains(prog, "/") {
		return prog, nil
	}
	for _, d := range filepath.SplitList(getenvIn(environ, "PATH")) {
		if d == "" {
			d = "."
		}
		p := filepath.Join(d, prog)
		if st, err := os.Stat(p); err == nil && st.Mode().IsRegular() && st.Mode().Perm()&0o111 != 0 {
			return p, nil
		}
	}
	return "", fmt.Errorf("%s: %w", prog, exec.ErrNotFound)
}

// cmdExec: `cockpit recorder exec [--prefix DIR] -- <cmd> [args…]` becomes cmd (no shell in between) with the
// environment `recorder env` prints, so what it runs is recorded.
func cmdExec(_ context.Context, args []string) error {
	prefix, rest, err := envArgs(args)
	if err != nil || len(rest) == 0 {
		return usage("exec")
	}
	l, err := installedLayout(prefix)
	if err != nil {
		return fmt.Errorf("recorder exec: %w", err)
	}
	env := buildEnv(os.Environ(), l.vars("shell-%p.tsv"), false)
	prog, err := lookIn(rest[0], env)
	if err != nil {
		return fmt.Errorf("recorder exec: %w", err)
	}
	return fmt.Errorf("recorder exec: %s: %w", prog, execFn(prog, rest, env))
}

// cmdR: `cockpit recorder r [--prefix DIR] [-- args…]` becomes R ($KTON_R, radian say, else R) under the
// recorder, with the arguments. A variable the caller set (the extension sets KTON_TRACE_HASH for a
// reproduction) is kept; R hashes under the folders record on lists, as every recorded program does.
func cmdR(_ context.Context, args []string) error {
	prefix, rest, err := envArgs(args)
	if err != nil {
		return usage("r")
	}
	l, err := installedLayout(prefix)
	if err != nil {
		return fmt.Errorf("recorder r: %w", err)
	}
	env := buildEnv(os.Environ(), l.vars("r-%p.tsv"), true)
	r := os.Getenv("KTON_R")
	if r == "" {
		r = "R"
	}
	prog, err := lookIn(r, env)
	if err != nil {
		return fmt.Errorf("recorder r: %w (KTON_R names another R, radian say)", err)
	}
	return fmt.Errorf("recorder r: %s: %w", prog, execFn(prog, append([]string{r}, rest...), env))
}
