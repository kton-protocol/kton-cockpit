package sessionmod

// configcmd.go is `session config`: the instance's config.json, read and changed one setting at a time without
// opening the file (MH 18.12.: a setup step that needs a hand-edited file is a fault of the cockpit), as
// `cockpit config` does for cockpit.config.json.
//
//	cockpit session config                       every setting, one line each
//	cockpit session config look                  one value, as JSON
//	cockpit session config look 'look: …'        set it (a text setting takes the words as they are)
//	cockpit session config protected '["a"]'     a list or an object as JSON
//	cockpit session config sessions.a.args '["--model","opus"]'
//	cockpit session config lanes --unset
//
// A key is a path of the JSON names Config is read with; below a map (env, sessions) any name. A value is checked
// against the field's type before anything is written (the file is not reloaded afterwards; the check per field is what keeps it loadable). The file
// is changed in place: the other keys, their order and keys this build does not know stay as they were. Of a
// session only its args are a setting: adopt records a session (it trusts the folder), and the ids are start's
// and fresh's.

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strings"

	"github.com/kton-protocol/kton-cockpit/internal/config"
)

func cmdConfig(_ context.Context, args []string) error {
	return runConfig(os.Stdout, args)
}

func runConfig(w io.Writer, args []string) error {
	// only --home, --json and --unset are flags: a value may begin with "-" (a session's args, a look line)
	unset := false
	var flags, pos []string
	for i := 0; i < len(args); i++ {
		switch a := args[i]; {
		case a == "--unset":
			unset = true
		case a == "--json" || strings.HasPrefix(a, "--home="):
			flags = append(flags, a)
		case a == "--home" && i+1 < len(args):
			flags = append(flags, a, args[i+1])
			i++
		default:
			pos = append(pos, a)
		}
	}
	h, o, _, err := parse("config", flags)
	if err != nil {
		return err
	}
	switch {
	case len(pos) == 0 && !unset && o.json:
		b, err := readConfigFile(h.Home)
		if err != nil {
			return err
		}
		var out bytes.Buffer
		json.Indent(&out, bytes.TrimSpace(b), "", "  ")
		fmt.Fprintln(w, out.String())
		return nil
	case len(pos) == 0 && !unset:
		return configOverview(w, h.Home)
	case len(pos) == 1 && !unset:
		v, ok, err := GetConfig(h.Home, pos[0])
		if err != nil {
			return err
		}
		if !ok {
			fmt.Fprintf(w, "not set%s\n", configDefault(pos[0]))
			return nil
		}
		var out bytes.Buffer
		json.Indent(&out, v, "", "  ")
		fmt.Fprintln(w, out.String())
		return nil
	case len(pos) == 1 && unset:
		if err := UnsetConfig(h.Home, pos[0]); err != nil {
			return err
		}
		fmt.Fprintf(w, "%s unset%s\n", pos[0], configDefault(pos[0]))
		return nil
	case len(pos) == 2 && !unset:
		v, err := SetConfig(h.Home, pos[0], pos[1])
		if err != nil {
			return err
		}
		fmt.Fprintf(w, "%s = %s\n", pos[0], v)
		return nil
	}
	return errors.New("usage: cockpit session config [key [value|--unset]] [--home H]")
}

func configDefault(key string) string {
	if key == "tmux" {
		return " (default kton-session)"
	}
	return ""
}

func configPath(home string) string { return filepath.Join(home, "config.json") }

// readConfigFile is config.json as written, "{}" for a home without one.
func readConfigFile(home string) ([]byte, error) {
	b, err := os.ReadFile(configPath(home))
	if errors.Is(err, os.ErrNotExist) {
		return []byte("{}"), nil
	}
	return b, err
}

// GetConfig is the value at key in home's config.json, and whether it is set. An unknown key is refused.
func GetConfig(home, key string) (json.RawMessage, bool, error) {
	path, _, err := configKey(key)
	if err != nil {
		return nil, false, err
	}
	b, err := readConfigFile(home)
	if err != nil {
		return nil, false, err
	}
	v, ok := config.GetPath(b, path)
	return v, ok, nil
}

