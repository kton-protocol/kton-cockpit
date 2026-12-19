// Package module is the door through which a module joins the cockpit (ADR-011 section 5, specified in
// ADR-015 section 1). A module is a Go package that registers itself from init:
//
//	func init() {
//		module.Register(module.Module{Name: "tool", Commands: ..., Profiles: ..., Words: ...})
//	}
//
// and is linked by importing it. A module reaches the core only through Publish, Say, Ask, the executor
// and the index's read side. It never opens a registry and never signs anything itself.
//
// What a module brings:
//   - Commands, the operator commands of `cockpit <name> …`. They are CLI only (SPEC §6) and never on
//     MCP: what an agent may do goes through the three verbs.
//   - Profiles, the package profiles `cockpit install` hands to this module: a package of such a
//     profile is installed with `cockpit <name> install`, not with plain install.
//   - Words, the templates and named queries it brings (templates/<name>.json, queries/<name>.rq),
//     compiled into the binary and so the same in every repository. They are admitted like a
//     package's: only when the configuration names the module in claims.allowedModules.
//   - Features, stable words for what the module can do (SPEC §6), which `version --json` and serve's
//     version answers list after the core's, so a frontend can offer a module's command only where it is linked.
//   - Config, the sections of cockpit.config.json it owns with their schema fragments, and its verbs (config.go).
//   - Corpus, a proposal of what a publish stands on, asked before the publish signs when the person named
//     no corpus (SPEC §7.1, ADR-032); only where the configuration names the module in claims.allowedModules.
//   - Tools, its MCP tools (ADR-033 section 8, SPEC §6.4): `cockpit mcp` serves each as <module>_<name>, only
//     where the module is on. A tool signs nothing, unless it declares Signs: then it is a verb (ADR-009,
//     ADR-036 section 2), served only where the configuration's verbs names it, and it signs through the core.
//
// This package imports nothing of the cockpit, so the core can consult it without a cycle.
package module

import (
	"context"
	"encoding/json"
	"fmt"
	"io/fs"
	"path"
	"reflect"
	"regexp"
	"slices"
	"sort"
	"strings"
	"sync"
)

// Command is one operator command of a module: `cockpit <module> <Name> args…`.
type Command struct {
	Name  string
	Usage string // one line: the arguments and what it does
	Run   func(ctx context.Context, args []string) error
	// Answer, when set, is the command's answer as data for the repository at dir: `cockpit serve` offers
	// it as the method <module>/<name>.
	Answer func(ctx context.Context, dir string) (any, error)
}

// Module is what a module registers.
type Module struct {
	Name     string    // the operator command group: `cockpit <name> …`
	Commands []Command // operator commands, CLI only (SPEC §6): never on MCP
	Profiles []string  // the package profiles `cockpit install` hands to this module
	// OneShot declares that every command of the module runs to completion and ends, so it may take a
	// signing key's passphrase from the terminal or KTON_KEY_PASSPHRASE like say does. A module that does
	// not say so is treated as a server (a command that runs long or answers requests would otherwise
	// hold the passphrase and sign for whoever reaches it, ADR-021 section 2.4): an encrypted key is
	// refused with identity.locked there.
	OneShot bool
	Words   fs.FS // templates/<name>.json and queries/<name>.rq; nil when it brings none
	// Notes are lines `cockpit doctor` says about the module, for the repository at dir.
	Notes func(ctx context.Context, dir string) []string
	// Methods are the methods `cockpit serve` answers besides the core's ("run/list"), for the repository at dir.
	Methods map[string]Method
	// Events is the module's source of serve events for the repository at dir: its first call emits nothing.
	Events func(dir string) func(emit func(method string, params any))
	// ShowWorkflow and RunWorkflow serve an installed workflow as an MCP tool (--runs): its steps and holes
	// as JSON, and a run in workdir ("": the default).
	ShowWorkflow func(ctx context.Context, dir, name string) (json.RawMessage, error)
	RunWorkflow  func(ctx context.Context, dir, name, workdir string, bindings map[string]string) (any, error)
	// Actions are what a listen-rule may run instead of a workflow (ADR-026 amendment A1), by name: a rule
	// names one as <module>.<name>. They run only from a rule, never from the command line or MCP.
	Actions map[string]RuleAction
	// Features are stable words for what the module can do that a frontend may need to know before it relies
	// on it, like the core's (cockpit.Features): lowercase dotted words, e.g. "session.open". `version
	// --json` and serve's version answers list them after the core's, in the order declared here. A word
	// the core lists (ReservedFeatures) or another module declares is refused at registration.
	Features []string
	// Corpus proposes the corpus of a publish (ADR-032, SPEC §7.1): what the result stands on, as the module
	// knows it (the recorder: the record a file was based on). Publish asks it before it signs, and only when
	// the caller named no corpus and did not turn the proposal off (PublishRequest.NoModuleCorpus), and only
	// where claims.allowedModules names the module. The entries are checked as a hand-given corpus is, printed
	// and answered with the module's name. An error stops the publish before anything is written: a
	// *cockpit.Refusal with its code and reason, any other named after the module. nil: proposes nothing.
	Corpus func(ctx context.Context, ask CorpusAsk) ([]CorpusEntry, error)
	// Tools are the module's MCP tools (ADR-033 section 8): `cockpit mcp` serves each as <module>_<name>, only
	// where the module is on in the repository (SPEC §6.4). Unlike Commands they are for an agent.
	Tools []Tool
	// Config is the module's part of cockpit.config.json (ADR-033 section 1.2): the sections it owns with
	// their schema fragments, and its verbs under the `verbs` ceiling (config.go).
	Config Config
}

