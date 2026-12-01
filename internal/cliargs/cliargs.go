// Package cliargs reads the arguments of a command and prints its answer: --name value pairs, bare flags.
package cliargs

import (
	"encoding/json"
	"fmt"
	"os"
	"strings"
)

type Args struct {
	Pos   []string
	Multi map[string][]string
	Flags map[string]bool
}

// Parse splits positional arguments from --name value pairs; boolFlags (and --json) take no value.
func Parse(args []string, boolFlags ...string) (Args, error) {
	a := Args{Multi: map[string][]string{}, Flags: map[string]bool{}}
	isBool := map[string]bool{"--json": true}
	for _, b := range boolFlags {
		isBool[b] = true
	}
	for i := 0; i < len(args); i++ {
		switch x := args[i]; {
		case isBool[x]:
			a.Flags[x] = true
		case strings.HasPrefix(x, "--"):
			if i++; i >= len(args) {
				return a, fmt.Errorf("%s needs a value", x)
			}
			a.Multi[x] = append(a.Multi[x], args[i])
		default:
			a.Pos = append(a.Pos, x)
		}
	}
	return a, nil
}

func (a Args) One(name string) string {
	v := a.Multi[name]
	if len(v) == 0 {
		return ""
	}
	return v[len(v)-1]
}

func EmitJSON(v any) error {
	enc := json.NewEncoder(os.Stdout)
	enc.SetIndent("", "  ")
	enc.SetEscapeHTML(false)
	return enc.Encode(v)
}

func Short(id string) string {
	id = strings.TrimPrefix(id, "sha256:")
	return id[:min(12, len(id))]
}