// SetConfig sets key to value in home's config.json, creating the file in a fresh home, and returns the value
// as written. A text setting takes value as it is (a JSON string is unquoted); any other takes it as JSON of the
// field's type. Nothing is written when the key, the value or the resulting file is refused.
func SetConfig(home, key, value string) (json.RawMessage, error) {
	path, t, err := configKey(key)
	if err != nil {
		return nil, err
	}
	if err := sessionSetting(home, path); err != nil {
		return nil, err
	}
	v, err := configValue(key, t, value)
	if err != nil {
		return nil, err
	}
	b, err := readConfigFile(home)
	if err != nil {
		return nil, err
	}
	b, err = config.SetPath(b, path, v)
	if err != nil {
		return nil, fmt.Errorf("session.config: %s: %w", configPath(home), err)
	}
	if err := writeConfigFile(home, b); err != nil {
		return nil, err
	}
	got, _ := config.GetPath(b, path)
	return got, nil
}

// UnsetConfig removes key from home's config.json; a key not set is no change.
func UnsetConfig(home, key string) error {
	path, _, err := configKey(key)
	if err != nil {
		return err
	}
	if err := sessionSetting(home, path); err != nil {
		return err
	}
	b, err := readConfigFile(home)
	if err != nil {
		return err
	}
	if _, ok := config.GetPath(b, path); !ok {
		return nil
	}
	if b, err = config.UnsetPath(b, path); err != nil {
		return fmt.Errorf("session.config: %s: %w", configPath(home), err)
	}
	return writeConfigFile(home, b)
}

// writeConfigFile writes doc as config.json, atomically (writeJSON's temp file and rename).
func writeConfigFile(home string, doc []byte) error {
	return writeJSON(configPath(home), json.RawMessage(doc))
}

// configKey splits key into its path and finds the type it names in Config: a field by its JSON name, below a map
// any name. A path into a list, or below a text, is refused, as is a key Config does not have; the refusal names
// the keys there are.
func configKey(key string) ([]string, reflect.Type, error) {
	path := strings.Split(key, ".")
	t := reflect.TypeOf(Config{})
	for i, k := range path {
		for t.Kind() == reflect.Pointer {
			t = t.Elem()
		}
		at := strings.Join(path[:i], ".")
		if k == "" {
			return nil, nil, fmt.Errorf("session.config: %q is not a key", key)
		}
		switch t.Kind() {
		case reflect.Struct:
			f, ok := jsonField(t, k)
			if !ok {
				where := "config.json"
				if at != "" {
					where = at
				}
				return nil, nil, fmt.Errorf("session.config: no setting %s; %s has %s", key, where, strings.Join(configNames(t, at), ", "))
			}
			t = f
		case reflect.Map:
			t = t.Elem()
		default:
			return nil, nil, fmt.Errorf("session.config: no setting %s; %s is set as a whole", key, at)
		}
	}
	return path, t, nil
}

func jsonField(t reflect.Type, name string) (reflect.Type, bool) {
	for i := 0; i < t.NumField(); i++ {
		f := t.Field(i)
		if n, _, _ := strings.Cut(f.Tag.Get("json"), ","); n == name && n != "-" {
			return f.Type, true
		}
	}
	return nil, false
}

// configNames are the keys of struct t, prefixed with at, a map's as <name>.
func configNames(t reflect.Type, at string) []string {
	var out []string
	for i := 0; i < t.NumField(); i++ {
		n, _, _ := strings.Cut(t.Field(i).Tag.Get("json"), ",")
		if n == "" || n == "-" {
			continue
		}
		if at != "" {
			n = at + "." + n
		}
		ft := t.Field(i).Type
		for ft.Kind() == reflect.Pointer {
			ft = ft.Elem()
		}
		if ft.Kind() == reflect.Map {
			n += ".<name>"
		}
		out = append(out, n)
	}
	return out
}

