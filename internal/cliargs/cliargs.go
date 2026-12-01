// Package cliargs is what the command line's commands share to read their arguments and print an answer.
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

// Parse splits positional arguments from --name value pairs and bare --flags. boolFlags names
// the flags that take no value.
func Parse(args []string, boolFlags ...string) (Args, error) {
	a := Args{Multi: map[string][]string{}, Flags: map[string]bool{}}
	isBool := map[string]bool{"--json": true}
	for _, b := range boolFlags {
		isBool[b] = true
	}
	for i := 0; i < len(args); i++ {
		x := args[i]
		switch {
		case isBool[x]:
			a.Flags[x] = true
		case strings.HasPrefix(x, "--"):
			if i+1 >= len(args) {
				return a, fmt.Errorf("%s needs a value", x)
			}
			a.Multi[x] = append(a.Multi[x], args[i+1])
			i++
		default:
			a.Pos = append(a.Pos, x)
		}
	}
	return a, nil
}

func (a Args) One(name string) string {
	if v := a.Multi[name]; len(v) > 0 {
		return v[len(v)-1]
	}
	return ""
}

func EmitJSON(v any) error {
	enc := json.NewEncoder(os.Stdout)
	enc.SetIndent("", "  ")
	enc.SetEscapeHTML(false)
	return enc.Encode(v)
}

func Short(id string) string {
	id = strings.TrimPrefix(id, "sha256:")
	if len(id) > 12 {
		return id[:12]
	}
	return id
}
