// Package cli is the cockpit command line: the verbs (publish, say, ask), run, install, workflow,
// scope, show, init, doctor, keygen and the MCP surface. It holds no kernel logic of its own — the
// kernels are linked as libraries through the cockpit package.
//
// It is a package rather than a main so that a binary composed with an extension backend
// (cockpit-improve, ADR-008) is this same program plus one import.
package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"os"
	"path/filepath"
	"runtime/debug"
	"slices"
	"strings"

	"github.com/kton-protocol/kton-cockpit/cockpit"
	"github.com/kton-protocol/kton-cockpit/cockpit/backend"
	"github.com/kton-protocol/kton-cockpit/cockpit/mcpsurface"
	"github.com/kton-protocol/kton-cockpit/cockpit/module"
	"github.com/kton-protocol/kton-cockpit/cockpit/show"
	"github.com/kton-protocol/kton-cockpit/internal/binaries"
	"github.com/kton-protocol/kton-cockpit/internal/config"
	"github.com/kton-protocol/kton-cockpit/internal/container"
	"github.com/kton-protocol/kton-cockpit/internal/httpguard"
	"github.com/kton-protocol/kton-cockpit/internal/keyload"
	"github.com/kton-protocol/kton-cockpit/internal/material"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"kton.dev/plankton/keys"
)

// Main is the cockpit command line. A composed binary (cockpit-improve: the core plus an extension
// backend, ADR-008) calls it from its own main after importing its backends.
func Main() {
	// First, before anything starts a child (git, the container CLI, a shimmed tool, a workflow step):
	// the passphrase variable is taken out of the environment so none of them inherits it (ADR-021
	// section 2.3). The value is held for the keys that need it, and dropped when the command ends.
	keys.TakeEnvPassphrase()
	defer keyload.Forget()
	os.Args = asStarted(os.Args)
	module.CockpitVersion = Version
	if len(os.Args) < 2 {
		usage()
		os.Exit(2)
	}

	if help, ok := helpFor(os.Args[1:]); ok {
		fmt.Print(help)
		return
	}
	ctx := context.Background()
	if os.Args[1] != "doctor" { // doctor refuses a key nothing declares; every other command warns once
		config.Warnings = os.Stderr
	}
	enterMode(os.Args[1])
	jsonMode = wantsJSON(os.Args[1], os.Args[2:])
	var err error
	switch run, ok := commands[os.Args[1]]; {
	case os.Args[1] == "help" || os.Args[1] == "-h" || os.Args[1] == "--help":
		usage()
		return
	case ok:
		err = run(ctx, os.Args[2:])
	default:
		m, ok := module.Lookup(os.Args[1])
		if !ok && catalogUnit(os.Args[1]) {
			// A module of the catalog this binary does not link: module.absent, naming the builds that hold
			// it, rather than the usage (ADR-033 section 7).
			err = cockpit.ModuleAbsent(os.Args[1], "cockpit "+os.Args[1])
			break
		}
		if !ok {
			usage()
			os.Exit(2)
		}
		err = runModule(ctx, m, os.Args[2:])
	}
	if errors.Is(err, errNotReady) {
		// Doctor ran and said what is missing; the exit code says it to a script.
		os.Exit(exitNotReady)
	}
	if errors.Is(err, errAnswered) {
		os.Exit(1) // the answer printed says what failed
	}
	if err != nil {
		exitIfRefused(err)
		// Configuration errors carry the prefix themselves, for the MCP surface; once is enough.
		reason := strings.TrimPrefix(err.Error(), "cockpit: ")
		if jsonMode {
			printFailure(&cockpit.Refusal{Code: "error", Reason: reason})
		}
		fmt.Fprintln(os.Stderr, "cockpit:", graphicLines(reason))
		os.Exit(1)
	}
}

// enterMode says what kind of process this is, by the command it runs, before any key is read.
func enterMode(cmd string) {
	// Fail closed (ADR-021 section 2.4): a process takes no signing-key passphrase unless it opts in,
	// and only the commands known to run to completion and end do. They may ask the person on the
	// terminal, keep a key they unlocked for the rest of the process, and read KTON_KEY_PASSPHRASE.
	// mcp, serve, asif, a module's command that does not declare module.OneShot, and any command
	// not listed stay server-like: an encrypted key there is identity.locked, not read from the environment.
	ends := oneShotCommands[cmd]
	if m, ok := module.Lookup(cmd); !ends && ok && m.OneShot {
		ends = true
	}
	if ends {
		keyload.SetOneShot(true)
	}
	module.SetCommandLine(ends)
}

// oneShotCommands are the core commands that sign or read a signing key and run to completion.
var oneShotCommands = map[string]bool{
	"say": true, "publish": true, "ask": true, "run": true, "reproduce": true, "install": true,
	"workflow": true, "scope": true,
}

// jsonMode is set when the caller asked for JSON: --json before any "--", or a verb's JSON
// argument. Then a refusal or an error is a JSON object on stdout as well, so a script that parses
// stdout gets one document whatever happened (SPEC §6).
var jsonMode bool

func wantsJSON(cmd string, args []string) bool {
	if (cmd == "publish" || cmd == "say" || cmd == "ask") && len(args) > 0 && strings.HasPrefix(strings.TrimSpace(args[0]), "{") {
		return true
	}
	if cmd == "say" && len(args) > 0 && args[0] == "--batch" {
		return true // a batch answers one JSON document, refusal or not
	}
	return hasFlag(args, "--json")
}

// printFailure writes {code, clause, reason} to stdout.
func printFailure(r *cockpit.Refusal) {
	b, _ := json.Marshal(r)
	fmt.Println(string(b))
}

func usage() { fmt.Fprint(os.Stderr, usageText()) }

