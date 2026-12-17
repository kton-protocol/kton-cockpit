package recordermod

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"strings"
	"unicode"

	"github.com/kton-protocol/kton-cockpit/cockpit"
)

// `reproduce --sign` (MH 14.12., ui-design and kton-cockpit 14.12.): after the plain reproduction, each step
// that gave the same bytes is rerun where `cockpit run` runs (the pinned image, or the configured executor),
// in a run folder made from its record (`cockpit run new <slug> --from <foton>`), and published; the core
// fills the reproduces claim from that run folder (ReproducesFromRun) and it is said. Only what gives the same
// bytes there is signed; every other step says why not. The run folders are the core's: made and run by this
// binary's own `cockpit run`, so the rerun is the core's record, not the recorder's.
//
// A step that gave other bytes here is tried too (MH 15.12., T37; kton-review #641 had it left out): where the
// project admits steps@1's differs template (`record on` adds it), the core fills the claim for the run folder
// whose output has other bytes and say signs it as differs (pmx/differs: reproducedBy, the differing paths,
// ADR-037 section 4). Where it does not, the step is not signed and says that it differs there.

// signOutcome is what --sign did with one step.
type signOutcome struct {
	Signed    bool   `json:"signed"`
	RunFolder string `json:"runFolder,omitempty"` // repo-relative
	Claim     string `json:"claim,omitempty"`     // the reproduces claim's id
	Line      string `json:"line,omitempty"`      // the core's line for it, sanitized
	Why       string `json:"why,omitempty"`       // not signed: why
	// Differs are the step's outputs whose bytes the run folder did not give, when the claim signed is a
	// differs claim (the core's SayResult.Differs); empty for a reproduces claim.
	Differs []string `json:"differs,omitempty"`
}

// executionOn says whether `cockpit run` can run here, and what it runs in.
func executionOn(ctx context.Context, c *cockpit.Cockpit) (bool, string, error) {
	cfg, err := c.Config(ctx)
	if err != nil {
		return false, "", err
	}
	e := cfg.Raw.Execution
	switch {
	case e.Image != "":
		return true, "the pinned image", nil
	case e.Enabled():
		return true, "the " + e.Executor + " executor", nil
	}
	return false, "", nil
}

// signSteps reruns each step that ran here (same or differs) as a run folder and signs what it gives there: a
// reproduces claim for the same bytes, a differs claim for other bytes where the project admits it. progress
// gets one line per step as it starts (nil: none).
func signSteps(ctx context.Context, c *cockpit.Cockpit, root string, steps []reproStep, where string, progress io.Writer) {
	cfg, err := c.Config(ctx)
	runs := "work"
	if err == nil && cfg.Raw.Runs.Dir != "" {
		runs = path.Clean(filepath.ToSlash(cfg.Raw.Runs.Dir))
	}
	self, err := cockpitBinary()
	for i := range steps {
		s := &steps[i]
		if s.Result != "same" && s.Result != "differs" {
			continue // could not run here, or rests on a step that could not: nothing to compare
		}
		s.Sign = &signOutcome{}
		if len(s.Normalized) > 0 {
			s.Sign.Why = "the same only after " + s.Normalizer + "; --sign signs steps that give the same bytes"
			continue
		}
		if err != nil {
			s.Sign.Why = "the cockpit binary is not found: " + err.Error()
			continue
		}
		slug := runSlug(root, runs, s.ID)
		s.Sign.RunFolder = runs + "/" + slug
		if progress != nil {
			fmt.Fprintf(progress, "rerunning %s (%s) in %s, in %s …\n", short(s.ID), clean(s.Cmd), s.Sign.RunFolder, where)
		}
		if out, err := runCockpit(ctx, self, root, "run", "new", slug, "--from", s.ID); err != nil {
			s.Sign.Why = "its run folder could not be made: " + out
			continue
		}
		if out, err := runCockpit(ctx, self, root, "run", slug); err != nil {
			s.Sign.Why = "it could not run in " + where + ": " + out
			continue
		}
		res, err := c.ReproducesFromRun(ctx, s.Sign.RunFolder)
		if err != nil {
			var ref *cockpit.Refusal
			if errors.As(err, &ref) && ref.Code == "reproduces.nomatch" {
				s.Sign.Why = "differs in " + where + ": " + differingThere(ctx, c, s.ID, s.Sign.RunFolder, ref.Reason)
			} else {
				s.Sign.Why = "the core did not fill the claim: " + clean(firstLine(err.Error()))
			}
			continue
		}
		said, err := c.Say(ctx, res.Say)
		if err != nil {
			s.Sign.Why = "the claim was not said: " + clean(firstLine(err.Error()))
			continue
		}
		s.Sign.Signed, s.Sign.Line = true, clean(res.Line)
		if said != nil {
			s.Sign.Claim = said.ClaimID
			for _, d := range said.Differs {
				s.Sign.Differs = append(s.Sign.Differs, clean(d))
			}
		}
	}
}

