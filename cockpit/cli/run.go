package cli

// run.go is the run folder: the unit of experimenting.
//
// A run is a directory holding what you started from, what you changed, and what came out. The
// point of making it a first-class thing is that it removes two chores that were never the user's
// to do. You do not name the outputs, because when the cockpit executes the command it is the only
// party that can see what the run produced. And you do not copy the inputs in or clear the last
// attempt out, because that is bookkeeping, and bookkeeping done by hand is bookkeeping done wrong
// on the twentieth run.
//
//	cockpit run new <slug> --from <dir>   a run folder, inputs copied in, out/ empty
//	cockpit run <slug>                    execute it in the pinned image, record what came out
//	cockpit run list                      the run folders, and which of them are recorded
//	cockpit run --dir DIR --in [NAME=]FILE... -- COMMAND...
//	                                      one step: inputs copied into DIR, COMMAND run there in the
//	                                      pinned image, whatever it wrote in DIR recorded as outputs

import (
	"context"
	"fmt"
	"io"
	"maps"
	"os"
	"path"
	"path/filepath"
	"slices"
	"sort"
	"strings"

	"github.com/kton-protocol/kton-cockpit/cockpit"
	"github.com/kton-protocol/kton-cockpit/internal/cliargs"
	"github.com/kton-protocol/kton-cockpit/internal/config"
	"kton.dev/plankton/core"
)

// runsRel is where run folders live, relative to the repo root: runs.dir, by default work/ (ADR-016
// section 4).
func runsRel(cfg *config.Config) string {
	if cfg.Raw.Runs.Dir != "" {
		return path.Clean(filepath.ToSlash(cfg.Raw.Runs.Dir))
	}
	return config.DefaultRunsDir
}

// entrypoints maps the file a run folder is expected to contain to how it is invoked. A convention
// rather than a declaration: a run folder with one obvious script in it should not also need a file
// saying which script it is.
var entrypoints = []struct {
	name string
	cmd  func(path string) string
}{
	{"analysis.R", func(p string) string { return "Rscript " + p }},
	{"analysis.py", func(p string) string { return "python3 " + p }},
	{"analysis.sh", func(p string) string { return "sh " + p }},
	{"run.R", func(p string) string { return "Rscript " + p }},
	{"run.py", func(p string) string { return "python3 " + p }},
	{"run.sh", func(p string) string { return "sh " + p }},
}

func runRun(ctx context.Context, args []string) error {
	if len(args) == 0 {
		return fmt.Errorf("usage:\n  cockpit run --dir DIR --in [NAME=]FILE... [--condition KIND[=REF]]... -- COMMAND...\n" +
			"  cockpit run new <slug> --from <dir>\n  cockpit run <slug> [--condition KIND[=REF]]...\n  cockpit run list\n" +
			"  --condition: the result depended on state the record cannot pin (e.g. host=vm-1); repeatable")
	}
	if strings.HasPrefix(args[0], "--") {
		return runStep(ctx, args)
	}
	switch args[0] {
	case "new":
		return runNew(ctx, args[1:])
	case "list":
		return runStatus(ctx, hasFlag(args[1:], "--json"))
	default:
		conditions, err := conditionFlags(args[1:])
		if err != nil {
			return err
		}
		return runExecute(ctx, args[0], conditions)
	}
}

// conditionFlags reads `--condition KIND[=REF]`, repeated, and nothing else.
func conditionFlags(args []string) ([]core.Condition, error) {
	var out []core.Condition
	for i := 0; i < len(args); i++ {
		if args[i] != "--condition" {
			return nil, fmt.Errorf("unexpected %q — cockpit run <slug> takes only --condition KIND[=REF]", args[i])
		}
		if i+1 >= len(args) {
			return nil, fmt.Errorf("--condition needs KIND or KIND=REF")
		}
		c, err := cockpit.ParseCondition(args[i+1])
		if err != nil {
			return nil, err
		}
		out = append(out, c)
		i++
	}
	return out, nil
}