// commands are the core's words, each with what runs it. A module's words are the module's (module.Lookup).
// Every word here has its own lines in usageText, and `cockpit <word> help` prints them
// (TestHelp_EveryCommandAnswersHelp).
var commands = map[string]func(ctx context.Context, args []string) error{
	"mcp":        runMCP,
	"serve":      runServe,
	"init":       func(ctx context.Context, _ []string) error { return runInit(ctx) },
	"show":       runShow,
	"doctor":     runDoctor,
	"scope":      runScope,
	"publish":    func(ctx context.Context, args []string) error { return runVerb(ctx, "publish", args) },
	"say":        func(ctx context.Context, args []string) error { return runVerb(ctx, "say", args) },
	"ask":        func(ctx context.Context, args []string) error { return runVerb(ctx, "ask", args) },
	"identity":   runIdentity,
	"version":    func(_ context.Context, args []string) error { return runVersion(args) },
	"run":        runRun,
	"keygen":     runKeygen,
	"pin":        runPin,
	"trust":      runTrust,
	"federation": runFederation,
	"sync":       runSync,
	"config":     runConfig,
	"install":    func(ctx context.Context, args []string) error { return runModuleWord(ctx, "packages", "install", args) },
	"workflow": func(ctx context.Context, args []string) error {
		return runModuleWord(ctx, "packages", "workflow", args)
	},
	"asif":      runAsif,
	"ui":        runUI,
	"index":     func(ctx context.Context, args []string) error { return runModuleWord(ctx, "index", "index", args) },
	"load":      func(ctx context.Context, args []string) error { return runModuleWord(ctx, "index", "load", args) },
	"reproduce": func(ctx context.Context, args []string) error { return runModuleWord(ctx, "index", "reproduce", args) },
}

// asStarted is the command line as the cockpit reads it: started under the name ktonwatch (argv[0]'s base name
// exactly that: the link `cockpit recorder install` places), it is `cockpit ktonwatch …`, the watcher's verb, so
// no script stands between the editor and the watcher; under every other name the arguments are as they came.
// A build without the ktonwatch module then refuses it as module.absent, as `cockpit ktonwatch` would be.
func asStarted(args []string) []string {
	if len(args) > 0 && filepath.Base(args[0]) == "ktonwatch" {
		return append([]string{args[0], "ktonwatch"}, args[1:]...)
	}
	return args
}

// helpFor answers help for a command before the command runs: `init --help` used to scaffold the current
// directory, `mcp --help` to start the server, and `keygen help` made a key named "help". Help is asked by
//   - --help or -h anywhere after the command, up to a `--` (`scope seed --help` used to sign a genesis claim
//     for a scope named "--help", userinterface da39fdd8); what follows `--` is a command's own argument
//     (`run ... -- tool --help`) and is left alone;
//   - `help` as the command's first argument, or as the second after a subcommand (`scope seed help`);
//     `help` means help in every verb (MH 15.12.), so a file or a name "help" is ./help there;
//   - `cockpit help <command> …`.
//
// The answer comes from where the command's arguments are defined: the verbs' fields from the request types
// the JSON form is parsed into (verbhelp.go), a module's commands from what it registered, every other
// command's from its lines of the usage.
func helpFor(args []string) (string, bool) {
	if len(args) >= 2 && args[0] == "help" {
		args = append(slices.Clone(args[1:]), "help")
	}
	if len(args) < 2 || !(asksHelp(args[1:]) || args[1] == "help" ||
		(len(args) >= 3 && !strings.HasPrefix(args[1], "-") && args[2] == "help")) {
		return "", false
	}
	cmd := args[0]
	var b strings.Builder
	switch cmd {
	case "publish":
		verbHelp[cockpit.PublishRequest](&b, cmd)
		return b.String(), true
	case "say":
		verbHelp[cockpit.SayRequest](&b, cmd)
		return b.String(), true
	case "ask":
		verbHelp[cockpit.AskRequest](&b, cmd)
		return b.String(), true
	}
	if m, ok := module.Lookup(cmd); ok {
		return moduleHelp(m), true
	}
	in := false
	for _, l := range strings.Split(usageText(), "\n") {
		if f := strings.Fields(l); len(f) >= 2 && f[0] == "cockpit" && strings.HasPrefix(l, "  cockpit ") {
			in = f[1] == cmd
		} else if !strings.HasPrefix(l, "   ") {
			in = false
		}
		if in {
			b.WriteString(l + "\n")
		}
	}
	if b.Len() == 0 {
		return usageText(), true
	}
	return b.String(), true
}

// asksHelp reports whether args carry --help or -h before a `--`.
func asksHelp(args []string) bool {
	for _, a := range args {
		if a == "--" {
			return false
		}
		if a == "--help" || a == "-h" {
			return true
		}
	}
	return false
}

func usageText() string {
	return fmt.Sprintf(`cockpit - kton-cockpit

usage:
  cockpit publish --in FILE... --out FILE... -- COMMAND   record a result as a signed foton
  cockpit say     <template> <run|file|sha256:id> [field=value]...   claim something about it
  cockpit ask     <question> <run|file|sha256:id>          ask, re-verified against your trust tiers
                  say and ask with no arguments list the templates and the questions; --json prints
                  the full answer. A JSON argument ('{...}' [--field NAME]) works as before.
                  say --batch <file.jsonl | ->: many claims in one write, one request per line
                  say --unless-said: a claim this key said before and has not replaced is not signed
                  (only then does say look for it: on a large registry the lookup costs seconds)
  cockpit identity [--as NAME] [--json]   who this checkout (or NAME of its keyring) signs as: name,
                   trust tier, both keys, each fact checked now; exit 3 when one does not hold;
                   off unless verbs.identity is true

  cockpit run --dir DIR --in [NAME=]FILE... -- COMMAND...
                   run one step in DIR (inputs copied in), record what it wrote there
%s  cockpit run      also run folders: new / <slug> / list — clone inputs, execute, record
  cockpit scope    seed <name> [--parent P] [--as KEY] / seal <name> / read <file> — a nekton scope
  cockpit pin      pin the image publish and run execute in, by digest (pin <image>)
  cockpit trust    add <tier> <peer checkout|git URL|source name> / list / remove <tier>
  cockpit federation  add <name> <git-URL|checkout> / list / pull / remove — read other registries
  cockpit sync     take in what others shared, share what is here, then pull the federation sources
  cockpit config   show the configuration, or set one value (config persist.share off)
%s%s  cockpit keygen   make a signing identity (keys/<name>.key + .pub, and the claims pair); --encrypt protects the keys with a passphrase
                   --agent <name> [--tier <tier>]: an agent's key (a listener's, a lane's) for say --as, no checkout needed:
                   into the keyring, never bound; in a checkout it becomes identity.keyring, --tier trusts it there
  cockpit version  what this binary is, and which kernel is compiled into it
  cockpit mcp      start the MCP stdio server (cockpit_publish/cockpit_say/cockpit_ask, and
                   cockpit_identity when verbs.identity is on)
                   [--vocabulary] also a tool per query (ask_<name>) and template (say_<name>)
                   of the allowed packages; [--as NAME] every say signs as NAME;
                   [--scope NAME] their claims chain into that scope, about it by default;
                   [--bind VAR=VALUE]... fixes a query parameter $VAR;
                   [--runs] a tool per installed workflow (run_<name>), its holes as arguments
                   [--ui] cockpit_ui_list, read only: what ui list --json prints
  cockpit serve    --stdio: the frontend protocol for an editor extension, JSON-RPC 2.0 (SPEC §12.5)
  cockpit load     <file|sha256>... [--as TYPE] [--label NAME]: a file's RDF into the index as a graph
                   named by its hash (ADR-017), --label naming it for a query (nk:loadedAs); --list,
                   --drop <sha256>; signs nothing
  cockpit reproduce <query run id> [--timeout SECONDS] [--sign-anyway] [--json]: a query run
                   (ask sparql --reproducible) evaluated again over its pinned dataset, built from the
                   registries; a match signs the run's record when every key it rests on is trusted
                   here, or with --sign-anyway (ADR-020)
  cockpit init     scaffold .kton/ (configuration, templates) in the current repo
  cockpit doctor   validate .kton/cockpit.config.json + the repo binding; --json for a program,
                   exit 3 while a step marked ! is left
  cockpit show     serve this repo's records to a kton-web viewer
                   [addr] [--web <kton-web checkout>|$KTON_WEB]

a session never invokes 'init'/'doctor'/'show' — they are for the human operator setting up or
inspecting a participant repo. Only 'mcp' is registered as the tool surface (via .mcp.json), and
it exposes the verbs — publish, say, ask, and identity where the configuration turns it on; the
vocabulary tools are those verbs with arguments fixed, and --ui adds one read-only listing the
operator chose to give.
`, packageUsage, asifUsage, moduleUsage())
}

