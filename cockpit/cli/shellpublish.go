package cli

// shellpublish.go is `cockpit publish` typed at a shell: inputs and outputs as flags, the command
// after --. Same PublishRequest, same handler as the JSON form.
//
//	cockpit publish --in data/runs.csv --in clean.py --out out/clean.csv -- python3 clean.py
//	cockpit publish --in data/runs.csv --outputs-in out -- Rscript clean.R

import (
	"context"
	"fmt"
	"maps"
	"os"
	"slices"
	"strings"

	"github.com/kton-protocol/kton-cockpit/cockpit"
	"github.com/kton-protocol/kton-cockpit/internal/cliargs"
)

func shellPublish(ctx context.Context, args []string) error {
	var in cockpit.PublishRequest
	asJSON := false
	for i := 0; i < len(args); i++ {
		a := args[i]
		if a == "--" {
			in.Cmd = shellJoin(args[i+1:])
			break
		}
		if a == "--json" {
			asJSON = true
			continue
		}
		if a == "--no-module-corpus" {
			in.NoModuleCorpus = true
			continue
		}
		if i+1 >= len(args) {
			return fmt.Errorf("%s needs a value", a)
		}
		v := args[i+1]
		i++
		switch a {
		case "--in":
			in.Inputs = addOnce(in.Inputs, v)
		case "--hash-only":
			// An input, recorded by hash and neither committed nor located (SPEC §7.1).
			// --in FILE --hash-only FILE names the input once: the kernel refuses a path listed twice.
			in.Inputs = addOnce(in.Inputs, v)
			in.HashOnly = append(in.HashOnly, v)
		case "--out":
			in.Outputs = append(in.Outputs, v)
		case "--outputs-in":
			in.OutputsIn = v
		case "--output-dir":
			in.OutputDir = v
		case "--env-ref":
			in.EnvRef = v
		case "--environment":
			in.Environment = v
		case "--declared":
			in.Declared = v
		case "--corpus":
			in.Corpus = append(in.Corpus, v)
		case "--condition":
			c, err := cockpit.ParseCondition(v)
			if err != nil {
				return err
			}
			in.Conditions = append(in.Conditions, c)
		case "--base":
			in.Base = v
		case "--heading":
			in.Heading = v
		case "--claim":
			in.Claims = append(in.Claims, cockpit.PublishClaim{Template: v})
		case "--set":
			if len(in.Claims) == 0 {
				return fmt.Errorf("--set %s: no --claim before it — --set FIELD=VALUE fills the --claim it follows\n%s", v, publishUsage)
			}
			name, value, ok := strings.Cut(v, "=")
			if !ok || name == "" {
				return fmt.Errorf("--set wants FIELD=VALUE, got %q", v)
			}
			last := &in.Claims[len(in.Claims)-1]
			if last.Fields == nil {
				last.Fields = map[string]string{}
			}
			last.Fields[name] = value
		default:
			return fmt.Errorf("unknown flag %s\n%s", a, publishUsage)
		}
	}
	if in.Cmd == "" {
		return fmt.Errorf("no command — it goes after --\n%s", publishUsage)
	}

	out, err := cockpit.New(cockpit.Start{}).Publish(ctx, in)
	exitIfRefused(err)
	if err != nil {
		return err
	}
	if asJSON {
		return printJSON(out)
	}
	if out.Stdout != "" {
		fmt.Println(indent(strings.TrimRight(out.Stdout, "\n"), "  | "))
	}
	if out.StdoutTruncated {
		fmt.Println("stdout truncated at 64 KiB")
	}
	fmt.Printf("record   %s\n", graphicOnly(out.FotonID))
	for _, c := range out.Claims {
		what := "claim   "
		if c.Skipped {
			what = "said    "
		}
		fmt.Printf("%s %s\n", what, graphicOnly(c.ClaimID))
		for _, w := range c.Warnings {
			fmt.Fprintf(os.Stderr, "warning: %s\n", graphicLines(w))
		}
	}
	if out.Pending != nil {
		fmt.Printf("pending  %s: %s\n", graphicOnly(out.Pending.Code), graphicLines(out.Pending.Reason))
	}
	if out.ExecutedIn != "" {
		fmt.Printf("ran in   %s\n", graphicOnly(out.ExecutedIn))
	} else {
		fmt.Printf("ran      by you — recorded, not run here (no image pinned: cockpit pin <image>)\n")
	}
	for _, p := range slices.Sorted(maps.Keys(out.OutputHashes)) {
		fmt.Printf("  out  %-48s %s\n", graphicOnly(p), graphicOnly(cliargs.ID(out.OutputHashes[p])))
	}
	for _, p := range out.UndeclaredChanges {
		fmt.Printf("  also changed, not recorded: %s\n", graphicOnly(p))
	}
	switch {
	case out.ShareRejected:
		fmt.Printf("durable here; sharing was refused: %s\n", graphicOnly(firstLine(out.ShareReason)))
		fmt.Println("  if someone shared meanwhile, cockpit sync takes theirs in and shares this")
	case out.Shared:
		fmt.Printf("persisted and shared (%s)\n", shortSHA(out.Revision))
	case out.Persisted:
		fmt.Printf("persisted (%s), not shared\n", shortSHA(out.Revision))
	}
	return nil
}

