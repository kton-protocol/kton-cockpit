package recordermod

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"sort"
	"strings"

	"github.com/kton-protocol/kton-cockpit/cockpit"
)

// `cockpit recorder reproduce <foton> [--into DIR] [--json]` reruns a step and every step it rests on, bottom
// up, in a folder of its own, never in the working folder (MH 14.12.): each step's delivered inputs are
// fetched as it read them, the steps under it run first, and each step's outputs are compared with the bytes
// it recorded. Per step: same, differs (which outputs), could-not-run (the tool, or why) or skipped (it rests
// on a step that could not run). The answer line comes first. It signs nothing; --sign reruns the steps that
// ran here as run folders where `cockpit run` runs and signs what they give there: reproduces, or differs where
// the project admits it (reprosign.go).

type reproStep struct {
	ID      string   `json:"id"`
	Cmd     string   `json:"cmd"`
	Result  string   `json:"result"` // same, differs, could-not-run, skipped
	Differs []string `json:"differs,omitempty"`
	// Normalized are the outputs that gave other bytes but the same once the project's own normaliser
	// (Normalizer, tools/nonmem/normalize-nonmem.sh) took out what changes from run to run: NONMEM's dates,
	// times and licence lines. The step is then same; --sign leaves it, it signs byte-identical steps only.
	Normalized []string `json:"normalized,omitempty"`
	Normalizer string   `json:"normalizer,omitempty"`
	// Recorded is the recorded hash of each output that differs (path → sha256:…), so a frontend can compare
	// the recorded bytes with the rerun's under the folder the answer names (kton-review #644).
	Recorded map[string]string `json:"recorded,omitempty"`
	Tool     string            `json:"tool,omitempty"` // could-not-run: the program not here
	Reason   string            `json:"reason,omitempty"`
	RestsOn  []string          `json:"restsOn"` // the steps of this run whose outputs it read
	// Sign is what --sign did with a step that gave the same bytes here; absent without --sign.
	Sign *signOutcome `json:"sign,omitempty"`
}

type reproAnswer struct {
	Foton       string            `json:"foton"`
	Into        string            `json:"into"`
	Answer      string            `json:"answer"`
	Steps       []reproStep       `json:"steps"`
	PublishedAs map[string]string `json:"publishedAs,omitempty"`
	NotRead     []unreadSource    `json:"notRead"`
}

func cmdReproduce(ctx context.Context, args []string) error {
	if unpublishedAsked(args) {
		return cmdReproduceUnpublished(args, os.Stdout)
	}
	resetUnread()
	o, pos, err := parse("reproduce", args)
	if err != nil {
		return err
	}
	if len(pos) != 1 {
		return usage("reproduce")
	}
	c, err := open(ctx)
	if err != nil {
		return err
	}
	defer c.Close()
	where := ""
	if o.sign {
		on, w, err := executionOn(ctx, c)
		if err != nil {
			return err
		}
		if !on {
			return &cockpit.Refusal{Code: "recorder.reproduce.sign", Reason: "recorder reproduce --sign: a signed rerun runs where cockpit run runs, and nothing is configured to run it; nothing was run. Pin one with: cockpit pin <image> (or run it without --sign: it signs nothing)."}
		}
		where = w
	}
	root, err := repoRoot(ctx, c)
	if err != nil {
		return err
	}
	p, err := makePlan(ctx, c, pos[0], false)
	if err != nil {
		return err
	}
	into, err := reproFolder(root, o.into, p.root.ID)
	if err != nil {
		return err
	}
	if err := bringEnvironment(root, into); err != nil {
		return err
	}
	if !o.json {
		fmt.Printf("reproducing %s (%s) into %s\n", short(p.root.ID), p.root.Cmd, into)
	}
	ans := reproAnswer{Foton: p.root.ID, Into: into, Steps: reproduce(ctx, c, p, into)}
	if o.sign {
		var progress io.Writer
		if !o.json {
			progress = os.Stderr // one line per step as it starts: --sign roughly doubles the time
		}
		signSteps(ctx, c, root, ans.Steps, where, progress)
	}
	ans.Answer = reproLine(ans.Steps)
	ids := map[string]bool{}
	for _, s := range ans.Steps {
		ids[s.ID] = true
	}
	ans.PublishedAs = publishedAsIDs(ctx, root, ids)
	ans.NotRead = notRead()
	if o.json {
		return printJSON(ans)
	}
	fmt.Println(ans.Answer)
	for _, s := range ans.Steps {
		line := fmt.Sprintf("  %-12s %s  %s", resultWords[s.Result], short(s.ID), s.Cmd)
		switch {
		case len(s.Differs) > 0:
			line += "  · differs: " + strings.Join(s.Differs, ", ")
			if s.Reason != "" {
				line += "  · " + s.Reason
			}
		case len(s.Normalized) > 0:
			line += "  · the same after " + s.Normalizer + ": " + strings.Join(s.Normalized, ", ")
		case s.Reason != "":
			line += "  · " + s.Reason
		}
		switch {
		case s.Sign == nil:
		case s.Sign.Signed && len(s.Sign.Differs) > 0:
			line += "  · signed as differs (" + strings.Join(s.Sign.Differs, ", ") + "): " + s.Sign.Line
		case s.Sign.Signed:
			line += "  · signed: " + s.Sign.Line
		default:
			line += "  · not signed: " + s.Sign.Why
		}
		fmt.Println(line)
	}
	for _, u := range ans.NotRead {
		fmt.Printf("%s; a step this one rests on may be there\n", notReadLine(u))
	}
	return nil
}

