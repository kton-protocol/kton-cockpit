package cli

// configcmd.go is `cockpit config`: this repository's configuration, read and changed one value at a
// time, without opening the JSON.
//
//	cockpit config                         the main settings that shape what the verbs do
//	cockpit config persist.share           one value, as JSON
//	cockpit config persist.share off       set it (on/off, true/false, a number, JSON, or text)
//	cockpit config execution.network --unset
//	cockpit config schema                  the schema of cockpit.config.json for this build: the core's
//	                                       sections and the linked modules' (ADR-033 section 1.2)
//
// A change is written, then the configuration is loaded the way every verb loads it. If that
// refuses — a binding that no longer matches the remote, a private key in a tier — the file is put
// back and the reason is said. Trust tiers, the identity, the image and the sources have their own
// commands (trust, keygen, pin, federation), which also check what they take in.

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"reflect"
	"sort"
	"strings"

	"github.com/kton-protocol/kton-cockpit/internal/config"
)

// ConfigShown is `config --json`: the configuration file as it stands (defaults are not filled in;
// cockpit.config.schema.json names them) and the session this checkout signs as.
type ConfigShown struct {
	Path      string          `json:"path"`
	SessionID string          `json:"sessionId"`
	Config    json.RawMessage `json:"config"`
}

// configShown is `config --json` and serve's config/get: the configuration file as it is written, where it
// is, and the session this checkout signs as.
func configShown(cfg *config.Config) (ConfigShown, error) {
	cfgPath := config.ConfigPath(cfg.RepoRoot)
	b, err := os.ReadFile(cfgPath)
	if err != nil {
		return ConfigShown{}, err
	}
	return ConfigShown{Path: cfgPath, SessionID: cfg.Identity.SessionID, Config: json.RawMessage(b)}, nil
}

func runConfig(ctx context.Context, args []string) error {
	if len(args) == 1 && args[0] == "schema" {
		// The schema of this build (ADR-033 section 1.2): it needs no repository.
		b, err := config.Schema()
		if err != nil {
			return err
		}
		_, err = os.Stdout.Write(b)
		return err
	}
	cfg, err := config.Load(ctx, ".")
	if err != nil {
		return err
	}
	cfgPath := config.ConfigPath(cfg.RepoRoot)
	if len(args) == 1 && args[0] == "--json" {
		shown, err := configShown(cfg)
		if err != nil {
			return err
		}
		return printJSON(shown)
	}
	switch len(args) {
	case 0:
		configOverview(cfg, cfgPath)
		return nil
	case 1:
		b, _ := os.ReadFile(cfgPath)
		v, ok := config.GetPath(b, strings.Split(args[0], "."))
		if !ok {
			fmt.Printf("not set — the default applies (cockpit config shows it)\n")
			return nil
		}
		var out bytes.Buffer
		json.Indent(&out, v, "", "  ")
		fmt.Println(out.String())
		return nil
	case 2:
	default:
		return fmt.Errorf("usage: cockpit config [key [value|--unset]]")
	}

	key, raw := args[0], args[1]
	path := strings.Split(key, ".")
	// A key the configuration does not have would be written and then ignored on load: a typo such as
	// persist.sharee would leave persist.share as it was and say nothing.
	if !knownKey(reflect.TypeOf(config.Raw{}), path) {
		return fmt.Errorf(".kton/cockpit.config.json has no setting %s (cockpit config lists the main ones, "+
			"cockpit.config.schema.json all of them)", key)
	}
	before, err := os.ReadFile(cfgPath)
	if err != nil {
		return err
	}
	edit := config.Set(path, parseValue(raw))
	if raw == "--unset" {
		edit = config.Unset(path)
	}
	if err := config.EditFile(cfgPath, edit); err != nil {
		return err
	}
	loaded, err := config.Load(ctx, ".")
	if err != nil {
		os.WriteFile(cfgPath, before, 0o644)
		return fmt.Errorf("%v\n(.kton/cockpit.config.json is unchanged)", strings.TrimPrefix(err.Error(), "cockpit: "))
	}
	b, _ := os.ReadFile(cfgPath)
	if v, ok := config.GetPath(b, path); ok {
		fmt.Printf("%s = %s\n", key, v)
	} else {
		fmt.Printf("%s unset\n", key)
	}
	// In local mode there is no git to commit to (SPEC §5.3): the file is kept where it is.
	if !loaded.Raw.Repo.IsLocal() {
		fmt.Println("  commit .kton/cockpit.config.json to keep it")
	}
	return nil
}