func runNew(ctx context.Context, args []string) error {
	var slug, from, script string
	var ins []string
	for i := 0; i < len(args); i++ {
		switch args[i] {
		case "--in", "--script":
			if i+1 >= len(args) {
				return fmt.Errorf("%s needs a value", args[i])
			}
			if args[i] == "--in" {
				ins = append(ins, args[i+1])
			} else {
				script = args[i+1]
			}
			i++
		case "--from":
			if i+1 >= len(args) {
				return fmt.Errorf("--from needs a directory")
			}
			from = args[i+1]
			i++
		default:
			if slug != "" {
				return fmt.Errorf("unexpected argument %q", args[i])
			}
			slug = args[i]
		}
	}
	if slug != "" && from == "" && len(ins) > 0 {
		return runNewBlank(ctx, slug, ins, script)
	}
	if slug != "" && strings.HasPrefix(from, "sha256:") {
		return runNewFromFoton(ctx, slug, from)
	}
	if slug == "" || from == "" {
		return fmt.Errorf("usage: cockpit run new <slug> --from <dir>\n" +
			"       cockpit run new <slug> --in FILE... [--script run.py|run.R|run.sh]\n" +
			"       cockpit run new <slug> --from sha256:<foton>   (a record's inputs, fetched and checked)\n" +
			"  <dir> is an example, or another run folder — yours or a teammate's")
	}
	cfg, err := config.Load(ctx, ".")
	if err != nil {
		return err
	}
	src := filepath.Join(cfg.RepoRoot, filepath.FromSlash(from))
	if filepath.IsAbs(from) {
		src = from // a starting point need not live in this repository
	}
	if fi, serr := os.Stat(src); serr != nil || !fi.IsDir() {
		return fmt.Errorf("%s is not a directory", from)
	}
	dst := filepath.Join(cfg.RepoRoot, runsRel(cfg), slug)
	if _, serr := os.Stat(dst); serr == nil {
		return fmt.Errorf("%s/%s already exists", runsRel(cfg), slug)
	}
	// dst did not exist a moment ago, so a refusal below takes all of it back: a half-made run
	// folder would otherwise be taken for a run by `cockpit run <slug>` and `run list`.
	made := false
	defer func() {
		if !made {
			os.RemoveAll(dst)
		}
	}()

	// What travels: the inputs and the script. What does not: the previous run's outputs, and its
	// record of having been published. Cloning somebody's run means starting where they started,
	// not arriving where they arrived.
	if err := os.MkdirAll(filepath.Join(dst, "out"), 0o755); err != nil {
		return err
	}
	copied := 0
	if _, serr := os.Stat(filepath.Join(src, "inputs")); serr == nil {
		n, cerr := copyTree(filepath.Join(src, "inputs"), filepath.Join(dst, "inputs"))
		if cerr != nil {
			return cerr
		}
		copied = n
	} else {
		// An example directory keeps its inputs beside the script rather than in inputs/.
		n, cerr := copyDeclaredInputs(cfg.RepoRoot, src, filepath.Join(dst, "inputs"))
		if cerr != nil {
			return cerr
		}
		copied = n
	}
	if copied == 0 {
		return fmt.Errorf("%s has no inputs to clone — expected %s/inputs/, or '# INPUT: <path>' lines in its TASK.md", from, from)
	}

	entry := ""
	for _, e := range entrypoints {
		if _, serr := os.Stat(filepath.Join(src, e.name)); serr == nil {
			b, rerr := os.ReadFile(filepath.Join(src, e.name))
			if rerr != nil {
				return rerr
			}
			if werr := os.WriteFile(filepath.Join(dst, e.name), b, 0o644); werr != nil {
				return werr
			}
			entry = e.name
			break
		}
	}
	if entry == "" {
		return fmt.Errorf("%s has no script this understands — expected one of: %s", from, entrypointNames())
	}

	note := fmt.Sprintf("# %s\n\nFrom: %s\n\n## What I am trying\n\n\n", slug, from)
	if werr := os.WriteFile(filepath.Join(dst, "RUN.md"), []byte(note), 0o644); werr != nil {
		return werr
	}

	made = true
	fmt.Printf("%s/%s\n", runsRel(cfg), slug)
	fmt.Printf("  inputs/     %d file(s), copied from %s\n", copied, from)
	fmt.Printf("  %-11s yours to change\n", entry)
	fmt.Printf("  out/        empty; whatever the run writes here is the record's output\n\n")
	fmt.Printf("  edit it, then:  cockpit run %s\n", slug)
	return nil
}

// where is what a run runs in, as the configuration says it before it runs: the image, or the
// executor that runs without one (ADR-028), which names where it ran once it has.
func where(ex config.Execution) string {
	if ex.NeedsNoImage() {
		return "executor " + ex.Executor
	}
	return ex.Image
}