// sessionSetting refuses every key in sessions but sessions.<name>.args of a session the home has: adopt records a
// session and trusts its folder, start and fresh keep its ids.
func sessionSetting(home string, path []string) error {
	if path[0] != "sessions" {
		return nil
	}
	if len(path) < 3 || path[2] != "args" {
		return fmt.Errorf("session.config: %s is the module's (adopt records a session, start and fresh its ids); a session's setting is sessions.<name>.args", strings.Join(path, "."))
	}
	c, err := readConfig(home)
	if err != nil {
		return err
	}
	if c.Sessions[path[1]] == nil {
		return fmt.Errorf("session.unknown: no session %q in %s (session adopt records one)", path[1], configPath(home))
	}
	return nil
}

// configValue is raw as the value of a field of type t: text as it is (unquoted if it is a JSON string), anything
// else JSON that decodes into t.
func configValue(key string, t reflect.Type, raw string) (any, error) {
	if t.Kind() == reflect.String {
		var s string
		if json.Unmarshal([]byte(raw), &s) == nil {
			return s, nil
		}
		return raw, nil
	}
	var v any
	if err := json.Unmarshal([]byte(raw), &v); err != nil {
		return nil, fmt.Errorf("session.config: %s takes %s as JSON, not %q", key, typeWord(t), raw)
	}
	if err := json.Unmarshal([]byte(raw), reflect.New(t).Interface()); err != nil {
		return nil, fmt.Errorf("session.config: %s takes %s, not %s", key, typeWord(t), raw)
	}
	return v, nil
}

func typeWord(t reflect.Type) string {
	for t.Kind() == reflect.Pointer {
		t = t.Elem()
	}
	switch t.Kind() {
	case reflect.Slice:
		return `a list, e.g. ["a","b"]`
	case reflect.Map:
		return `an object, e.g. {"NAME":"value"}`
	case reflect.Struct:
		return "an object with " + strings.Join(configNames(t, ""), ", ")
	}
	return t.Kind().String()
}

// configOverview is `session config`: every setting of Config with its value, one line each, a session's args
// under it, and the keys config.json has that this build does not know (kept as they are).
func configOverview(w io.Writer, home string) error {
	b, err := readConfigFile(home)
	if err != nil {
		return err
	}
	c, err := readConfig(home)
	if err != nil {
		return err
	}
	fmt.Fprintf(w, "%s\n\n", configPath(home))
	row := func(key string, v json.RawMessage, ok bool) {
		val := "not set" + configDefault(key)
		if ok {
			var out bytes.Buffer
			json.Compact(&out, v)
			val = out.String()
		}
		fmt.Fprintf(w, "  %-22s %s\n", key, val)
	}
	t := reflect.TypeOf(Config{})
	known := map[string]bool{}
	for i := 0; i < t.NumField(); i++ {
		n, _, _ := strings.Cut(t.Field(i).Tag.Get("json"), ",")
		known[n] = true
		if n == "sessions" {
			continue
		}
		v, ok := config.GetPath(b, []string{n})
		row(n, v, ok)
	}
	for _, n := range c.names() {
		v, ok := config.GetPath(b, []string{"sessions", n, "args"})
		row("sessions."+n+".args", v, ok)
	}
	var other []string
	var top map[string]json.RawMessage
	json.Unmarshal(b, &top)
	for k := range top {
		if !known[k] {
			other = append(other, k)
		}
	}
	sort.Strings(other)
	if len(other) > 0 {
		fmt.Fprintf(w, "\n  kept, not a setting of this build: %s\n", strings.Join(other, ", "))
	}
	fmt.Fprintln(w, "\nchange one:  cockpit session config <key> <value>     e.g. cockpit session config look 'look: something new may be waiting for you'")
	return nil
}
