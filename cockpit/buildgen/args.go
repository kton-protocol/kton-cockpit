package buildgen

import (
	"context"
	"fmt"
	"io"
	"strings"
)

// Usage is the build's arguments, one line, as `cockpit build help` and `go run ./cmd/buildgen help` print it.
const Usage = "[--preset P] [--with a,b|name=import/path@version] [--without c] [--file F] [-o FILE] [--version V] [--from DIR] [--goos OS --goarch ARCH] [--keep]   build a cockpit with exactly these modules (ADR-033); needs Go"

// ParseArgs reads the build's flags into Options. --file is read first, the flags given with it apply after it.
func ParseArgs(args []string) (Options, error) {
	var o Options
	var file string
	var with, without []string
	preset := ""
	for i := 0; i < len(args); i++ {
		a := args[i]
		name, val, hasVal := strings.Cut(a, "=")
		if !strings.HasPrefix(a, "-") {
			return o, refuse("build.unknown", "unexpected argument %q; usage: cockpit build %s", a, Usage)
		}
		if name == "--keep" {
			o.Keep = true
			continue
		}
		if name == "--json" { // the cockpit prints a refusal as JSON then; the build's own output is its log
			continue
		}
		if !hasVal {
			if i+1 >= len(args) {
				return o, refuse("build.unknown", "%s needs a value; usage: cockpit build %s", a, Usage)
			}
			i++
			val = args[i]
		}
		switch name {
		case "--preset":
			preset = val
		case "--with":
			with = append(with, splitList(val)...)
		case "--without":
			without = append(without, splitList(val)...)
		case "--file":
			file = val
		case "-o", "--output":
			o.Output = val
		case "--version":
			o.Version = val
		case "--from":
			o.From = val
		case "--goos":
			o.GOOS = val
		case "--goarch":
			o.GOARCH = val
		default:
			return o, refuse("build.unknown", "unknown flag %s; usage: cockpit build %s", name, Usage)
		}
	}
	if file != "" {
		s, err := ReadSpec(file)
		if err != nil {
			return o, refuse("build.unknown", "--file: %v", err)
		}
		o.Spec = s
	}
	if preset != "" {
		o.Preset = preset
	}
	o.With = append(o.With, with...)
	o.Without = append(o.Without, without...)
	return o, nil
}

// splitList splits a,b,c; an entry name=path@version stays whole (an import path has no comma).
func splitList(v string) []string {
	var out []string
	for _, s := range strings.Split(v, ",") {
		if s = strings.TrimSpace(s); s != "" {
			out = append(out, s)
		}
	}
	return out
}

// Run is a build from its command line: what `cockpit build …` and `go run ./cmd/buildgen …` do. version is
// the caller's own version, the default for --version.
func Run(ctx context.Context, args []string, log io.Writer, version string) error {
	if len(args) > 0 && (args[0] == "help" || args[0] == "--help" || args[0] == "-h") {
		fmt.Fprintf(log, "usage: cockpit build %s\n", Usage)
		return nil
	}
	o, err := ParseArgs(args)
	if err != nil {
		return err
	}
	if o.Version == "" {
		o.Version = version
	}
	o.Log = log
	_, err = Build(ctx, o)
	return err
}
