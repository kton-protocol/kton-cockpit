// Package recordermod is the recorder's check-out module: `cockpit recorder <command>` (ADR-011, section 5,
// built like cockpit/sessionmod). It brings another person's published step into this checkout, says
// where every file here came from, and puts a checked-out step back. It reaches the core only through its
// Go API (Ask, Foton, FetchFoton, Status, Persist) and never signs anything: the commit a check-out makes
// carries files, not claims.
package recordermod

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/kton-protocol/kton-cockpit/cockpit"
	"github.com/kton-protocol/kton-cockpit/cockpit/module"
)

var commands []module.Command

func commandList() []module.Command {
	return []module.Command{
		{Name: "help", Usage: ": these lines", Run: cmdHelp},
		{Name: "story", Usage: "<file> [--json]: the steps that made or read this file, what each is based on, its description and rationale, and per input the version used and the version here", Run: cmdStory},
		{Name: "checkout", Usage: "<foton>… [--inputs-only] [--keep P]… [--take P]… [--dry-run] [--json] [--as-version-of <my foton>] | --list [--json] | --remove <foton>…: bring steps with the steps they rest on (several in one act, one commit each; --dry-run: whose each file becomes, writes nothing; --as-version-of: record the brought step as a version of mine), list what came from where, or put steps back", Run: cmdCheckout},
		{Name: "set", Usage: "add <name> <foton>… [--with-story] | checkout <name> [--keep P]… [--take P]… [--dry-run] [--json] | list [--json]: working sets, named lists of steps; checking one out says clashes between its steps first and puts back the set checked out before", Run: cmdSet},
		{Name: "base-on", Usage: "<foton> [--keep P]… [--take P]…: bring what a step read and the steps it rests on, not what it wrote, to change and rerun it; the rerun is based on it (like a child step in improve); checkout --remove puts it back", Run: cmdBaseOn},
		{Name: "restore", Usage: "<foton|file> [--json] [--keep P]… [--take P]…: put back what a step read, each input missing or different here as the step read it (--json: what it would bring, writes nothing)", Run: cmdRestore},
		{Name: "reproduce", Usage: "<foton> [--into DIR] [--sign] [--json] | --unpublished -project P -path F [-sha H]: rerun the step and every step it rests on, bottom up, in a folder of its own (never here), and say per step same, differs, could-not-run (the tool) or skipped; --sign reruns each step that ran as a run folder where cockpit run runs and signs a reproduces claim for what gives the same bytes there, and a differs claim for what gives other bytes where the project admits steps@1's differs (record on adds it); --unpublished makes one version of a file a recording never published again in containers, from ktonwatch's plan and the recorder's CAS, and writes kton-repro.json beside it", Run: cmdReproduce},
		{Name: "open", Usage: "<path>@<foton>: the file as that step recorded it, fetched and checked, read-only outside the checkout; prints its absolute path", Run: cmdOpen},
		{Name: "record", Usage: "on|off [--json]: on turns the recorder on in this project: admit it in claims.allowedModules, so publish signs what results are based on; says what it changed. off stops recording this folder (changes no shared file)", Run: cmdRecord},
		{Name: "check-in", Usage: "<file> [--json] [--describe '<script>=<text>']… [--rationale '<script>=<text>']… [--hash-only FILE]… [--confirm-drafts]: keep a result with its story: publish the unpublished steps that made it, one each, with their words; --hash-only names a file they read that is not stored, only its hash is recorded (a file git ignores is kept out without it); words naming a checked-in step without them are said about it (--json: the new steps, the checked-in ones it rests on, the words for them, the files not part of it; writes nothing)", Run: cmdCheckIn},
		{Name: "doctor", Usage: "[--probe] [--json]: how work can be recorded here, layer by layer (L1 process, L2 language hooks, L3 file analysis, L4 by hand); L1 is proved by a small program run under the shim, R and Python with --probe; changes none of your files", Run: cmdDoctor},
		{Name: "install", Usage: "[--shim FILE] [--prefix DIR] [--profile] [--json]: put the recording layer in place from this program alone (Linux): the shim (a release asset, or built here with cc), the R and Python hooks, ktonwatch as this program's verb; --profile: one line in the shell's rc file that evaluates recorder env; then prove L1 with a probe; says per file what it did", Run: cmdInstall},
		{Name: "env", Usage: "[--prefix DIR]: the export lines that record the programs a shell starts (the rc line install --profile writes evaluates them; twice changes nothing more)", Run: cmdEnv},
		{Name: "exec", Usage: "[--prefix DIR] -- <cmd> [args]: start one program, no shell, recorded (the environment recorder env prints)", Run: cmdExec},
		{Name: "r", Usage: "[--prefix DIR] [-- args]: start R ($KTON_R, radian say, else R) recorded, with the arguments; keeps a variable the caller set", Run: cmdR},
		{Name: "note", Usage: "<foton> '<text>' [--edit] [--json] | <file|step> --draft --description '<text>' [--rationale '<text>'] [--json]: add a signed note on a published step; --edit replaces your own newest note until someone else has reviewed the step, then a note is only added (the earlier stays); --draft is an assistant's draft of a step's words, unsigned until the person checks it in", Run: cmdNote},
		{Name: "review", Usage: "--hand-over <foton> [--to <user>]… [--comment T] | --approve <foton> [--comment T] | --refuse <foton> --comment T: the backend's own review of a step (improve); on git, refused with the git way (a review into main)", Run: cmdReview},
		{Name: "compare", Usage: "<path> <foton> [--json]: the file here against the version that step recorded", Run: cmdCompare},
		{Name: "select", Usage: "<foton> [--keep-as-is | --with-matching | --rerun]: bring back exactly that version of a step, its inputs and outputs and nothing else (one commit); stops first when a later step here read a file it changes", Run: cmdSelect},
		{Name: "status", Usage: "[--json]: the steps here whose inputs are not here as they read them (changed, missing, or kept as is after a select), each missing file with the step that made it and the restore command; changes nothing", Run: cmdStatus},
	}
}