// knownKey reports whether path names a setting of t, by the JSON names config.Raw is read with.
// Below a map or a value that decodes itself (the repo block an extension backend defines, a
// federation source), any key is the reader's to judge, so the load that follows decides.
func knownKey(t reflect.Type, path []string) bool {
	for t.Kind() == reflect.Pointer {
		t = t.Elem()
	}
	if len(path) == 0 {
		return true
	}
	if reflect.PointerTo(t).Implements(reflect.TypeOf((*json.Unmarshaler)(nil)).Elem()) {
		return true
	}
	switch t.Kind() {
	case reflect.Map, reflect.Interface:
		return true
	case reflect.Struct:
		for i := 0; i < t.NumField(); i++ {
			f := t.Field(i)
			name, _, _ := strings.Cut(f.Tag.Get("json"), ",")
			if name == "" {
				name = f.Name
			}
			if name == path[0] && name != "-" {
				return knownKey(f.Type, path[1:])
			}
		}
	}
	return false
}

func parseValue(s string) any {
	switch strings.ToLower(s) {
	case "on", "yes":
		return true
	case "off", "no":
		return false
	}
	var v any
	if json.Unmarshal([]byte(s), &v) == nil {
		return v
	}
	return s
}

func configOverview(cfg *config.Config, cfgPath string) {
	r := cfg.Raw
	on := func(b bool) string {
		if b {
			return "on"
		}
		return "off"
	}
	row := func(key, val, hint string) {
		if hint != "" {
			hint = "→ " + hint
		}
		fmt.Println(strings.TrimRight(fmt.Sprintf("  %-27s %-44s %s", key, val, hint), " "))
	}
	fmt.Printf("%s\n\n", cfgPath)
	if r.Repo.IsLocal() {
		row("repo", "local mode, bound to "+r.Repo.Root, "")
	} else {
		row("repo", r.Repo.Bound()+" (= origin remote)", "")
		row("persist.commit", on(r.Persist.CommitEnabled()), "")
		row("persist.share", on(r.ShareEnabled()), "")
	}
	row("identity", cfg.Identity.SessionID, "cockpit keygen")
	tiers := make([]string, 0, len(r.Trust.Tiers))
	for _, t := range r.Trust.Tiers {
		tiers = append(tiers, fmt.Sprintf("%s (%d)", t, len(cfg.TierKeys(t))))
	}
	sort.Strings(tiers)
	row("trust.tiers", strings.Join(tiers, ", "), "cockpit trust")
	if r.Execution.NeedsNoImage() {
		row("execution.executor", r.Execution.Executor+" — runs without an image", "")
		row("execution.network", on(r.Execution.Network), "")
	} else if r.Execution.Enabled() {
		img := r.Execution.Image
		if len(img) > 44 {
			img = img[:43] + "…"
		}
		row("execution.image", img, "cockpit pin")
		row("execution.network", on(r.Execution.Network), "")
	} else {
		row("execution.image", "none — commands are recorded, not run", "cockpit pin")
	}
	var srcs []string
	for _, s := range r.Federation.Sources {
		srcs = append(srcs, s.Name+" ("+s.Kind+")")
	}
	row("federation.sources", orDefault(strings.Join(srcs, ", "), "none"), "cockpit federation")
	row("index.kind", r.Index.KindOrDefault(), "")
	row("claims.allowedTemplates", strings.Join(r.Claims.AllowedTemplates, ", "), "")
	row("reproduction.requiredLevel", orDefault(r.Reproduction.RequiredLevel, "absent: L0 and L1 both recorded"), "")
	row("union.publish", on(r.Union.Publish), "")
	row("anchor.enabled", on(r.Anchor.Enabled), "")
	fmt.Println("\nchange one:  cockpit config <key> <value>     e.g. cockpit config persist.share off")
}