func runExecute(ctx context.Context, slug string, conditions []core.Condition) error {
	cfg, err := config.Load(ctx, ".")
	if err != nil {
		return err
	}
	rel := runsRel(cfg) + "/" + slug
	dir := filepath.Join(cfg.RepoRoot, filepath.FromSlash(rel))
	if fi, serr := os.Stat(dir); serr != nil || !fi.IsDir() {
		return fmt.Errorf("no %s — make one with: cockpit run new %s --from <dir>", rel, slug)
	}
	// Said before anything starts: only a run the cockpit executes shows what it wrote.
	if !cfg.Raw.Execution.Enabled() {
		return fmt.Errorf("a run executes in a pinned image, and none is configured — pin one with: cockpit pin <image>")
	}

	entry, cmdOf := "", func(string) string { return "" }
	for _, e := range entrypoints {
		if _, serr := os.Stat(filepath.Join(dir, e.name)); serr == nil {
			entry, cmdOf = e.name, e.cmd
			break
		}
	}
	if entry == "" {
		return fmt.Errorf("%s has no script this understands — expected one of: %s", rel, entrypointNames())
	}

	inputs, err := filesUnderDir(cfg.RepoRoot, rel+"/inputs")
	if err != nil {
		return err
	}
	if len(inputs) == 0 {
		return fmt.Errorf("%s/inputs is empty — a run with no inputs records a result from nothing", rel)
	}
	inputs = append(inputs, rel+"/"+entry)
	sort.Strings(inputs)

	// The previous attempt's outputs go before this one runs. Leaving them would make them outputs
	// of this record; asking the user to delete them is the chore this exists to remove.
	outDir := filepath.Join(dir, "out")
	if err := os.RemoveAll(outDir); err != nil {
		return err
	}
	if err := os.MkdirAll(outDir, 0o755); err != nil {
		return err
	}

	fmt.Printf("running %s in %s\n", rel+"/"+entry, graphicOnly(where(cfg.Raw.Execution)))
	out, perr := cockpit.New(cockpit.Start{}).Publish(ctx, cockpit.PublishRequest{
		// Run in the folder, as `run --dir` does: a script reads inputs/ and writes out/ relative
		// to itself, so the same script works in a clone under another slug.
		Cmd:        "cd " + rel + " && " + cmdOf(entry),
		Inputs:     inputs,
		OutputDir:  rel + "/out",
		Conditions: conditions,
	})
	exitIfRefused(perr)
	if perr != nil {
		return perr
	}

	if out.Stdout != "" {
		fmt.Println(indent(strings.TrimRight(out.Stdout, "\n"), "  | "))
	}
	if out.StdoutTruncated {
		fmt.Println("stdout truncated at 64 KiB")
	}
	fmt.Printf("\nfoton   %s\n", graphicOnly(out.FotonID))
	fmt.Printf("ran in  %s\n", graphicOnly(out.ExecutedIn))
	fmt.Printf("outputs %d\n", len(out.OutputHashes))
	for _, p := range slices.Sorted(maps.Keys(out.OutputHashes)) {
		fmt.Printf("  %-52s %s\n", graphicOnly(p), graphicOnly(out.OutputHashes[p]))
	}
	if len(out.UndeclaredChanges) > 0 {
		fmt.Printf("\nthe run also changed %d file(s) outside %s/out — not recorded as outputs:\n",
			len(out.UndeclaredChanges), rel)
		for _, p := range out.UndeclaredChanges {
			fmt.Printf("  %s\n", graphicOnly(p))
		}
	}
	reproductionReport(ctx, cfg, rel, out)
	if out.ShareRejected {
		fmt.Printf("\nThe record is made and durable here. Sharing it was refused because somebody\n")
		fmt.Printf("shared while this was running:  cockpit sync  (takes theirs in, then shares this)\n")
	} else if !out.Shared {
		fmt.Printf("\nnot shared (this repo has persist.share off)\n")
	}
	return nil
}

func entrypointNames() string {
	n := make([]string, 0, len(entrypoints))
	for _, e := range entrypoints {
		n = append(n, e.name)
	}
	return strings.Join(n, ", ")
}

// copyDeclaredInputs reads the '# INPUT: <repo-relative path>' lines an example's TASK.md carries
// and copies each one in. The example says what it starts from; nobody should have to read it and
// copy by hand.
func copyDeclaredInputs(repoRoot, src, dst string) (int, error) {
	b, err := os.ReadFile(filepath.Join(src, "TASK.md"))
	if err != nil {
		return 0, nil
	}
	n := 0
	for _, line := range strings.Split(string(b), "\n") {
		if !strings.HasPrefix(line, "# INPUT:") {
			continue
		}
		p := strings.TrimSpace(strings.TrimPrefix(line, "# INPUT:"))
		if p == "" {
			continue
		}
		if err := os.MkdirAll(dst, 0o755); err != nil {
			return n, err
		}
		if err := copyFile(filepath.Join(repoRoot, filepath.FromSlash(p)), filepath.Join(dst, filepath.Base(p))); err != nil {
			return n, fmt.Errorf("input %s: %w", p, err)
		}
		n++
	}
	return n, nil
}