// Tool is one MCP tool of a module. It is the module's Go API with a schema: Call parses nothing of its own
// and decides nothing the Go API does not (PRINCIPLES.md 3).
type Tool struct {
	Name        string // the tool is <module>_<Name>; lowercase letters, digits and underscores
	Description string // what the tool does, for the agent that reads the tool list
	// Input is a new value of the tool's input type, a pointer to a struct: the tool's input schema is inferred
	// from it, and a call's arguments are decoded into it strictly (an argument it does not name is refused).
	// nil: the tool takes no argument.
	Input func() any
	// Call runs the tool for the repository at dir with the decoded input (nil when Input is nil). Its answer
	// is the tool's result; an error is the tool's error, a *cockpit.Refusal with its code as the verbs' are.
	Call func(ctx context.Context, dir string, in any) (any, error)
	// Signs declares that Call signs (through the core, with the repository's identity): the tool is then a
	// verb in ADR-009's sense (ADR-036 section 2), served only where the configuration's verbs names it as
	// <module>.<Name>, and refused verb.disabled otherwise. A tool that does not declare it signs nothing.
	Signs bool
}

// ToolName is the name `cockpit mcp` serves a module's tool under: <module>_<tool>.
func ToolName(m Module, t Tool) string { return m.Name + "_" + t.Name }

// VerbName is the name the configuration's verbs gives a module's signing tool: <module>.<tool>.
func VerbName(m Module, t Tool) string { return m.Name + "." + t.Name }

// toolWord is the shape of a tool's name.
// CockpitVersion is the running cockpit's version, as `cockpit version` says it (cli.Version): the command line sets
// it before any command runs. A module that fetches something of its own release (`cockpit index install`) reads it
// here, since a module cannot import the command line.
var CockpitVersion = "(devel)"

var toolWord = regexp.MustCompile(`^[a-z][a-z0-9_]*$`)

// checkTools refuses a tool without a plain name or Call, one named twice, and one whose Input is not a
// pointer to a struct.
func checkTools(m Module) error {
	seen := map[string]bool{}
	for _, t := range m.Tools {
		if !toolWord.MatchString(t.Name) || t.Call == nil {
			return fmt.Errorf("module %q: the tool %q needs a plain name (lowercase letters, digits, _) and Call", m.Name, t.Name)
		}
		if seen[t.Name] {
			return fmt.Errorf("module %q: the tool %q is declared twice", m.Name, t.Name)
		}
		seen[t.Name] = true
		if t.Input != nil {
			if v := reflect.TypeOf(t.Input()); v == nil || v.Kind() != reflect.Pointer || v.Elem().Kind() != reflect.Struct {
				return fmt.Errorf("module %q: the tool %q's Input must give a pointer to a struct, not %v", m.Name, t.Name, v)
			}
		}
	}
	return nil
}

// CorpusAsk is what a module's Corpus is asked about: the publish as the caller gave it, its paths relative
// to the repository's root (a base already applied), Cmd as given.
type CorpusAsk struct {
	Root    string   // the repository's root directory
	Cmd     string   // the command the publish records
	Inputs  []string // repo-relative input paths
	Outputs []string // repo-relative output paths named by the caller (empty for outputDir, outputsIn)
}

// CorpusEntry is one entry a module proposes: the record it names (a whole id or an IRI, as a hand-given
// entry), the module's rule that found it and what it says, one line, for the person who signs it.
type CorpusEntry struct {
	ID   string
	Rule string
	Says string
}

// RuleAction is a module's action (ADR-026 A1). Run gets the rule, the claim and the value the rule takes from it,
// and says nothing: the only claim a call leaves is the listener's listen-ran.
type RuleAction struct {
	Usage string
	Run   func(ctx context.Context, dir string, in ActionInput) (ActionResult, error)
}