// Features are the recorder's feature words: story, reproduce (with --sign, and --unpublished), record on, base-on, note (signed),
// install (the recording layer from the binary alone), check-in (--json says which steps of a result are checked in),
// env and exec (a shell or one program recorded), r (R recorded; it replaced kton-R).
var Features = []string{"recorder.story", "recorder.reproduce", "recorder.reproduce.sign", "recorder.reproduce.unpublished", "recorder.record", "recorder.baseon", "recorder.note", "recorder.install", "recorder.checkin", "recorder.env", "recorder.r"}

func init() {
	commands = commandList()
	for i := range commands {
		run := commands[i].Run
		commands[i].Run = func(ctx context.Context, args []string) error { return wholeRefusal(run(ctx, args)) }
	}
	module.Register(module.Module{
		Name:     "recorder",
		OneShot:  true, // every command ends; only reproduce --sign signs (a reproduces claim, through the core)
		Commands: commands,
		Corpus:   corpusHook, // what a publish is based on, in git (K3, ADR-032)
		// what a frontend checks in version --json before it calls these verbs (the kton-recorder extension)
		Features: Features,
	})
}

// wholeRefusal puts what the recorder said around a refusal into the refusal: which step it was, what is written all the
// same, what to do. The command line prints a refusal's reason only, so the words around one were lost. It stays the
// refusal it was (its code, exit 2).
func wholeRefusal(err error) error {
	var r *cockpit.Refusal
	if !errors.As(err, &r) || err.Error() == r.Reason {
		return err
	}
	c := *r
	c.Reason = err.Error()
	return &c
}

// The command line only parses, calls the cockpit's Go API and prints.

func cmdHelp(context.Context, []string) error {
	fmt.Println("cockpit recorder <command>: bring other people's steps into this checkout and say where files came from")
	for _, c := range commands {
		fmt.Printf("  %-9s %s\n", c.Name, strings.TrimPrefix(c.Usage, ": "))
	}
	return nil
}

type opts struct {
	json, list, inputsOnly, sign, probe bool
	keep, take, remove                  []string
	into                                string
	dryRun, withStory                   bool   // checkout, set checkout: say, write nothing; set add: with the steps it rests on
	asVersionOf                         string // checkout: record the brought step as a version of this one (checkoutmany.go)
	// select: what to do with a later step whose inputs the select changes
	keepAsIs, withMatching, rerun bool
}

type many struct{ to *[]string }

func (m many) String() string     { return "" }
func (m many) Set(v string) error { *m.to = append(*m.to, v); return nil }