func runMCP(ctx context.Context, args []string) error {
	keyload.SetServer() // no one to ask, and no passphrase from the environment (ADR-021 section 2.4)
	o, err := parseMCPArgs(args)
	if err != nil {
		return err
	}
	server, err := mcpServer(ctx, o)
	if err != nil {
		return err
	}
	return server.Run(ctx, &mcp.StdioTransport{})
}

// mcpServer is the tool surface: the three verbs, and with --vocabulary the allowed packages'
// queries and templates as tools of their own, each one of the verbs with arguments fixed (SPEC §6.2).
func mcpServer(ctx context.Context, o mcpOptions) (*mcp.Server, error) {
	server := mcp.NewServer(&mcp.Implementation{Name: "kton-cockpit", Version: Version}, nil)
	c := cockpit.New(cockpit.Start{})
	say := func(ctx context.Context, in cockpit.SayRequest) (*cockpit.SayResult, error) {
		in, err := o.sayAs(in)
		if err != nil {
			return nil, err
		}
		return c.Say(ctx, in)
	}

	mcp.AddTool(server, &mcp.Tool{
		Name: "cockpit_publish",
		Description: "veröffentlichen: register a work result as a signed foton. Commits the given " +
			"input/output paths, builds commit-pinned permalinks, and records the computation via " +
			"`plankton author`. This is the only way to make git commits or plankton records in this repo.",
	}, mcpsurface.Handler(c.Publish))

	mcp.AddTool(server, &mcp.Tool{
		Name: "cockpit_say",
		Description: "sagen: bind a claim, from an allowed template, to a foton or file via " +
			"`nekton annotate`. For the reproduces template, the cockpit itself determines the " +
			"achieved level by running the reproduction precondition — it is never self-declared.",
	}, mcpsurface.Handler(say))

	mcp.AddTool(server, &mcp.Tool{
		Name: "cockpit_ask",
		Description: "fragen: query the registry graph (producer/uses/lineage/reproductions/about/by). " +
			"Every returned record is independently re-verified against this repo's configured trust " +
			"tiers before being included — never trusted from its declared keyid. " +
			"query sparql takes a SELECT or ASK of your own (field sparql), all in the default graph: " +
			"steps (prov:Activity, prov:used, prov:wasGeneratedBy), attributed with prov:wasAttributedTo " +
			"only where a trusted key verified them; and every claim a trusted key signed as a node " +
			"(nk:about, nk:predicate, its fields nk:lab/<field>, nk:signer with rdfs:label and nk:tier, " +
			"dct:created, nk:scope, nk:position, nk:replaces, nk:replacedBy), nk: = https://kton.dev/v/. " +
			"dataset nanopub reads the claims as nanopublication graphs instead. " +
			"A file or record sha256:<hex> is <https://kton.dev/o/<hex>>. No FROM, no SERVICE. " +
			"query feed returns the trusted records after a cursor (field cursor, empty for the start), " +
			"each with its signer, and the cursor to ask from next. " +
			"query kept (ref: a claim id or a unique start of it) returns the files the claim is about as its say " +
			"recorded them (record local, shared or none), each with current (same, changed, gone), here (the signed " +
			"bytes are in this checkout's stores) and signed (the claim carries the hash). " +
			"Every answer but feed and a reproducible sparql run names in unreadSources each federation source it could not read, with " +
			"why: what such a source holds is not in the answer.",
	}, mcpsurface.Handler(c.Ask))

	// A verb added after the first three (ADR-009) is on the surface only where the configuration turns
	// it on; Identity checks it again on every call.
	if cfg, err := config.Load(ctx, "."); err == nil && cfg.Raw.Verbs.Identity {
		mcp.AddTool(server, &mcp.Tool{
			Name: "cockpit_identity",
			Description: "read only: who this checkout signs as, or a key of its keyring (field as; empty is " +
				"the server's --as, else the checkout's own identity): its name, the trust tier its keys are in, and " +
				"both keys (claims and fotons: key id, path, whether encrypted), each fact checked now against " +
				"this repo's trust tiers: the key is a signing key, the .pub beside it is its public half, a tier " +
				"holds it and the tier file names it after the identity. verified is true when every fact holds; a " +
				"fact that does not says why. Signs nothing, changes nothing.",
		}, mcpsurface.Handler(func(ctx context.Context, in cockpit.IdentityRequest) (*cockpit.IdentityResult, error) {
			if in.As == "" {
				in.As = o.as
			}
			return c.Identity(ctx, in)
		}))
	}

	if o.ui {
		mcp.AddTool(server, &mcp.Tool{
			Name: "cockpit_ui_list",
			Description: "read only: what the installed packages declare for a frontend, as `cockpit ui list --json` " +
				"prints it: each package's name, revision, whether this repository admits it, what fails its check, " +
				"and for an admitted one its ui entries, blocks, compositions, members, source, requires and " +
				"references. Changes nothing.",
		}, mcpsurface.Handler(func(ctx context.Context, _ struct{}) (*any, error) {
			cfg, err := config.Load(ctx, ".")
			if err != nil {
				return nil, err
			}
			l, err := uiListing(cfg)
			if err != nil {
				return nil, err
			}
			var v any = l
			return &v, nil
		}))
	}

	// The linked modules' tools, where the configuration has them on (SPEC §6.4). Outside a repository there
	// is no configuration to turn one on, so there are none.
	var modTools []vocabTool
	if cfg, err := config.Load(ctx, "."); err == nil {
		if modTools, err = moduleTools(cfg); err != nil {
			return nil, err
		}
	}

	var tools []vocabTool
	if o.vocabulary || o.runs {
		cfg, err := config.Load(ctx, ".")
		if err != nil {
			return nil, err
		}
		if o.vocabulary {
			if tools, err = vocabularyTools(cfg, c, o); err != nil {
				return nil, err
			}
		}
		if _, ok := workflowRunner(); o.runs && ok {
			runs, err := runTools(ctx, cfg)
			if err != nil {
				return nil, err
			}
			tools = append(tools, runs...)
		}
		declared, notes, err := declaredTools(cfg, c, o)
		if err != nil {
			return nil, err
		}
		// A package that declares its ray's tool is served by that declaration, not twice.
		for _, d := range declared {
			if d.ray != "" {
				tools = slices.DeleteFunc(tools, func(t vocabTool) bool { return t.tool.Name == toolName("run", d.ray) })
			}
		}
		for _, n := range notes {
			fmt.Fprintln(os.Stderr, "cockpit mcp:", n)
		}
		tools = append(tools, declared...)
	}
	tools = append(tools, modTools...)
	if err := oneToolPerName(tools); err != nil {
		return nil, err
	}
	addVocabulary(server, tools)
	return server, nil
}