func copyTree(src, dst string) (int, error) {
	n := 0
	err := filepath.WalkDir(src, func(p string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		rel, rerr := filepath.Rel(src, p)
		if rerr != nil {
			return rerr
		}
		target := filepath.Join(dst, rel)
		if merr := os.MkdirAll(filepath.Dir(target), 0o755); merr != nil {
			return merr
		}
		n++
		return copyFile(p, target)
	})
	return n, err
}

func copyFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.Create(dst)
	if err != nil {
		return err
	}
	defer out.Close()
	_, err = io.Copy(out, in)
	return err
}

func filesUnderDir(repoRoot, dir string) ([]string, error) {
	root := filepath.Join(repoRoot, filepath.FromSlash(dir))
	if _, err := os.Stat(root); os.IsNotExist(err) {
		return nil, nil
	}
	var out []string
	err := filepath.WalkDir(root, func(p string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		rel, rerr := filepath.Rel(repoRoot, p)
		if rerr != nil {
			return rerr
		}
		out = append(out, filepath.ToSlash(rel))
		return nil
	})
	sort.Strings(out)
	return out, err
}

func indent(s, p string) string {
	return p + strings.ReplaceAll(s, "\n", "\n"+p)
}

// runStep runs one step in a working directory. The inputs are handed over by file: each is copied
// into DIR under its own name (or NAME=FILE under NAME) unless it is already there, and recorded as
// an input. The outputs are not named — the cockpit runs the command and records what it created or
// changed in DIR (publish outputsIn). The recorded command is `cd DIR && COMMAND`, the form a
// workflow is later extracted from.
func runStep(ctx context.Context, args []string) error {
	var dir string
	var ins []string
	var cmd []string
	var conditions []core.Condition
	jsonOut := false
	for i := 0; i < len(args); i++ {
		switch args[i] {
		case "--dir":
			if i+1 >= len(args) {
				return fmt.Errorf("--dir needs a directory")
			}
			dir = args[i+1]
			i++
		case "--in":
			if i+1 >= len(args) {
				return fmt.Errorf("--in needs a file")
			}
			ins = append(ins, args[i+1])
			i++
		case "--condition":
			if i+1 >= len(args) {
				return fmt.Errorf("--condition needs KIND or KIND=REF")
			}
			c, err := cockpit.ParseCondition(args[i+1])
			if err != nil {
				return err
			}
			conditions = append(conditions, c)
			i++
		case "--json":
			jsonOut = true
		case "--":
			cmd = args[i+1:]
			i = len(args)
		default:
			return fmt.Errorf("unexpected %q — the command goes after --", args[i])
		}
	}
	if dir == "" || len(cmd) == 0 {
		return fmt.Errorf("usage: cockpit run --dir DIR --in [NAME=]FILE... [--condition KIND[=REF]]... -- COMMAND...")
	}
	cfg, err := config.Load(ctx, ".")
	if err != nil {
		return err
	}
	dir = strings.TrimSuffix(filepath.ToSlash(filepath.Clean(dir)), "/")
	if err := os.MkdirAll(filepath.Join(cfg.RepoRoot, filepath.FromSlash(dir)), 0o755); err != nil {
		return err
	}
	var inputs []string
	for _, in := range ins {
		name, src, renamed := strings.Cut(in, "=")
		if !renamed {
			src, name = in, filepath.Base(in)
		}
		dst := dir + "/" + name
		if filepath.Clean(src) != filepath.Clean(dst) {
			if err := copyFile(filepath.Join(cfg.RepoRoot, filepath.FromSlash(src)), filepath.Join(cfg.RepoRoot, filepath.FromSlash(dst))); err != nil {
				return fmt.Errorf("input %s: %w", src, err)
			}
		}
		inputs = append(inputs, dst)
	}
	sort.Strings(inputs)
	out, perr := cockpit.New(cockpit.Start{}).Publish(ctx, cockpit.PublishRequest{
		Cmd:        "cd " + dir + " && " + strings.Join(cmd, " "),
		Inputs:     inputs,
		OutputsIn:  dir,
		Conditions: conditions,
	})
	exitIfRefused(perr)
	if perr != nil {
		return perr
	}
	if jsonOut {
		return cliargs.EmitJSON(out)
	}
	fmt.Printf("ran  %s  in %s\n", strings.Join(cmd, " "), dir)
	fmt.Printf("  foton    %s\n", graphicOnly(out.FotonID))
	for _, p := range slices.Sorted(maps.Keys(out.OutputHashes)) {
		fmt.Printf("  output   %s\n", graphicOnly(p))
	}
	if out.CoSigned {
		fmt.Printf("  note     this work was already a record here; your signature was added to it\n")
	}
	return nil
}