// reproFolder is where the run goes: DIR (new or empty, outside the working folder), else a new folder.
func reproFolder(root, dir, id string) (string, error) {
	if dir == "" {
		return os.MkdirTemp("", "kton-reproduce-"+strings.TrimPrefix(short(id), "sha256:")+"-")
	}
	abs, err := filepath.Abs(dir)
	if err != nil {
		return "", err
	}
	if inside(root, abs) {
		return "", fmt.Errorf("recorder reproduce: --into %s is inside the working folder; a reproduction never runs there", dir)
	}
	if rel, err := filepath.Rel(root, abs); err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "", fmt.Errorf("recorder reproduce: --into %s is inside the working folder; a reproduction never runs there", dir)
	}
	if es, err := os.ReadDir(abs); err == nil && len(es) > 0 {
		return "", fmt.Errorf("recorder reproduce: --into %s is not empty", dir)
	}
	return abs, os.MkdirAll(abs, 0o755)
}

// inside says whether dir is in root once links are resolved (the nearest existing parent of dir, for a
// folder not made yet): a link into the working folder is the working folder (kton-review note on #634).
func inside(root, dir string) bool {
	r, err := filepath.EvalSymlinks(root)
	if err != nil {
		r = root
	}
	d, rest := dir, ""
	for {
		if real, err := filepath.EvalSymlinks(d); err == nil {
			d = filepath.Join(real, rest)
			break
		}
		parent := filepath.Dir(d)
		if parent == d {
			break
		}
		rest = filepath.Join(filepath.Base(d), rest)
		d = parent
	}
	rel, err := filepath.Rel(r, d)
	return err == nil && (rel == "." || (rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))))
}

// reproduce runs the plan's steps bottom up in into.
func reproduce(ctx context.Context, c *cockpit.Cockpit, p *plan, into string) []reproStep {
	// the steps of the plan whose outputs each step read
	// a step reads another's output where that one wrote it: path and bytes, not bytes alone (a delivered file
	// can have the bytes of an output elsewhere, and is then still fetched where it is read; kton-review F1 #634)
	madeBy := map[string]string{} // madeKey(path, hash) -> step
	for _, id := range p.order {
		for _, f := range p.fotons[id].Files {
			if f.Role == cockpit.RoleOut {
				madeBy[madeKey(f.Path, f.Hash)] = id
			}
		}
	}
	deps := map[string][]string{}
	for _, id := range p.order {
		f := p.fotons[id]
		seen := map[string]bool{}
		for _, in := range f.Files {
			if g, ok := madeBy[madeKey(in.Path, in.Hash)]; ok && in.Role == cockpit.RoleIn && g != id && !seen[g] {
				seen[g] = true
				deps[id] = append(deps[id], g)
			}
		}
		sort.Strings(deps[id])
	}
	// bottom up: every step after the steps it rests on
	var order []string
	state := map[string]int{}
	var visit func(id string)
	visit = func(id string) {
		if state[id] != 0 {
			return
		}
		state[id] = 1
		for _, d := range deps[id] {
			visit(d)
		}
		state[id] = 2
		order = append(order, id)
	}
	visit(p.root.ID)
	result := map[string]string{}
	var out []reproStep
	for _, id := range order {
		f := p.fotons[id]
		s := reproStep{ID: id, Cmd: f.Cmd, RestsOn: append([]string{}, deps[id]...)}
		s.Result, s.Differs, s.Tool, s.Reason = reproduceStep(ctx, c, f, deps[id], result, madeBy, into)
		if s.Result == "differs" {
			var why string
			s.Differs, s.Normalized, why = normalizeOutputs(ctx, c, f, s.Differs, into)
			if why != "" {
				s.Reason = why
			}
			if len(s.Normalized) > 0 {
				s.Normalizer = normalizer
			}
			if len(s.Differs) == 0 {
				s.Result = "same"
			}
		}
		for _, fl := range f.Files {
			if fl.Role == cockpit.RoleOut && slices.Contains(s.Differs, fl.Path) {
				if s.Recorded == nil {
					s.Recorded = map[string]string{}
				}
				s.Recorded[fl.Path] = fl.Hash
			}
		}
		result[id] = s.Result
		out = append(out, s)
	}
	return out
}

