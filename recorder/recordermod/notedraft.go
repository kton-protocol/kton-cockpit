package recordermod

import (
	"context"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/kton-protocol/kton-cockpit/recorder/watch"
)

// `cockpit recorder note <file|step> --draft --description '…' [--rationale '…'] [--json]`: a draft of a step's
// words, written by an assistant (VIEWS V2, FLOWS.md part 11), into kton_note's store for the steps traced here. It is
// marked as drafted, names who drafted it, and nothing is signed or committed: check-in refuses it until the
// person confirms it or gives their own words.

type noteDraftAnswer struct {
	Step        string `json:"step"`
	Key         string `json:"key"`
	Command     string `json:"command"`
	Description string `json:"description,omitempty"`
	Rationale   string `json:"rationale,omitempty"`
	Drafted     bool   `json:"drafted"`
	By          string `json:"by"`
	Waiting     string `json:"waiting"`
	Says        string `json:"says"`
}

func cmdNoteDraft(ctx context.Context, args []string) error {
	var asJSON, draft bool
	var desc, why string
	fs := flag.NewFlagSet("recorder note", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	fs.BoolVar(&asJSON, "json", false, "")
	fs.BoolVar(&draft, "draft", false, "")
	fs.StringVar(&desc, "description", "", "")
	fs.StringVar(&why, "rationale", "", "")
	var pos []string
	for len(args) > 0 {
		if err := fs.Parse(args); err != nil {
			return fmt.Errorf("recorder note: %w", err)
		}
		args = fs.Args()
		if len(args) > 0 {
			pos = append(pos, args[0])
			args = args[1:]
		}
	}
	if !draft || len(pos) != 1 || strings.TrimSpace(desc+why) == "" {
		return fmt.Errorf("recorder note: usage: cockpit recorder note <file|step> --draft --description '…' [--rationale '…'] [--json]")
	}
	c, err := open(ctx)
	if err != nil {
		return err
	}
	defer c.Close()
	root, err := repoRoot(ctx, c)
	if err != nil {
		return err
	}
	steps, err := readTrace(root)
	if err != nil {
		return fmt.Errorf("recorder note: the folder's trace: %w", err)
	}
	s, err := draftTarget(root, steps, openCheckInState(root), pos[0])
	if err != nil {
		return err
	}
	by := os.Getenv("KTON_AGENT")
	if by == "" || by == "you" {
		by = "assistant"
	}
	n := watch.Note{Description: strings.TrimSpace(desc), Rationale: strings.TrimSpace(why), By: by}
	if err := openDrafts(root).Put(s.ID, n); err != nil {
		return err
	}
	who := person(ctx, c)
	a := noteDraftAnswer{Step: s.ID, Key: stepKey(s), Command: s.Command, Description: n.Description, Rationale: n.Rationale,
		Drafted: true, By: by, Waiting: "waiting for " + who,
		Says: fmt.Sprintf("drafted by %s for %s, not signed: check-in asks %s to review it", by, s.Command, who)}
	if asJSON {
		return printJSON(a)
	}
	fmt.Println(a.Says)
	return nil
}

// draftTarget is the step a draft is for: a traced step's id, else the newest step not checked in whose command
// names the file, else the one not checked in that wrote the file as it is now (its size and mtime: steps are
// ordered by a wall clock that can step back), else the newest that wrote it.
func draftTarget(root string, steps []*traceStep, local *checkInState, arg string) (*traceStep, error) {
	for _, s := range steps {
		if s.ID == arg {
			if local.Steps[s.ID] != "" {
				return nil, fmt.Errorf("recorder note: %s is checked in already (%s): a draft is for a step not yet checked in", arg, local.Steps[s.ID])
			}
			return s, nil
		}
	}
	rel := arg
	if abs, err := filepath.Abs(arg); err == nil {
		if r, err := filepath.Rel(root, abs); err == nil && filepath.IsLocal(r) {
			rel = filepath.ToSlash(r)
		}
	}
	for _, match := range []func(*traceStep) bool{
		func(s *traceStep) bool { return len(s.Reads)+len(s.Writes) > 0 && s.names(rel) },
		func(s *traceStep) bool { w, ok := s.write(rel); return ok && w.leftAsNow(filepath.Join(root, rel)) },
		func(s *traceStep) bool { _, ok := s.wrote(rel); return ok },
	} {
		for i := len(steps) - 1; i >= 0; i-- {
			if local.Steps[steps[i].ID] == "" && match(steps[i]) {
				return steps[i], nil
			}
		}
	}
	return nil, fmt.Errorf("recorder note: no step traced here and not yet checked in runs or writes %s", arg)
}
