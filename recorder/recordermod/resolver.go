package recordermod

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/kton-protocol/kton-cockpit/cockpit"
	"github.com/kton-protocol/kton-cockpit/cockpit/toolcall"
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

// UnknownHinter is optional on a Resolver: what a person can do when neither the registries here nor Record know id,
// said as the end of a sentence that names the id already ("if it was published after …, run …"). It answers from what
// is here and asks no server; "" when it has nothing to say, for example when id is not one of its kind.
type UnknownHinter interface {
	UnknownHint(ctx context.Context, repoRoot, id string) string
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
	f, err := resolveFotonHere(ctx, c, id)
	if err != nil {
		if hint := onOtherBranch(ctx, c, id); hint != "" {
			return nil, fmt.Errorf("%w; %s", err, hint)
		}
		if hint := unknownHint(ctx, c, id); hint != "" {
			return nil, fmt.Errorf("%w; %s", err, hint)
		}
	}
	return f, err
}

// unknownHint is what the backend says about an id nothing here knows; "" when it is known here after all (then
// something else is wrong with it), or could not be looked up.
func unknownHint(ctx context.Context, c *cockpit.Cockpit, id string) string {
	r := currentResolver()
	h, ok := r.(UnknownHinter)
	if !ok {
		return ""
	}
	root, err := repoRoot(ctx, c)
	if err != nil {
		return ""
	}
	if local, err := r.Record(ctx, root, id); err != nil || local != "" {
		return ""
	}
	return strings.TrimSpace(h.UnknownHint(ctx, root, id))
}

// onOtherBranch names where a record this checkout cannot read is: a remote branch already fetched that holds it
// in its registry (git cat-file, no network), and the command that makes that branch readable here. "" when
// none holds it. It runs nothing.
func onOtherBranch(ctx context.Context, c *cockpit.Cockpit, id string) string {
	hex, ok := strings.CutPrefix(id, "sha256:")
	if !ok || len(hex) != 64 || strings.Trim(hex, "0123456789abcdef") != "" {
		return ""
	}
	cfg, err := c.Config(ctx)
	if err != nil || cfg.RepoRoot == "" || cfg.PlanktonDir == "" {
		return ""
	}
	reg, err := filepath.Rel(cfg.RepoRoot, cfg.PlanktonDir)
	if err != nil || !filepath.IsLocal(reg) {
		return "" // a registry outside the checkout is not on any branch
	}
	obj := filepath.ToSlash(filepath.Join(reg, "objects", "sha256", hex+".json"))
	git := func(args ...string) (string, error) {
		out, err := exec.CommandContext(ctx, "git", append([]string{"-C", cfg.RepoRoot}, args...)...).Output()
		return strings.TrimSpace(string(out)), err
	}
	refs, err := git("for-each-ref", "--format=%(refname:short)%09%(symref)", "refs/remotes")
	if err != nil {
		return ""
	}
	for _, line := range strings.Split(refs, "\n") {
		ref, sym, _ := strings.Cut(line, "\t")
		remote, branch, ok := strings.Cut(ref, "/")
		if !ok || sym != "" || branch == "HEAD" {
			continue // origin/HEAD names another ref
		}
		if _, err := git("cat-file", "-e", ref+":"+obj); err != nil {
			continue
		}
		url, err := git("remote", "get-url", remote)
		if err != nil || url == "" {
			url = remote
		}
		url = toolcall.ShellJoin([]string{url})
		// the branch's name is the colleague's text (git allows $( ) ; | & in it): quoted in the command to paste
		return fmt.Sprintf("it is on branch %s of %s: run `cockpit federation add %s %s --branch %s` (and commit .kton/cockpit.config.json), then check out again",
			branch, remote, toolcall.ShellJoin([]string{strings.ReplaceAll(branch, "/", "-")}), url,
			toolcall.ShellJoin([]string{branch}))
	}
	return ""
}

// resolveFotonHere is the record id names in this checkout's registries, or the one the Resolver names for it.
func resolveFotonHere(ctx context.Context, c *cockpit.Cockpit, id string) (*cockpit.Foton, error) {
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
	if shownID(local) != id { // else the id given is the one shown everywhere: nothing to say
		fmt.Fprintf(os.Stderr, "%s is here as %s\n", short(id), short(local))
	}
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
	// Owner is whose step it is in the backend (improve: who made it); nil when the backend cannot say.
	Owner *StepOwner
	// Reproductions are the reruns of this step the backend keeps (improve: its reproduce child steps).
	Reproductions []Reproduction
	// Reviews are the rounds of the backend's own review of this step (improve: its review), in any order.
	Reviews []ReviewWord
}

// StepOwner is the person a backend's step belongs to. Mine: it is the account signed in here.
type StepOwner struct {
	ID   string
	Name string
	Mine bool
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
// reads them for the story of a record. The recorder asks it by type assertion; git needs none. Story is called from
// several goroutines at once.
type StoryReader interface {
	Story(ctx context.Context, repoRoot, id string) (StepWords, error)
}

// wordsKept is the context key of the answers askOnce keeps, by record.
type wordsKept struct{}

// askOnce is ctx for one command that needs a record's words more than once: stepWords asks the backend for them once,
// also when it did not answer. Not for use by several goroutines.
func askOnce(ctx context.Context) context.Context {
	if ctx.Value(wordsKept{}) != nil {
		return ctx
	}
	return context.WithValue(ctx, wordsKept{}, map[string]*StepWords{})
}

// stepWords asks the registered Resolver for a record's words, when it can read them.
func stepWords(ctx context.Context, root, id string) (StepWords, bool) {
	kept, _ := ctx.Value(wordsKept{}).(map[string]*StepWords)
	if w, ok := kept[id]; ok {
		if w == nil {
			return StepWords{}, false
		}
		return *w, true
	}
	w, ok := readWords(ctx, root, id)
	switch {
	case kept == nil:
	case ok:
		kept[id] = &w
	default:
		kept[id] = nil
	}
	return w, ok
}

// askedAtOnce is how many records the backend is asked about at the same time.
const askedAtOnce = 4

// askAhead gets the words of ids that a ctx of askOnce does not hold yet, several at a time: a backend on a server takes
// seconds for each.
func askAhead(ctx context.Context, root string, ids []string) {
	kept, ok := ctx.Value(wordsKept{}).(map[string]*StepWords)
	if !ok {
		return
	}
	var ask []string
	for _, id := range ids {
		if _, had := kept[id]; id != "" && !had {
			kept[id] = nil
			ask = append(ask, id)
		}
	}
	got := make([]*StepWords, len(ask))
	free := make(chan struct{}, askedAtOnce)
	var all sync.WaitGroup
	for i, id := range ask {
		free <- struct{}{}
		all.Add(1)
		go func() {
			defer func() { <-free; all.Done() }()
			if w, ok := readWords(ctx, root, id); ok {
				got[i] = &w
			}
		}()
	}
	all.Wait()
	for i, id := range ask {
		kept[id] = got[i]
	}
}

func readWords(ctx context.Context, root, id string) (StepWords, bool) {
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