func runInit(ctx context.Context) error {
	cwd, err := os.Getwd()
	if err != nil {
		return err
	}
	// Every backend is asked how it would bind this folder; one that recognises it (git: a working
	// tree) wins over the fallback that binds any folder to itself (local, ADR-004).
	prop, ok := backend.Propose(ctx, cwd)
	if !ok {
		return fmt.Errorf("no backend in this build can bind %s", cwd)
	}
	if prop.Refused != "" {
		return errors.New(prop.Refused)
	}
	root := prop.Root
	cfgPath := config.ConfigPath(root)
	if _, err := os.Stat(cfgPath); err == nil {
		return fmt.Errorf("%s already exists — remove it first if you want to regenerate", cfgPath)
	}
	var repo config.RepoRef
	if err := json.Unmarshal(prop.Block, &repo); err != nil {
		return err
	}
	raw := config.Raw{
		Repo:         repo,
		Verbs:        config.Verbs{Publish: true, Say: true, Ask: true},
		Claims:       config.Claims{AllowedTemplates: []string{"describes", "rationale", "reproduces", "working-on", "located-at", "runs-on"}},
		Trust:        config.Trust{Tiers: []string{"self"}},
		Reproduction: config.Reproduction{RequiredLevel: "L0"},
	}

	// A repository with branches writes a claim that names no scope into its branch's scope (ADR-031, ui-design
	// Q1): the rule is written here, so a new git repository has it without anyone knowing the switch.
	var branchNote string
	if be, ok := backend.Lookup(repo.Mode); ok {
		if _, ok := be.(backend.BranchNamer); ok {
			raw.Claims.DefaultScope = config.DefaultScopeBranch
			branchNote = "claims go to your branch's scope (claims.defaultScope \"branch\"; `cockpit config claims.defaultScope --unset` turns it off)"
		}
	}

	notes, err := scaffold(root, &raw)
	if err != nil {
		return err
	}
	if branchNote != "" {
		notes = append(notes, branchNote)
	}
	b, err := json.MarshalIndent(raw, "", "  ")
	if err != nil {
		return err
	}
	if err := os.WriteFile(cfgPath, b, 0o644); err != nil {
		return err
	}
	todo := "" // what is left is said in the notes below, and `doctor` lists it
	fmt.Printf("wrote %s (%s%s)\n", cfgPath, prop.Describe, todo)
	for _, n := range notes {
		fmt.Println("  " + n)
	}
	return nil
}

// ShowSnapshot is `show --json`: the union, the keys and the names a viewer fetches from a running
// show, as one JSON object.
type ShowSnapshot struct {
	Union json.RawMessage `json:"union"`
	Keys  json.RawMessage `json:"keys"`
	Names json.RawMessage `json:"names"`
	// Packages labels the admitted packages' build keys; they are not in Keys, the trusted ring.
	Packages map[string]show.PackageKey `json:"packages"`
}

func showJSON(ctx context.Context) error {
	cfg, err := config.Load(ctx, ".")
	if err != nil {
		return err
	}
	snap, err := showSnapshot(ctx, cfg)
	if err != nil {
		return err
	}
	return printJSON(snap)
}

// showSnapshot is what `show --json` prints, for the command line and the frontend protocol alike.
func showSnapshot(ctx context.Context, cfg *config.Config) (ShowSnapshot, error) {
	union, keys, names, err := show.Snapshot(ctx, cfg)
	if err != nil {
		return ShowSnapshot{}, err
	}
	pkgs, _, err := show.Packages(cfg)
	if err != nil {
		return ShowSnapshot{}, err
	}
	return ShowSnapshot{Union: union, Keys: keys, Names: names, Packages: pkgs}, nil
}

