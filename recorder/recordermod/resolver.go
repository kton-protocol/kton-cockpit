package recordermod

import (
	"context"
	"fmt"
	"os"
	"sync"
	"time"

	"github.com/kton-protocol/kton-cockpit/cockpit"
)

// Resolver is what a backend adds to the check-out verbs when the backend keeps its own steps: the
// improve steps store, where the person who checks out holds a record rebuilt from the publisher's step,
// under an id of its own. A binary that links a backend sets one with SetResolver; the git backend needs
// none, there the foton is the step.
type Resolver interface {
	// Record is this repository's record for id when id names it another way: the publisher's foton, or
	// the backend's step. It answers "" when it knows no such record.
	Record(ctx context.Context, repoRoot, id string) (string, error)
	// Step names the backend's step a record was made from, and the step's tree; both "" when the
	// record has none.
	Step(ctx context.Context, repoRoot, id string) (step, tree string, err error)
}

var resolver struct {
	sync.Mutex
	r Resolver
}

// SetResolver registers the backend's Resolver for the recorder verbs (call it from an init).
func SetResolver(r Resolver) {
	resolver.Lock()
	defer resolver.Unlock()
	resolver.r = r
}

func currentResolver() Resolver {
	resolver.Lock()
	defer resolver.Unlock()
	return resolver.r
}

// resolveFoton reads the foton id names. When this repository holds no foton by that id, the backend's
// Resolver is asked for the record it is here as, and the line saying so goes to stderr.
func resolveFoton(ctx context.Context, c *cockpit.Cockpit, id string) (*cockpit.Foton, error) {
	f, err := fotonOf(ctx, c, id)
	if err == nil {
		return f, nil
	}
	r := currentResolver()
	if r == nil {
		return f, err
	}
	root, rerr := repoRoot(ctx, c)
	if rerr != nil {
		return f, err
	}
	local, rerr := r.Record(ctx, root, id)
	if rerr != nil {
		return nil, fmt.Errorf("%w (and looking it up in the backend failed: %v)", err, rerr)
	}
	if local == "" || local == id {
		return f, err
	}
	fmt.Fprintf(os.Stderr, "%s is here as %s\n", short(id), short(local))
	return fotonOf(ctx, c, local)
}

// resolveID is the id this repository holds for id: itself, or the record the Resolver names.
func resolveID(ctx context.Context, c *cockpit.Cockpit, id string) string {
	r := currentResolver()
	if r == nil {
		return id
	}
	if _, err := c.Foton(ctx, id); err == nil {
		return id
	}
	root, err := repoRoot(ctx, c)
	if err != nil {
		return id
	}
	if local, err := r.Record(ctx, root, id); err == nil && local != "" {
		return local
	}
	return id
}

// stepOf is the step and tree a manifest line names for a version: the backend's, or, in git, the foton
// itself and no tree.
func stepOf(ctx context.Context, root, version string) (step, tree string) {
	if r := currentResolver(); r != nil {
		if s, t, err := r.Step(ctx, root, version); err == nil && s != "" {
			return s, t
		}
	}
	return version, ""
}

// StepWords are what a backend keeps on its step for the story: the person's description and rationale,
// what the step is based on (the parent step's record here if known, else the publisher's foton), and the
// foton the step was published as (the publisher's id, when this record was rebuilt under another).
type StepWords struct {
	Description string
	Rationale   string
	BasedOn     string
	Published   string
	// Reproductions are the reruns of this step the backend keeps (improve: its reproduce child steps).
	Reproductions []Reproduction
	// Reviews are the rounds of the backend's own review of this step (improve: its review), in any order.
	Reviews []ReviewWord
}

// Reproduction is one rerun of a step and what it gave, in reproduce's words.
type Reproduction struct {
	When    time.Time `json:"when"`
	By      string    `json:"by,omitempty"`      // who ran it
	Result  string    `json:"result"`            // same | differs | could-not-run
	Differs []string  `json:"differs,omitempty"` // the files whose bytes differ
	Record  string    `json:"record,omitempty"`  // the rerun's record: the reproduce step, or its foton
	// Claim is the reproduces or differs claim this is (git: signed about the step); empty for the backend's
	// own word. Level is a reproduces claim's level.
	Claim string `json:"claim,omitempty"`
	Level string `json:"level,omitempty"`
}

// StoryReader is optional on a Resolver: a backend that keeps a step's words on the step itself (improve)
// reads them for the story of a record. The recorder asks it by type assertion; git needs none.
type StoryReader interface {
	Story(ctx context.Context, repoRoot, id string) (StepWords, error)
}

// stepWords asks the registered Resolver for a record's words, when it can read them.
func stepWords(ctx context.Context, root, id string) (StepWords, bool) {
	sr, ok := currentResolver().(StoryReader)
	if !ok {
		return StepWords{}, false
	}
	w, err := sr.Story(ctx, root, id)
	if err != nil {
		return StepWords{}, false
	}
	return w, true
}
