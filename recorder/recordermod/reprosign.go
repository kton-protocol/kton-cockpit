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

// signOutcome is what --sign did with one step.
type signOutcome struct {
	Signed    bool   `json:"signed"`
	RunFolder string `json:"runFolder,omitempty"` // repo-relative
	Claim     string `json:"claim,omitempty"`     // the reproduces claim's id
	Line      string `json:"line,omitempty"`      // the core's line for it, sanitized
	Why       string `json:"why,omitempty"`       // not signed: why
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

// signSteps reruns each same-bytes step as a run folder and signs what reproduces there. progress gets one
// line per step as it starts (nil: none).
func signSteps(ctx context.Context, c *cockpit.Cockpit, root string, steps []reproStep, where string, progress io.Writer) {
	cfg, err := c.Config(ctx)
	runs := "work"
	if err == nil && cfg.Raw.Runs.Dir != "" {
		runs = path.Clean(filepath.ToSlash(cfg.Raw.Runs.Dir))
	}
	self, err := cockpitBinary()
	for i := range steps {
		s := &steps[i]
		if s.Result != "same" {
			continue
		}
		s.Sign = &signOutcome{}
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
				s.Sign.Why = "differs in " + where + ": " + clean(ref.Reason)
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
		}
	}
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

// runCockpit runs this cockpit in root; its last line of output when it fails.
func runCockpit(ctx context.Context, self, root string, args ...string) (string, error) {
	cmd := exec.CommandContext(ctx, self, args...)
	cmd.Dir = root
	out, err := cmd.CombinedOutput()
	if err != nil {
		if l := clean(lastLine(string(out))); l != "" {
			return l, err
		}
		return err.Error(), err
	}
	return "", nil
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