const publishUsage = `usage: cockpit publish [--base DIR] [--in FILE]... [--hash-only FILE]... [--out FILE]... [--outputs-in DIR | --output-dir DIR] [--env-ref REF] [--environment SPECTRUM] [--declared hand|heuristic:NAME] [--condition KIND[=REF]]... [--corpus REF]... [--no-module-corpus] [--claim TEMPLATE [--set FIELD=VALUE]...]... [--heading TEXT] [--json] -- COMMAND...
  with an image pinned the cockpit runs COMMAND; without, it records the command you ran
  --hash-only FILE: an input the record names by hash only: not committed, no locator (a git-ignored file, data
    not to be shared); whoever checks the record gets its bytes some other way; repeatable
  --condition KIND[=REF]: the result depended on state the record cannot pin (e.g. host=vm-1); the foton is
    conditional (kton SPEC §6.2) and never counts as a reproduction; repeatable
  --base DIR: the files and COMMAND are relative to DIR, and so is the record (same call elsewhere, same action key)
  --corpus REF: a record or IRI the result stands on (a whole sha256: id or an IRI); repeatable. Without one, the
    modules claims.allowedModules names may propose the corpus: each entry is printed before it is signed
  --no-module-corpus: sign no corpus a module proposes, only the --corpus given (none without one)
  --claim TEMPLATE: a claim about the new record, its fields by the --set FIELD=VALUE after it; repeatable.
    Checked before anything runs, signed after the record and committed with it, the text in the commit message
  --heading TEXT: the words both commits are headed with (files: TEXT, kton: TEXT); without it the first --claim's text,
    else the command`

// shellJoin puts a command back into one line, quoting what the shell would have split.
func shellJoin(words []string) string {
	out := make([]string, len(words))
	for i, w := range words {
		if w == "" || strings.ContainsAny(w, " \t\n'\"\\$`*?[]{}()<>|&;#~!") {
			out[i] = "'" + strings.ReplaceAll(w, "'", `'\''`) + "'"
		} else {
			out[i] = w
		}
	}
	return strings.Join(out, " ")
}

func shortSHA(s string) string {
	if len(s) > 12 {
		return s[:12]
	}
	return s
}

// firstLine is the first line of a store's answer, which is the one that names the cause.
func firstLine(s string) string {
	line, _, _ := strings.Cut(strings.TrimSpace(s), "\n")
	if line == "" {
		return "the store gave no reason"
	}
	return line
}

// addOnce appends v unless list already holds it.
func addOnce(list []string, v string) []string {
	for _, x := range list {
		if x == v {
			return list
		}
	}
	return append(list, v)
}