// differingThere names the step's outputs whose bytes the run folder's own record does not have; the core's
// reason when that cannot be read.
func differingThere(ctx context.Context, c *cockpit.Cockpit, id, runFolder, reason string) string {
	theirs, err := c.Foton(ctx, id)
	if err != nil {
		return clean(reason)
	}
	runID, err := c.RunFoton(ctx, runFolder)
	if err != nil {
		return clean(reason)
	}
	mine, err := c.Foton(ctx, runID)
	if err != nil {
		return clean(reason)
	}
	there := map[string]bool{}
	for _, f := range mine.Files {
		if f.Role == cockpit.RoleOut {
			there[strings.ToLower(f.Hash)] = true
		}
	}
	var differ []string
	for _, f := range theirs.Files {
		if f.Role == cockpit.RoleOut && !there[strings.ToLower(f.Hash)] {
			differ = append(differ, clean(f.Path))
		}
	}
	if len(differ) == 0 {
		return clean(reason)
	}
	return strings.Join(differ, ", ")
}

// runSlug is a run folder name for a reproduction of id not yet taken in root.
func runSlug(root, runs, id string) string {
	base := "reproduce-" + strings.TrimPrefix(short(id), "sha256:")
	slug := base
	for n := 2; ; n++ {
		if _, err := os.Stat(filepath.Join(root, filepath.FromSlash(runs), slug)); err != nil {
			return slug
		}
		slug = fmt.Sprintf("%s-%d", base, n)
	}
}

// runCockpit runs this cockpit in root; why it failed (failureOf) when it fails.
func runCockpit(ctx context.Context, self, root string, args ...string) (string, error) {
	cmd := exec.CommandContext(ctx, self, args...)
	cmd.Dir = root
	out, err := cmd.CombinedOutput()
	if err != nil {
		if l := failureOf(string(out)); l != "" {
			return l, err
		}
		return err.Error(), err
	}
	return "", nil
}

// failureLines is how many lines of a failed command's output failureOf keeps: the last ones, where R, Python
// and a shell say what went wrong.
const failureLines = 8

// failureOf is why `cockpit run` failed, on one line. An executor's failure ends in its command's output as
// sections (`the command failed …: exit status N`, `--- stderr ---`, `--- stdout ---`): the last line of that
// output is the stdout header when the command printed nothing there, which says nothing (lens-penguins,
// 17.12.). It is then the exit status and the last lines of stderr (of stdout when stderr is empty); any other
// failure is its last line.
func failureOf(out string) string {
	const errHead, outHead = "\n--- stderr ---\n", "\n--- stdout ---"
	// The executor writes its own stderr section first and the step's stdout last, so its headers are the first
	// ones: a step whose own output prints such a header (a step that runs cockpit run itself) comes after them.
	i := strings.Index(out, errHead)
	if i < 0 {
		return clean(lastLine(out))
	}
	status := lastLine(out[:i])
	for _, w := range []string{"exit status ", "signal: "} {
		if j := strings.LastIndex(status, w); j >= 0 {
			status = status[j:] // "exit status 1": the executor's words before it name the image, said already
			break
		}
	}
	stderr, stdout := out[i+len(errHead):], ""
	if j := strings.Index(stderr, outHead); j >= 0 {
		stderr, stdout = stderr[:j], stderr[j+len(outHead):]
	}
	said, from := nonEmptyLines(stderr), "stderr"
	if len(said) == 0 {
		said, from = nonEmptyLines(stdout), "stdout"
	}
	if len(said) == 0 {
		return clean(status + ", with no output")
	}
	if len(said) > failureLines {
		said = append([]string{"…"}, said[len(said)-failureLines:]...)
	}
	return clean(status + "; " + from + ": " + strings.Join(said, " / "))
}

func nonEmptyLines(s string) []string {
	var out []string
	for _, l := range strings.Split(s, "\n") {
		if l = strings.TrimSpace(l); l != "" {
			out = append(out, l)
		}
	}
	return out
}

// clean drops control and bidi characters from text the core or a record gives, before it is printed (as the
// CLI's graphicOnly; kton-review on #635).
func clean(s string) string {
	return strings.Map(func(r rune) rune {
		switch {
		case r == '\t':
			return ' '
		case unicode.IsControl(r), r >= 0x202a && r <= 0x202e, r >= 0x2066 && r <= 0x2069, r == 0x200e, r == 0x200f, r == 0x061c:
			return -1
		}
		return r
	}, s)
}