// runShow serves this repo's records to a kton-web viewer. It is an operator subcommand alongside
// init and doctor — NOT a fourth verb: the MCP surface is unchanged at three, and nothing here
// is reachable from it.
func runShow(ctx context.Context, args []string) error {
	// Loopback, not every interface. ":8377" would bind all of them while the URL printed below says
	// localhost — so a repo's whole graph, including a private one's, would be reachable from the
	// network to anyone who could reach the host, and nothing on screen would suggest it. Pass an
	// explicit host to widen it deliberately.
	addr := "127.0.0.1:8377" // the port kton-web's own serve.sh uses, for the WSL reason it documents
	webDir := os.Getenv("KTON_WEB")
	for i := 0; i < len(args); i++ {
		switch {
		case args[i] == "--json":
			// The snapshot a viewer fetches, on stdout instead of served (SPEC §12.3): for a shell
			// that reads everything through the command line (userinterface's graph@1).
			return showJSON(ctx)
		case args[i] == "--web" && i+1 < len(args):
			i++
			webDir = args[i]
		case strings.HasPrefix(args[i], "-"):
			return fmt.Errorf("usage: cockpit show [addr] [--web <kton-web checkout>] | cockpit show --json")
		default:
			addr = args[i]
		}
	}
	cwd, err := os.Getwd()
	if err != nil {
		return err
	}
	cfg, err := config.Load(ctx, cwd)
	if err != nil {
		return err
	}

	handler, err := show.New(cfg).Handler(webDir)
	if err != nil {
		return err
	}

	// Every address but the loopback is said, not only ":PORT" (kton-review on #239).
	if !httpguard.ListensOnLoopback(addr) {
		fmt.Printf("note: %s is not the loopback — this repo's records will be reachable from the\n", addr)
		fmt.Printf("      network by anyone who can reach this host at that address.\n\n")
	}
	base := "http://" + displayAddr(addr)
	fmt.Printf("cockpit show on %s/  (registry %s)\n", base, cfg.RepoRoot)
	fmt.Printf("  data     %s/data/union.json  keys.json  names.json\n", base)
	if webDir == "" {
		fmt.Printf("\nNo kton-web checkout given (--web or KTON_WEB), so only the data is served. Point any\n")
		fmt.Printf("viewer at it: <viewer>/?union=%s/data/union.json\n", base)
	} else {
		fmt.Printf("  graph    %s/viewers/graph/?union=/data/union.json\n", base)
	}
	fmt.Printf("\nkeys.json holds this repo's CONFIGURED trust tiers, so the viewer re-verifies against\n")
	fmt.Printf("exactly what cockpit_ask does — not every pubkey that happens to sit in the registry.\n")
	if httpguard.ListensOnLoopback(addr) {
		// Served on the loopback, the records are not for a web page that rebinds a name to it or
		// posts from another origin (kton-review on #236); bound to every interface, the note above
		// says what that opens.
		handler = httpguard.LoopbackOnly("cockpit show", handler)
	} else if !httpguard.Wildcard(addr) {
		// One address of this machine: only that address as Host, so a rebinding name is refused there
		// too; bound to every interface, the note above is all that applies.
		handler = httpguard.AddressOnly("cockpit show", addr, handler)
	}
	return http.ListenAndServe(addr, handler)
}

// displayAddr turns a listen address into something clickable: ":8377" is a valid thing to listen
// on but not to open.
func displayAddr(addr string) string {
	if strings.HasPrefix(addr, ":") {
		return "localhost" + addr
	}
	return addr
}