// parse splits flags from positional arguments wherever they stand.
func parse(name string, args []string) (*opts, []string, error) {
	o := &opts{}
	fs := flag.NewFlagSet("recorder "+name, flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	fs.BoolVar(&o.json, "json", false, "")
	fs.BoolVar(&o.list, "list", false, "")
	fs.BoolVar(&o.inputsOnly, "inputs-only", false, "")
	fs.BoolVar(&o.sign, "sign", false, "")
	fs.BoolVar(&o.probe, "probe", false, "")
	fs.StringVar(&o.into, "into", "", "")
	fs.BoolVar(&o.dryRun, "dry-run", false, "")
	fs.BoolVar(&o.withStory, "with-story", false, "")
	fs.StringVar(&o.asVersionOf, "as-version-of", "", "")
	fs.Var(many{&o.keep}, "keep", "")
	fs.Var(many{&o.take}, "take", "")
	fs.Var(many{&o.remove}, "remove", "")
	fs.BoolVar(&o.keepAsIs, "keep-as-is", false, "")
	fs.BoolVar(&o.withMatching, "with-matching", false, "")
	fs.BoolVar(&o.rerun, "rerun", false, "")
	var pos []string
	for len(args) > 0 {
		if err := fs.Parse(args); err != nil {
			return nil, nil, fmt.Errorf("recorder %s: %w", name, err)
		}
		args = fs.Args()
		if len(args) > 0 {
			pos = append(pos, args[0])
			args = args[1:]
		}
	}
	if err := refuseIgnored(name, o, pos, fs); err != nil {
		return nil, nil, err
	}
	return o, pos, nil
}

// honoured are the flags each command acts on, by command and, where its flags differ, by what it is asked to do.
// parse knows every flag of every command, so without this a command took --dry-run and wrote anyway.
var honoured = map[string][]string{
	"story":              {"json"},
	"checkout":           {"inputs-only", "keep", "take", "as-version-of", "json"}, // json: refused there, naming --dry-run
	"checkout --dry-run": {"inputs-only", "keep", "take", "as-version-of", "json", "dry-run"},
	"checkout --list":    {"list", "json"},
	"checkout --remove":  {"remove"},
	"set":                {},
	"set add":            {"with-story"},
	"set checkout":       {"keep", "take", "dry-run", "json"},
	"set list":           {"json"},
	"base-on":            {"keep", "take"},
	"restore":            {"keep", "take", "json"},
	"reproduce":          {"into", "sign", "json"},
	"open":               {},
	"record":             {"json"},
	"doctor":             {"probe", "json"},
	"compare":            {"json"},
	"select":             {"keep-as-is", "with-matching", "rerun"},
	"status":             {"json"},
}

// refuseIgnored refuses a flag the command would not act on, before it does anything: a flag is honoured or
// refused, never ignored (a --dry-run that is ignored writes).
func refuseIgnored(name string, o *opts, pos []string, fs *flag.FlagSet) error {
	as := name
	switch {
	case name == "checkout" && o.list:
		as = "checkout --list"
	case name == "checkout" && len(o.remove) > 0:
		as = "checkout --remove"
	case name == "checkout" && o.dryRun:
		as = "checkout --dry-run"
	case name == "set" && len(pos) > 0:
		if _, ok := honoured["set "+pos[0]]; ok {
			as = "set " + pos[0]
		}
	}
	var ignored []string
	fs.Visit(func(f *flag.Flag) {
		if !contains(honoured[as], f.Name) {
			ignored = append(ignored, "--"+f.Name)
		}
	})
	if len(ignored) == 0 {
		return nil
	}
	return fmt.Errorf("recorder %s has no %s; nothing was done", as, strings.Join(ignored, ", "))
}

func open(ctx context.Context) (*cockpit.Cockpit, error) {
	dir, err := os.Getwd()
	if err != nil {
		return nil, err
	}
	c, err := cockpit.Open(ctx, cockpit.Start{Dir: dir})
	if err != nil {
		return nil, err
	}
	loadPublished(ctx, c)
	return c, nil
}

// printJSON prints an answer, with the ids a person sees (publishedids.go).
func printJSON(v any) error {
	var b bytes.Buffer
	e := json.NewEncoder(&b)
	e.SetIndent("", "  ")
	if err := e.Encode(v); err != nil {
		return err
	}
	out, err := shownJSON(b.Bytes())
	if err != nil {
		return err
	}
	_, err = os.Stdout.Write(out)
	return err
}

var errUsage = errors.New("usage")

func usage(name string) error {
	for _, c := range commands {
		if c.Name == name {
			return fmt.Errorf("recorder %s: usage: cockpit recorder %s %s", name, name, strings.SplitN(c.Usage, ":", 2)[0])
		}
	}
	return errUsage
}