// ActionInput is what a listen-rule hands an action.
type ActionInput struct {
	Rule  string `json:"rule"`  // the rule's claim id
	Claim string `json:"claim"` // the id of the claim that matched
	Hole  string `json:"hole,omitempty"`
	Value string `json:"value"`
	// Template and Fields are the matched claim as the listener decoded it: its template name and its field values
	// (each as the statement holds it), so an action can name what arrived without reading the claim again.
	Template string         `json:"template,omitempty"`
	Fields   map[string]any `json:"fields,omitempty"`
}

// ActionResult is an action's answer: done, or queued (accepted, delivered later by the module). An action
// that can never deliver returns an error instead. Joined names what this call was folded into when the
// module coalesces calls (one delivery for several); the listener's listen-ran carries it.
type ActionResult struct {
	State  string `json:"state"` // ActionDone or ActionQueued
	Joined string `json:"joined,omitempty"`
	Detail any    `json:"detail,omitempty"`
}

// The states an action answers.
const (
	ActionDone   = "done"
	ActionQueued = "queued"
)

// LookupAction returns the action named <module>.<name>, and its module.
func LookupAction(name string) (RuleAction, Module, bool) {
	mod, act, ok := strings.Cut(name, ".")
	if !ok {
		return RuleAction{}, Module{}, false
	}
	m, found := Lookup(mod)
	if !found {
		return RuleAction{}, Module{}, false
	}
	a, has := m.Actions[act]
	return a, m, has && a.Run != nil
}

// Method is a serve method: params are decoded strictly into Params().
type Method struct {
	Params func() any
	Call   func(ctx context.Context, c Connection, dir string, params any) (any, error)
}

// Connection is the serve connection a method runs in: Go runs work for as long as it lasts, and atEnd
// when it ends, 10 s after work was told to stop.
type Connection interface {
	Go(work func(ctx context.Context), atEnd func())
}

// Reserved are the core's own commands. A module cannot take one of them as its name, or the core's
// command would shadow the module's. A word the core hands to a module of the same name (index) is the
// module's, not reserved (cli's TestMain_EveryCoreCommandIsReserved keeps the list whole).
var Reserved = []string{
	"mcp", "serve", "init", "show", "doctor", "scope", "publish", "say", "ask", "identity", "version", "run",
	"keygen", "pin", "trust", "federation", "sync", "config", "install", "workflow", "asif", "ui", "load",
	"reproduce", "help",
}

// ReservedMethods are the methods `cockpit serve` answers itself. A module's Methods cannot take one of
// them, or serve would let it replace the core's (cli's TestServe_EveryCoreMethodIsReserved keeps the list whole).
var ReservedMethods = []string{
	"initialize", "shutdown", "exit", "publish", "say", "say/batch", "ask", "say/templates", "ask/questions",
	"ui/list", "ui/cat", "show/snapshot", "federation/list", "federation/pull", "trust/list", "config/get", "doctor", "version", "identity",
}

// ReservedFeatures are the core's feature words (cockpit.Features, which cockpit's
// TestFeatures_TheCoreWordsAreReserved keeps equal to this list). A module cannot declare one of them.
var ReservedFeatures = []string{"say.batch", "say.stored-fields", "identity", "say.unless-said", "runs", "federation.pull", "publish.claims", "publish.heading"}

// featureWord is the shape of a feature word: lowercase parts of letters, digits and dashes, joined by dots.
var featureWord = regexp.MustCompile(`^[a-z][a-z0-9-]*(\.[a-z][a-z0-9-]*)*$`)

// ValidFeature reports whether w has the shape of a feature word.
func ValidFeature(w string) bool { return featureWord.MatchString(w) }

var (
	mu      sync.RWMutex
	modules = map[string]Module{}
)

// Register adds a module. It is called from init, so a mistake is a programming error and panics:
// a name taken twice or reserved by the core, a command named twice or without Run, a profile claimed
// by two modules, a feature word that is malformed, the core's or claimed by two modules, Words that
// do not read, or a tool without a plain name or Call, named twice or with an Input that is no struct.
func Register(m Module) {
	if err := register(m); err != nil {
		panic("cockpit module: " + err.Error())
	}
}