func runDoctor(ctx context.Context, args []string) error {
	asJSON := false
	for _, a := range args {
		if a != "--json" {
			return fmt.Errorf("doctor takes no argument but --json, not %q", a)
		}
		asJSON = true
	}
	cwd, err := os.Getwd()
	if err != nil {
		return err
	}
	cfg, err := config.Load(ctx, cwd)
	if err != nil {
		if r := doctorRefusedOf(err); r != nil {
			return printDoctorRefused(asJSON, r)
		}
		return err
	}
	if asJSON {
		return printDoctorJSON(ctx, cfg)
	}

	fmt.Printf("repo root:      %s\n", graphicOnly(cfg.RepoRoot))
	if cfg.Raw.Repo.IsLocal() {
		fmt.Printf("bound to:       %s (local mode — verified that this config is where it says it is)\n", graphicOnly(cfg.Raw.Repo.Root))
	} else {
		fmt.Printf("bound to:       %s (verified against origin remote)\n", graphicOnly(cfg.Raw.Repo.Bound()))
	}
	if st := cockpit.RepoStateOf(ctx, cfg); st.Head != "" {
		at := st.Branch
		if st.Detached {
			at = "detached HEAD"
		}
		fmt.Printf("checked out:    %s at %s\n", graphicOnly(at), graphicOnly(st.Head))
	}
	fmt.Printf("plankton_dir:   %s\n", checkMadePath(cfg.PlanktonDir))
	fmt.Printf("nekton_dir:     %s\n", checkMadePath(cfg.NektonDir))
	fmt.Printf("templates_dir:  %s\n", checkPath(cfg.TemplatesDir))
	fmt.Printf("plankton key:   %s\n", checkKeyPath(cfg.PlanktonKey))
	fmt.Printf("nekton key:     %s\n", checkKeyPath(cfg.NektonKey))
	fmt.Printf("allowed templates: %s\n", graphicOnly(fmt.Sprint(cfg.Raw.Claims.AllowedTemplates)))
	// Reported with the live chain rather than as the configured id: the id being well-formed says
	// nothing about the shape a claim would join. Nothing here stops writing — completeness is
	// judged when a seal is relied upon, not when a claim is made — but an operator should see a
	// branch or a gap before someone relies on it.
	if scopes := cfg.Raw.Claims.Scopes; len(scopes) > 0 {
		names := slices.Sorted(maps.Keys(scopes))
		run := binaries.New(cfg)
		for i, name := range names {
			label := "claim scopes:"
			if i > 0 {
				label = ""
			}
			id := scopes[name]
			head, err := run.Head(ctx, id)
			if err != nil {
				fmt.Printf("%-15s %-12s %s  [UNREADABLE: %s]\n", label, graphicOnly(name), graphicOnly(id), graphicOnly(err.Error()))
				continue
			}
			fmt.Printf("%-15s %-12s %s\n", label, graphicOnly(name), graphicOnly(id))
			fmt.Printf("                %-12s tip %s  (%d chained)\n", "", graphicOnly(head.Heads[0]), head.ChainLength)
			if head.Branched {
				fmt.Printf("                %-12s BRANCHED into %d heads: each seals only its own branch, and a\n"+
					"                %-12s claim carries one prev, so nothing rejoins them. `cockpit_ask`\n"+
					"                %-12s query \"scope\" reports which.\n", "", len(head.Heads), "", "")
			}
			if head.Unresolved > 0 {
				fmt.Printf("                %-12s %d claim(s) name it with a predecessor this registry does not\n"+
					"                %-12s hold. The view is partial, not broken: another source may have it.\n",
					"", head.Unresolved, "")
			}
		}
	} else {
		fmt.Printf("claim scopes:   none configured — every claim stands on its own\n")
	}
	fmt.Printf("trust tiers:    %s\n", graphicOnly(fmt.Sprint(cfg.Raw.Trust.Tiers)))

	// Last, and read out of this binary rather than off disk: the kernel is linked in, so which
	// build will run is not a question an operator can answer wrongly and not one a check can
	// catch late. What it reports is the module version Go recorded when this cockpit was built.
	fmt.Printf("kernel:         linked, not invoked — no plankton/nekton process is ever started\n")
	for _, mod := range linkedKernels() {
		where := mod.Version
		if mod.Replace != nil {
			// A `replace` is what is actually compiled in, so it is what gets reported. Saying
			// v0.0.0 while the bytes came from a directory on this machine would be the version of
			// this problem one level up.
			where = mod.Replace.Path
			if mod.Replace.Version != "" {
				where += " " + mod.Replace.Version
			}
			where = "replaced by " + where
		}
		fmt.Printf("                %-20s %s\n", graphicOnly(mod.Path), graphicOnly(where))
	}

	mode := cfg.Raw.Repo.ModeOrDefault()
	switch {
	case cfg.Raw.Repo.IsLocal():
		fmt.Printf("persist:        none (%s) — nothing is made durable or shared, and fotons carry no\n", mode)
		fmt.Printf("                locators (a locator needs a revision to pin)\n")
	case !cfg.Raw.CommitEnabled():
		fmt.Printf("persist:        OFF (%s) — records are signed and registered, files are not made durable,\n", mode)
		fmt.Printf("                and fotons carry no locators (no revision exists for one to pin)\n")
	case !cfg.Raw.ShareEnabled():
		fmt.Printf("persist:        commit on, share OFF (%s) — locators are built and correct, but do not\n", mode)
		fmt.Printf("                resolve until someone shares\n")
	default:
		fmt.Printf("persist:        commit + share (%s)\n", mode)
	}

	if cfg.Raw.Anchor.Enabled {
		where := "the public Sigstore Rekor log"
		if cfg.Raw.Anchor.RekorURL != "" {
			where = graphicOnly(cfg.Raw.Anchor.RekorURL) + " (key pinned)"
		}
		fmt.Printf("anchor:         every record is witnessed in %s\n", where)
		fmt.Printf("                the WHOLE envelope is submitted, so the command, every input/output path\n")
		fmt.Printf("                and hash, and the locators (which name %s) become public\n",
			graphicOnly(cfg.Raw.Repo.Bound()))
		fmt.Printf("                and stay public. File contents do not — only their hashes.\n")
	} else {
		fmt.Printf("anchor:         off — records are signed, but nothing independent attests WHEN they existed\n")
	}

	// Reported before anything is published, because the failure it names is otherwise silent: a
	// certificate for the wrong key, or one with no configured root to judge it against, produces
	// valid records that report CARRIED forever while the operator believes an identity was
	// established. See material.Preflight.
	if reports := material.Preflight(cfg); len(reports) > 0 {
		for i, m := range reports {
			label := "material:"
			if i > 0 {
				label = "         "
			}
			// The reason is printed beside the verdict, not buried in the detail line: for a
			// failure it is the actionable half. `not-bound` is a line in this config to fix,
			// `unreadable` is damaged or tampered bytes to investigate, `chain` is a certificate
			// to renew or a root to add. Those are three different afternoons.
			verdict := string(m.Verdict)
			if m.Reason != "" {
				verdict += " (" + string(m.Reason) + ")"
			}
			fmt.Printf("%-15s %s → %s\n", label, graphicOnly(m.Scheme), graphicOnly(verdict))
			if m.Detail != "" {
				fmt.Printf("                %s\n", graphicOnly(m.Detail))
			}
		}
	} else {
		fmt.Printf("material:       none configured — records carry the signature and nothing about whose key it is\n")
	}

	if cfg.Raw.Union.Publish {
		fmt.Printf("union:          published to %s on every record (viewable online without `cockpit show`)\n",
			graphicOnly(cfg.Raw.Union.DirOrDefault()))
	} else {
		fmt.Printf("union:          not published — the graph is reachable via `cockpit show` only\n")
	}

	if !cfg.Raw.Execution.Enabled() {
		fmt.Printf("execution:      not configured — cockpit_publish RECORDS the command, does not run it\n")
		if cfg.Raw.Environment.EnvRef != "" {
			fmt.Printf("                (environment.envRef is set, so the pinned environment is asserted, not observed)\n")
		}
		return printReadiness(ctx, cfg)
	}
	if cfg.Raw.Execution.NeedsNoImage() {
		fmt.Printf("execution:      %s, without an image (network allowed: %v)\n", graphicOnly(where(cfg.Raw.Execution)), cfg.Raw.Execution.Network)
		return printReadiness(ctx, cfg)
	}
	fmt.Printf("execution:      %s in %s\n", graphicOnly(cfg.Raw.Execution.EngineOrDefault()), graphicOnly(cfg.Raw.Execution.Image))
	ver, verr := container.Version(ctx, cfg)
	if verr != nil {
		_ = printReadiness(ctx, cfg) // still said: the steps are as true as before; the engine error wins
		return fmt.Errorf("execution is configured but the engine is unusable: %w", verr)
	}
	fmt.Printf("engine ver:     %s\n", ver)
	if cfg.Raw.Execution.Network {
		fmt.Printf("network:        ALLOWED — runs are not isolated, so their environment claim is weaker\n")
	} else {
		fmt.Printf("network:        isolated (--network none)\n")
	}
	return printReadiness(ctx, cfg)
}

func checkPath(p string) string {
	if pathState(p) != stateOK {
		return graphicOnly(p) + "  [MISSING]"
	}
	return graphicOnly(p) + "  [ok]"
}

// checkKeyPath is checkPath plus the one thing a private signing key has that an ordinary path does
// not: a file mode that is supposed to keep other users out.
//
// A mode is a request the platform may decline. On a Windows drive mounted into WSL — which is
// where this repository itself lives — a 0600 request lands as 0777, and every statement this
// project makes about a private key being unreadable by others is false there. kton's `keygen`
// warns at creation time, but that warning goes to stderr of a command the operator runs once and
// the cockpit does not run at all; a key copied in from elsewhere, or a repo moved onto such a
// mount afterwards, is never announced by anyone.
//
// So it is checked here, where "is this repository set up correctly" is the question, and it is
// checked every time rather than once.
// keyModeExposed answers the one question, separately from any filesystem, so it can be checked
// exhaustively: does this mode let anyone but the owner read the key? Group and other, read write
// or execute — a key a stranger can write is no better than one they can read.
func keyModeExposed(perm os.FileMode) bool { return perm&0o077 != 0 }