func reproduceStep(ctx context.Context, c *cockpit.Cockpit, f *cockpit.Foton, deps []string, result, madeBy map[string]string, into string) (res string, differs []string, tool, reason string) {
	for _, d := range deps {
		if r := result[d]; r == "could-not-run" || r == "skipped" {
			return "skipped", nil, "", "rests on " + short(d) + ", which could not run"
		}
	}
	// the inputs no step of this run made, as this step read them
	var fetchPaths []string
	for _, in := range f.Files {
		if in.Role != cockpit.RoleIn || strings.HasPrefix(in.Path, ".kton/") || isCorpus(f, in.Path) {
			continue
		}
		if g, made := madeBy[madeKey(in.Path, in.Hash)]; made && g != f.ID { // another step of this run makes it here
			continue
		}
		fetchPaths = append(fetchPaths, in.Path)
	}
	if len(fetchPaths) > 0 {
		if _, err := fetch(ctx, c, cockpit.FetchFotonRequest{ID: f.ID, Paths: fetchPaths, Dir: into, Replace: fetchPaths}); err != nil {
			return "could-not-run", nil, "", "its inputs could not be fetched: " + firstLine(err.Error())
		}
	}
	fields := strings.Fields(f.Cmd)
	if len(fields) == 0 {
		return "could-not-run", nil, "", "it records no command"
	}
	prog := fields[0]
	if strings.Contains(prog, "/") {
		at := filepath.Join(into, prog)
		if filepath.IsAbs(prog) {
			at = prog
		}
		st, err := os.Stat(at)
		if err != nil {
			return "could-not-run", nil, prog, prog + " not here"
		}
		if !filepath.IsAbs(prog) && st.Mode()&0o111 == 0 {
			os.Chmod(at, st.Mode()|0o755) // a fetched program keeps its bytes, not its mode
		}
	} else if _, err := exec.LookPath(prog); err != nil {
		return "could-not-run", nil, prog, prog + " not here"
	}
	for _, x := range f.Files {
		if x.Role == cockpit.RoleOut {
			os.Remove(filepath.Join(into, x.Path)) // a reproduction writes them fresh
			os.MkdirAll(filepath.Dir(filepath.Join(into, x.Path)), 0o755)
		}
	}
	cmd := exec.CommandContext(ctx, "sh", "-c", f.Cmd)
	cmd.Dir = into
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		why := err.Error()
		if l := lastLine(stderr.String()); l != "" {
			why += ": " + l
		}
		return "could-not-run", nil, "", "it failed: " + why
	}
	for _, x := range f.Files {
		if x.Role != cockpit.RoleOut {
			continue
		}
		h, err := fileHash(filepath.Join(into, x.Path))
		if err != nil || !sameHash(h, x.Hash) {
			differs = append(differs, x.Path)
		}
	}
	if len(differs) > 0 {
		sort.Strings(differs)
		return "differs", differs, "", ""
	}
	return "same", nil, "", ""
}

// resultWords are the results in the text; --json keeps the codes (ui-design R1 on #634).
var resultWords = map[string]string{"same": "same", "differs": "differs", "could-not-run": "couldn't run", "skipped": "skipped"}

// reproLine is the answer: "12 of 14 steps reproduced · 1 differs · 1 couldn't run (nmfe75 not here)".
func reproLine(steps []reproStep) string {
	n := map[string]int{}
	var tools []string
	for _, s := range steps {
		n[s.Result]++
		if s.Result == "could-not-run" {
			w := s.Reason
			if s.Tool != "" {
				w = s.Tool + " not here"
			}
			if !contains(tools, w) {
				tools = append(tools, w)
			}
		}
	}
	line := fmt.Sprintf("%d of %s reproduced", n["same"], plural(len(steps), "step"))
	if d := n["differs"]; d > 0 {
		line += fmt.Sprintf(" · %d differ%s", d, map[bool]string{true: "s", false: ""}[d == 1])
	}
	if k := n["could-not-run"]; k > 0 {
		line += fmt.Sprintf(" · %d couldn't run (%s)", k, strings.Join(tools, "; "))
	}
	if k := n["skipped"]; k > 0 {
		line += fmt.Sprintf(" · %d skipped", k)
	}
	signed, differs, tried, why := 0, 0, 0, []string{}
	for _, s := range steps {
		if s.Sign == nil {
			continue
		}
		tried++
		if s.Sign.Signed {
			signed++
			if len(s.Sign.Differs) > 0 {
				differs++
			}
		} else if w := shortWhy(s.Sign.Why); !contains(why, w) {
			why = append(why, w)
		}
	}
	if tried > 0 {
		line += fmt.Sprintf(" · %d signed", signed)
		if differs > 0 {
			line += fmt.Sprintf(", %d of them as differs", differs)
		}
		if signed < tried {
			line += fmt.Sprintf(" (%d not: %s)", tried-signed, strings.Join(why, "; "))
		}
	}
	return line
}

// madeKey is where a step's output is and what it holds: a step reads it there.
func madeKey(path, hash string) string { return path + "\x00" + strings.ToLower(hash) }

// shortWhy is a reason not signed, for the answer line: up to its first colon.
func shortWhy(w string) string {
	if i := strings.Index(w, ":"); i > 0 {
		return w[:i]
	}
	return w
}

func firstLine(s string) string {
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		return s[:i]
	}
	return s
}

func lastLine(s string) string {
	ls := strings.Split(strings.TrimSpace(s), "\n")
	return strings.TrimSpace(ls[len(ls)-1])
}