func register(m Module) error {
	mu.Lock()
	defer mu.Unlock()
	if m.Name == "" || strings.ContainsAny(m.Name, " /:") || strings.HasPrefix(m.Name, "-") {
		return fmt.Errorf("a module needs a plain name, not %q", m.Name)
	}
	for _, r := range Reserved {
		if m.Name == r {
			return fmt.Errorf("%q is a core command, not a module name", m.Name)
		}
	}
	if _, dup := modules[m.Name]; dup {
		return fmt.Errorf("the module %q is registered twice", m.Name)
	}
	seen := map[string]bool{}
	for _, c := range m.Commands {
		if c.Name == "" || c.Run == nil {
			return fmt.Errorf("module %q: a command needs a name and Run", m.Name)
		}
		if seen[c.Name] {
			return fmt.Errorf("module %q: the command %q is declared twice", m.Name, c.Name)
		}
		seen[c.Name] = true
	}
	for name, a := range m.Actions {
		if name == "" || strings.ContainsAny(name, " ./:") || a.Run == nil {
			return fmt.Errorf("module %q: the action %q needs a plain name and Run", m.Name, name)
		}
	}
	for name := range m.Methods {
		if slices.Contains(ReservedMethods, name) {
			return fmt.Errorf("module %q: the method %q is the core's", m.Name, name)
		}
	}
	for _, p := range m.Profiles {
		for _, other := range modules {
			for _, q := range other.Profiles {
				if p == q {
					return fmt.Errorf("the profile %s is claimed by both %q and %q", p, other.Name, m.Name)
				}
			}
		}
	}
	declared := map[string]bool{}
	for _, f := range m.Features {
		if !ValidFeature(f) {
			return fmt.Errorf("module %q: the feature %q is not a feature word (lowercase, dotted, e.g. session.open)", m.Name, f)
		}
		if slices.Contains(ReservedFeatures, f) {
			return fmt.Errorf("the feature %s is claimed by both the core and %q", f, m.Name)
		}
		if declared[f] {
			return fmt.Errorf("module %q: the feature %s is declared twice", m.Name, f)
		}
		declared[f] = true
		for _, other := range modules {
			if slices.Contains(other.Features, f) {
				return fmt.Errorf("the feature %s is claimed by both %q and %q", f, other.Name, m.Name)
			}
		}
	}
	if _, _, err := words(m); err != nil {
		return fmt.Errorf("module %q: %w", m.Name, err)
	}
	if err := checkTools(m); err != nil {
		return err
	}
	cmu.Lock()
	defer cmu.Unlock()
	if err := checkConfig(m.Name, m.Config); err != nil {
		return err
	}
	addConfig(m.Name, m.Config)
	m.Features = slices.Clone(m.Features)
	modules[m.Name] = m
	return nil
}

// Lookup returns the module registered under name.
func Lookup(name string) (Module, bool) {
	mu.RLock()
	defer mu.RUnlock()
	m, ok := modules[name]
	return m, ok
}

// All returns the registered modules, sorted by name.
func All() []Module {
	mu.RLock()
	defer mu.RUnlock()
	out := make([]Module, 0, len(modules))
	for _, m := range modules {
		out = append(out, m)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

// Features returns the feature words of the registered modules: the modules by name, as All lists them,
// each module's words in the order it declared them. The core's words are not among them.
func Features() []string {
	out := []string{}
	for _, m := range All() {
		out = append(out, m.Features...)
	}
	return out
}

// ForProfile returns the module that a package of this profile is handed to.
func ForProfile(profile string) (Module, bool) {
	mu.RLock()
	defer mu.RUnlock()
	for _, m := range modules {
		for _, p := range m.Profiles {
			if p == profile {
				return m, true
			}
		}
	}
	return Module{}, false
}

// Command returns the module's command of this name.
func (m Module) Command(name string) (Command, bool) {
	for _, c := range m.Commands {
		if c.Name == name {
			return c, true
		}
	}
	return Command{}, false
}

// Templates returns the templates the module brings, by name.
func (m Module) Templates() (map[string][]byte, error) {
	t, _, err := words(m)
	return t, err
}

// Queries returns the named queries the module brings, by name.
func (m Module) Queries() (map[string][]byte, error) {
	_, q, err := words(m)
	return q, err
}

// words reads templates/*.json and queries/*.rq from the module's Words. Anything else there is an
// error rather than ignored, as a stray file in a repository's template directory is.
func words(m Module) (templates, queries map[string][]byte, err error) {
	templates, queries = map[string][]byte{}, map[string][]byte{}
	if m.Words == nil {
		return templates, queries, nil
	}
	err = fs.WalkDir(m.Words, ".", func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			if p == "." || p == "templates" || p == "queries" {
				return nil
			}
			return fmt.Errorf("words: unexpected directory %s (only templates/ and queries/)", p)
		}
		dir, file := path.Split(p)
		var dst map[string][]byte
		var ext string
		switch dir {
		case "templates/":
			dst, ext = templates, ".json"
		case "queries/":
			dst, ext = queries, ".rq"
		default:
			return fmt.Errorf("words: %s is neither in templates/ nor in queries/", p)
		}
		if !strings.HasSuffix(file, ext) {
			return fmt.Errorf("words: %s should end in %s", p, ext)
		}
		b, err := fs.ReadFile(m.Words, p)
		if err != nil {
			return err
		}
		dst[strings.TrimSuffix(file, ext)] = b
		return nil
	})
	return templates, queries, err
}