func checkKeyPath(p string) string {
	fi, err := os.Stat(p)
	if err != nil {
		return graphicOnly(p) + "  [MISSING]"
	}
	if perm := fi.Mode().Perm(); keyModeExposed(perm) {
		return fmt.Sprintf("%s  [READABLE BY OTHERS: mode %v]\n"+
			"                this is a PRIVATE signing key. Either the filesystem does not enforce\n"+
			"                modes (a Windows drive mounted into WSL, FAT/exFAT, some network mounts)\n"+
			"                or the mode was widened. Anyone who can read it can sign as this repo.", graphicOnly(p), perm)
	}
	return graphicOnly(p) + "  [ok]  (" + keyForm(p) + ")"
}

// linkedKernels reports the kton modules compiled into this binary, in the order they are listed
// above. Go records a dependency's version in the build info, so "which kernel is this" has an
// answer that does not depend on anyone keeping a file in `bin/` in step with a checkout — the
// failure this replaced. A binary built with `go build` from a module has these; one built in a
// way that strips build info has none, and then the list is simply empty rather than wrong.
func linkedKernels() []*debug.Module {
	info, ok := debug.ReadBuildInfo()
	if !ok {
		return nil
	}
	var out []*debug.Module
	for _, dep := range info.Deps {
		if strings.HasPrefix(dep.Path, "kton.dev/") {
			out = append(out, dep)
		}
	}
	return out
}

// --- the three verbs, at a command line ---
//
// The same three cockpit methods the MCP server registers above, reached a second way. That is the
// whole of it: no CLI-only path through publish, no flag that loosens a guard, no answer a session
// would not also get. `TestVerbs_TheGuardsApplyAtTheCommandLineToo` holds the guards to that.
//
// They exist because this is a command-line tool and its three verbs could not be typed. The
// examples stood in for them with an MCP client written in Python, so every example demonstrated
// its own harness — "to publish a result, run run.sh" — which teaches nobody anything and hid the
// gap for as long as it was the only way anyone drove the binary.
//
// Reaching them from a shell grants nothing that was withheld: whoever can type this already has
// the registry, the keys and the config on their filesystem. What the tool surface withholds from a
// SESSION it still withholds, because the ceiling is the configuration, not the transport.

// callVerb decodes one verb's arguments, runs the handler, and prints what came back.
//
// Unknown fields are refused rather than ignored. Over MCP the schema catches a misspelled
// argument; at a shell nothing would, and `{"output":["x"]}` for `outputs` would publish a record
// naming no outputs at all — signed, valid, and wrong, which is the failure this repository exists
// to prevent one level down.
func callVerb[In, Out any](ctx context.Context, raw, field string,
	fn func(context.Context, In) (*Out, error)) error {
	var in In
	dec := json.NewDecoder(strings.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&in); err != nil {
		return fmt.Errorf("the argument is not valid JSON for this verb: %w", err)
	}
	out, err := fn(ctx, in)
	exitIfRefused(err)
	if err != nil {
		return err
	}
	return printResult(out, field)
}

// exitIfRefused ends the process with exit 2 when err is the cockpit declining. A refusal is not a
// crash: it is the cockpit saying no, with a reason, and it leaves by a different exit code so a
// script can tell "you may not" from "something broke".
func exitIfRefused(err error) {
	var r *cockpit.Refusal
	if !errors.As(err, &r) {
		r = cockpit.LockedRefusal(err) // a locked key surfaced by a command that returns the bare error
	}
	if r == nil && err != nil {
		// A checkout on another branch than repo.branch, met by a command that loads the configuration
		// itself: the same refusal, with its code and branches, as the verbs give (SPEC §5.2).
		if b := cockpit.BranchRefusal(err, strings.TrimPrefix(err.Error(), "cockpit: ")); b != nil {
			r = b
		}
	}
	if r != nil {
		if jsonMode {
			printFailure(r)
		}
		fmt.Fprintln(os.Stderr, graphicLines(r.Reason))
		os.Exit(2)
	}
}

// printResult prints the whole answer, or one field of it. `--field` exists because the answers are
// objects and a shell wants one value out of them; without it every caller grows its own JSON
// parser, which is how an id comes to be read off a line of prose by position.
func printResult(out any, field string) error {
	b, err := json.MarshalIndent(out, "", "  ")
	if err != nil {
		return err
	}
	if field == "" {
		fmt.Println(string(b))
		return nil
	}
	var m map[string]json.RawMessage
	if err := json.Unmarshal(b, &m); err != nil {
		return err
	}
	v, ok := m[field]
	if !ok {
		// Said rather than printed as empty: a field that is not there and a field that is there
		// and empty are different answers, and a script that cannot tell them apart will read the
		// first as the second.
		return fmt.Errorf("this answer has no field %q; it has %s", field, strings.Join(slices.Sorted(maps.Keys(m)), ", "))
	}
	var s string
	if err := json.Unmarshal(v, &s); err == nil {
		fmt.Println(s)
		return nil
	}
	// Compacted, not re-printed from the indented form: a shell consumer wants one line, and the
	// inner indentation of a nested value carries the outer document's margins with it.
	var buf bytes.Buffer
	if err := json.Compact(&buf, v); err != nil {
		return err
	}
	fmt.Println(buf.String())
	return nil
}

// verbArgs splits `<json> [--field NAME]` into its two parts.
func verbArgs(verb string, args []string) (raw, field string, err error) {
	var rest []string
	for i := 0; i < len(args); i++ {
		if args[i] == "--field" {
			if i+1 >= len(args) {
				return "", "", fmt.Errorf("--field needs the name of a field")
			}
			field = args[i+1]
			i++
			continue
		}
		rest = append(rest, args[i])
	}
	if len(rest) != 1 {
		return "", "", fmt.Errorf("usage: cockpit %s '<json arguments>' [--field NAME]", verb)
	}
	return rest[0], field, nil
}

