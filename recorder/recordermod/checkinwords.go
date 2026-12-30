package recordermod

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"

	"github.com/kton-protocol/kton-cockpit/cockpit"
	"github.com/kton-protocol/kton-cockpit/cockpit/toolcall"
)

// Words about a step already checked in (B.7): on improve the nmfe shim checks the data step in by itself when no
// record of it made it, so it is published without words. A --describe or --rationale that names no new step of
// the result but a checked-in one is said about that published step, with the same templates check-in signs a new
// step's words with, when the step has no such word yet. One it already has is refused ("already said: <text>"),
// unless the text is the same: then it is already said, and nothing is signed. A name that answers to neither a
// new nor a checked-in step is refused as before.

// The states of a word about a checked-in step.
const (
	wordToSay   = "to say"       // check-in --json: it would be signed
	wordSaid    = "said"         // signed now, as Claim
	wordAlready = "already said" // the step has these very words; nothing signed
)

// checkedInWord is one --describe or --rationale about a checked-in step.
type checkedInWord struct {
	Step     string `json:"step"` // the published step's foton
	Command  string `json:"command,omitempty"`
	Template string `json:"template"` // describes or rationale
	Text     string `json:"text"`
	Status   string `json:"status"`
	Claim    string `json:"claim,omitempty"`
}

// givenWords are --describe and --rationale sorted: per new step, by id; the rest about checked-in steps
// (checkInAnswer.WordsOnCheckedIn).
type givenWords struct {
	desc, why map[string]string
}

// checkInWords sorts the person's --describe and --rationale over the plan's new and checked-in steps, and puts
// the words about checked-in steps into a.WordsOnCheckedIn. It signs nothing.
func checkInWords(ctx context.Context, c *cockpit.Cockpit, root string, a *checkInAnswer, o *checkInOpts) (*givenWords, error) {
	desc, restD, err := byStep(a.New, o.describe, "--describe")
	if err != nil {
		return nil, err
	}
	why, restW, err := byStep(a.New, o.why, "--rationale")
	if err != nil {
		return nil, err
	}
	if len(restD)+len(restW) > 0 {
		cands := make([]checkedInCandidate, 0, len(a.CheckedIn))
		for _, cs := range a.CheckedIn {
			f, _ := fotonOf(ctx, c, cs.ID)
			cands = append(cands, checkedInCandidate{checkedInStep: cs, foton: f})
		}
		for _, g := range []struct {
			args           []string
			flag, template string
			wordsOf        func(storyStep) []string
		}{
			{restD, "--describe", "describes", func(s storyStep) []string { return s.Description }},
			{restW, "--rationale", "rationale", func(s storyStep) []string { return s.Rationale }},
		} {
			for _, arg := range g.args {
				if err := onlyRead(a.New, cands, arg, g.flag); err != nil {
					return nil, err
				}
				w, err := wordOnCheckedIn(ctx, c, root, cands, arg, g.flag, g.template, g.wordsOf)
				if err != nil {
					return nil, err
				}
				a.WordsOnCheckedIn = append(a.WordsOnCheckedIn, w)
			}
		}
	}
	return &givenWords{desc: desc, why: why}, nil
}

// onlyRead refuses a file no step of the result wrote but a new step only reads: the words would be about the
// file's maker, which is not here, so it says which key names the new step instead.
func onlyRead(steps []newStep, cands []checkedInCandidate, arg, flagName string) error {
	key, _, _ := strings.Cut(arg, "=")
	for _, cs := range cands {
		if cs.answers(key) {
			return nil
		}
	}
	clean := filepath.ToSlash(filepath.Clean(key))
	var keys []string
	for _, n := range steps {
		for _, f := range n.Inputs {
			if f.Path == clean {
				keys = append(keys, n.Key)
				break
			}
		}
	}
	switch len(keys) {
	case 0:
		return nil
	case 1:
		return fmt.Errorf("recorder check-in: %s %s: no step of this result wrote it; a new step only reads it; to describe that step use its key %s", flagName, key, keys[0])
	}
	return fmt.Errorf("recorder check-in: %s %s: no step of this result wrote it; new steps only read it; to describe one of them use its key (%s)", flagName, key, strings.Join(keys, "; "))
}

type checkedInCandidate struct {
	checkedInStep
	foton *cockpit.Foton // nil when it could not be read
}

// wordOnCheckedIn is the word arg (KEY=TEXT) says about the one checked-in step KEY names.
func wordOnCheckedIn(ctx context.Context, c *cockpit.Cockpit, root string, cands []checkedInCandidate, arg, flagName, template string,
	wordsOf func(storyStep) []string) (checkedInWord, error) {
	key, text, _ := strings.Cut(arg, "=")
	var hit []checkedInCandidate
	for _, cs := range cands {
		if cs.answers(key) {
			hit = append(hit, cs)
		}
	}
	switch {
	case len(hit) == 0:
		return checkedInWord{}, fmt.Errorf("recorder check-in: %s %s: no new step of this result runs or writes %s", flagName, key, key)
	case len(hit) > 1:
		var cmds []string
		for _, cs := range hit {
			cmds = append(cmds, short(cs.ID)+" "+cs.Command)
		}
		return checkedInWord{}, fmt.Errorf("recorder check-in: %s %s: several checked-in steps answer to it (%s); name one by its id", flagName, key, strings.Join(cmds, "; "))
	}
	cs := hit[0]
	text = strings.TrimSpace(text)
	w := checkedInWord{Step: cs.ID, Command: cs.Command, Template: template, Text: text, Status: wordToSay}
	if text == "" {
		return w, fmt.Errorf("recorder check-in: %s %s: no words given", flagName, key)
	}
	if cs.foton == nil {
		return w, fmt.Errorf("recorder check-in: %s %s: the checked-in step %s could not be read here; nothing was written", flagName, key, short(cs.ID))
	}
	// what the step already says, as the story shows it: the claims about it, else the words its backend keeps
	had := wordsOf(step(ctx, c, root, cs.foton, "made"))
	for _, h := range had {
		if strings.TrimSpace(h) == text {
			w.Status = wordAlready
			return w, nil
		}
	}
	if len(had) > 0 {
		return w, fmt.Errorf("recorder check-in: %s %s: %s (%s) is published and already said: %s; nothing was written",
			flagName, key, short(cs.ID), cs.Command, strings.Join(had, "; "))
	}
	return w, nil
}

// answers says whether key names the checked-in step: its id, its command, the file of the result it made, or, as
// for a new step, a file its command names or a file it wrote (from the recorded run when it was checked in from
// here, else from its record).
func (cs checkedInCandidate) answers(key string) bool {
	clean := filepath.ToSlash(filepath.Clean(key))
	if key == cs.ID || key == publisherID(cs.ID) || key == cs.Command || clean == cs.Path {
		return true
	}
	if s := cs.step; s != nil {
		if s.names(key) {
			return true
		}
		if _, ok := s.wrote(clean); ok {
			return true
		}
	}
	if f := cs.foton; f != nil {
		if key == f.ID || (f.Cmd != "" && key == f.Cmd) {
			return true
		}
		args := toolcall.SplitCmdline(f.Cmd)
		for _, x := range f.Files {
			if x.Path != clean {
				continue
			}
			if x.Role == cockpit.RoleOut {
				return true
			}
			for _, a := range args {
				if filepath.ToSlash(filepath.Clean(a)) == clean {
					return true
				}
			}
		}
	}
	return false
}

// sayOnCheckedIn signs the words to say about checked-in steps, each a claim of its template about the step (the
// core's say: on git a claim in the registry, on improve the step's record), and says each on a line.
func sayOnCheckedIn(ctx context.Context, c *cockpit.Cockpit, a *checkInAnswer) error {
	for i := range a.WordsOnCheckedIn {
		w := &a.WordsOnCheckedIn[i]
		if w.Status == wordAlready {
			fmt.Printf("%s (%s): already said: %s\n", short(w.Step), w.Command, w.Text)
			continue
		}
		res, err := c.Say(ctx, cockpit.SayRequest{Subject: publisherID(w.Step), Template: w.Template, Fields: map[string]string{"value": w.Text}})
		if err != nil {
			return fmt.Errorf("recorder check-in: %s about %s (%s) was not signed: %w", w.Template, short(w.Step), w.Command, err)
		}
		w.Status, w.Claim = wordSaid, res.ClaimID
		fmt.Printf("said %s about %s (%s), already checked in: %s\n", w.Template, short(w.Step), w.Command, w.Text)
	}
	return nil
}