func runVerb(ctx context.Context, verb string, args []string) error {
	// A JSON argument is the form scripts and the MCP surface share, unchanged. Anything else is
	// the same verb typed at a shell (shellask.go, shellsay.go, shellpublish.go).
	if len(args) == 0 || !strings.HasPrefix(strings.TrimSpace(args[0]), "{") {
		switch verb {
		case "publish":
			return shellPublish(ctx, args)
		case "say":
			return shellSay(ctx, args)
		case "ask":
			return shellAsk(ctx, args)
		}
	}
	raw, field, err := verbArgs(verb, args)
	if err != nil {
		return err
	}
	c := cockpit.New(cockpit.Start{})
	switch verb {
	case "publish":
		return callVerb(ctx, raw, field, c.Publish)
	case "say":
		return callVerb(ctx, raw, field, func(ctx context.Context, in cockpit.SayRequest) (*cockpit.SayResult, error) {
			out, err := c.Say(ctx, in)
			if err == nil {
				warnSeeded(*out) // the JSON says chain.seeded; a person running the script reads stderr
			}
			return out, err
		})
	case "ask":
		return callVerb(ctx, raw, field, func(ctx context.Context, in cockpit.AskRequest) (*cockpit.AskResult, error) {
			out, err := c.Ask(ctx, in)
			if err == nil {
				// The JSON names them in unreadSources; a person running the script reads stderr.
				for _, s := range out.UnreadSources {
					fmt.Fprintln(os.Stderr, graphicOnly(cockpit.UnreadLine(s)))
				}
			}
			return out, err
		})
	}
	return fmt.Errorf("no verb %q", verb)
}

// Version is this cockpit's own version, set at build time with
// `-ldflags "-X github.com/kton-protocol/kton-cockpit/cockpit/cli.Version=v0.2.0"`. A binary built without it says so rather than claiming a
// number nobody stamped: "which build is this" is a question a release has to be able to answer,
// and an invented answer is worse than none.
var Version = "(devel)"

// BuildPreset and BuildModules are what a generated main holds (ADR-033): the preset's name ("custom" when a
// build changed it) and its units' names, comma-separated and sorted. The generated main sets both before Main;
// a hand-written main (an embedder) sets neither, and version says neither. BuildRevision is the checkout's
// commit a build outside it was generated from (`cockpit build --from`, -ldflags), "+dirty" when modified,
// where Go stamps no vcs revision.
var BuildPreset, BuildModules, BuildRevision string

// runVersion reports this binary and the kernel inside it.
//
// Both, always, and on one screen: the cockpit's own version says nothing about which kton wrote a
// store, and which kton wrote a store is what decides whether that store reads as populated or as
// empty-with-exit-0. An operator comparing two machines needs the pair.
func runVersion(args []string) error {
	v := versionInfo()
	if hasFlag(args, "--json") {
		return printJSON(v)
	}
	fmt.Printf("cockpit %s\n", v.Cockpit)
	if v.Revision != "" {
		dirty := ""
		if v.Modified {
			dirty = " (uncommitted changes)"
		}
		fmt.Printf("  built from %s%s\n", v.Revision, dirty)
	} else if v.Module != "" {
		fmt.Printf("  module %s\n", v.Module)
	}
	if v.Go != "" {
		fmt.Printf("  %s\n", v.Go)
	}
	for _, k := range v.Kernels {
		where := k.Version
		if k.Replace != "" {
			where = "replaced by " + k.Replace
		}
		fmt.Printf("  %-20s %s\n", k.Path, where)
	}
	if v.Preset != "" {
		fmt.Printf("  preset %s: %s\n", v.Preset, strings.Join(v.Modules, " "))
	}
	fmt.Printf("  features: %s\n", strings.Join(v.Features, " "))
	return nil
}

// Build is what `version --json` prints: this cockpit and the kernels linked into it.
type Build struct {
	Cockpit  string        `json:"cockpit"`
	Revision string        `json:"revision,omitempty"`
	Modified bool          `json:"modified,omitempty"`
	Module   string        `json:"module,omitempty"`
	Go       string        `json:"go,omitempty"`
	Kernels  []KernelBuild `json:"kernels"`
	// Features are what this cockpit can do, as stable words: the core's (cockpit.Features), then the
	// linked modules' (module.Features, by module name, each module's as declared). A frontend checks a
	// feature, not the release number, which a build from main does not have.
	Features []string `json:"features"`
	// Preset is the preset a generated main was built from, "custom" when the build changed it; Modules are the
	// units it was generated from, sorted (ADR-033 section 6). Both are absent for a hand-written main.
	Preset  string   `json:"preset,omitempty"`
	Modules []string `json:"modules,omitempty"`
}

// KernelBuild is one linked kernel module: its version, or what replaced it.
type KernelBuild struct {
	Path    string `json:"path"`
	Version string `json:"version,omitempty"`
	Replace string `json:"replace,omitempty"`
}

func versionInfo() Build {
	v := Build{Cockpit: Version, Kernels: []KernelBuild{}, Features: append(cockpit.Features(), module.Features()...)}
	if info, ok := debug.ReadBuildInfo(); ok {
		v.Revision = buildSetting(info, "vcs.revision")
		v.Modified = v.Revision != "" && buildSetting(info, "vcs.modified") == "true"
		if m := info.Main.Version; v.Revision == "" && m != "" && m != "(devel)" {
			// `go install …@main` stamps no vcs settings; its module version is a pseudo-version,
			// which ends in the commit.
			v.Module = m
		}
		v.Go = info.GoVersion
	}
	if v.Revision == "" && BuildRevision != "" { // generated outside the checkout: no vcs stamp of its own
		v.Revision = strings.TrimSuffix(BuildRevision, "+dirty")
		v.Modified = strings.HasSuffix(BuildRevision, "+dirty")
	}
	if BuildPreset != "" {
		v.Preset = BuildPreset
		v.Modules = strings.Split(BuildModules, ",")
		slices.Sort(v.Modules)
	}
	for _, mod := range linkedKernels() {
		k := KernelBuild{Path: mod.Path, Version: mod.Version}
		if mod.Replace != nil {
			k.Replace = strings.TrimSpace(mod.Replace.Path + " " + mod.Replace.Version)
		}
		v.Kernels = append(v.Kernels, k)
	}
	return v
}

// hasFlag reports whether flag is among args before any "--".
func hasFlag(args []string, flag string) bool {
	for _, a := range args {
		if a == "--" {
			return false
		}
		if a == flag {
			return true
		}
	}
	return false
}

func buildSetting(info *debug.BuildInfo, key string) string {
	for _, s := range info.Settings {
		if s.Key == key {
			return s.Value
		}
	}
	return ""
}
