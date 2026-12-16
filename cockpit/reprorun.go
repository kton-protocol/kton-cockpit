package cockpit

// reprorun.go is a run folder made from somebody's record (`cockpit run new <slug> --from sha256:<foton>`)
// turned into the reproduces claim it can make: their record from the folder's RUN.md, this run's own
// record, and an output whose bytes both name (ReproducesFromRun, SPEC §8.2). The command line's
// `say reproduces <folder>` and a module (a recorder's `reproduce --sign`) call the same function.

import (
	"bufio"
	"context"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"strings"

	"github.com/kton-protocol/kton-cockpit/internal/binaries"
	"github.com/kton-protocol/kton-cockpit/internal/config"
)

// ReproducesLine starts the line of a run folder's RUN.md that names the record the folder reproduces;
// `run new --from` writes it.
const ReproducesLine = "Reproduces: "

// RunReproduces is the record the RUN.md at runMD names as the one its run folder reproduces, "" when it
// names none or cannot be read.
func RunReproduces(runMD string) string {
	fh, err := os.Open(runMD)
	if err != nil {
		return ""
	}
	defer fh.Close()
	sc := bufio.NewScanner(fh)
	for sc.Scan() {
		if v, ok := strings.CutPrefix(sc.Text(), ReproducesLine); ok && strings.HasPrefix(v, "sha256:") {
			return strings.TrimSpace(v)
		}
	}
	return ""
}

// runsDir is where run folders live, relative to the repository root: runs.dir, by default work/ (ADR-016).
func runsDir(cfg *config.Config) string {
	if cfg.Raw.Runs.Dir != "" {
		return filepath.ToSlash(filepath.Clean(cfg.Raw.Runs.Dir))
	}
	return config.DefaultRunsDir
}

// runFolder is runDir (absolute, or relative to the repository root) as a repo-relative slash path, refused
// with argument when it is outside the repository.
func runFolder(cfg *config.Config, runDir string) (string, error) {
	abs := runDir
	if !filepath.IsAbs(abs) {
		abs = filepath.Join(cfg.RepoRoot, abs)
	}
	rel, err := filepath.Rel(cfg.RepoRoot, filepath.Clean(abs))
	if err != nil || rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) || filepath.IsAbs(rel) {
		return "", Refuse("argument", "", "%s is not a run folder inside this repository (%s)", runDir, cfg.RepoRoot)
	}
	return filepath.ToSlash(rel), nil
}

// RunFoton is the record a run folder's `cockpit run` made: a verified producer of what is in its out/
// whose command ran in that folder. runDir is absolute or relative to the repository root, and inside it
// (argument otherwise). A folder that has not run, or whose outputs no record of its own run made, is
// run.unrecorded.
func (c *Cockpit) RunFoton(ctx context.Context, runDir string) (string, error) {
	cfg, err := c.Config(ctx)
	if err != nil {
		return "", err
	}
	rel, err := runFolder(cfg, runDir)
	if err != nil {
		return "", err
	}
	return c.runFoton(ctx, cfg, rel)
}

func (c *Cockpit) runFoton(ctx context.Context, cfg *config.Config, rel string) (string, error) {
	slug := strings.TrimPrefix(rel, runsDir(cfg)+"/")
	outs, _ := filesUnder(cfg.RepoRoot, rel+"/out")
	if len(outs) == 0 {
		return "", Refuse("run.unrecorded", "", "%s has not run yet (out/ is empty): cockpit run %s", rel, slug)
	}
	ans, err := c.Ask(ctx, AskRequest{Query: "producer", Ref: outs[0]})
	if err != nil {
		return "", err
	}
	r := c.reader(cfg)
	for _, id := range ans.Included {
		if rec, err := r.FotonByID(ctx, id); err == nil && strings.HasPrefix(rec.Cmd, "cd "+rel+" && ") {
			return id, nil
		}
	}
	return "", Refuse("run.unrecorded", "", "%s has outputs but no record of its own run made them — run it: cockpit run %s", rel, slug)
}

// ReproducesFromRunResult is a reproduces claim filled from a run folder, not yet said.
type ReproducesFromRunResult struct {
	// Say is the claim to give Say: template reproduces, Subject their record, SubjectOutputHash the bytes
	// both records name, ReproducedOutput this run's output with those bytes, ReproducedFotonID this run's
	// record. The caller may set the rest (As, Scope, Via, …) before saying it.
	Say SayRequest `json:"say"`
	// Line says it for a person: (<folder> reproduces <their id>: <output> has the bytes of its <output>), or
	// with Differs (<folder> does not reproduce <their id>: <output> has other bytes than its <output>).
	Line string `json:"line"`
	// Differs says no output of this run has bytes their record names: Say is filled for the output of this
	// run with the name of one of theirs, and saying it signs a differs claim (ADR-037 section 4). Set only
	// where the repository admits a differs template; elsewhere such a run is reproduces.nomatch.
	Differs bool `json:"differs,omitempty"`
}

// ReproducesFromRun fills a reproduces claim from a run folder made from somebody's record (`run new --from`):
// their record from the folder's RUN.md, this run's record (RunFoton), and an output of this run whose bytes
// their record names. It signs nothing: the caller gives Say to Say, which measures the level (SPEC §8.2).
//
// runDir is absolute or relative to the repository root. Refused with argument for a sha256 id (it takes the
// run folder, not a record) or a folder outside the repository, reproduces.norecord when RUN.md names no
// record, run.unrecorded when the folder has no record of its own run, foton.unknown when a record cannot be
// read, and reproduces.nomatch when no output of this run has bytes their record names, unless the repository
// admits a differs template and an output of this run has the name of one of theirs: then the claim is filled
// for those two, Differs set, and Say signs the difference.
func (c *Cockpit) ReproducesFromRun(ctx context.Context, runDir string) (*ReproducesFromRunResult, error) {
	if strings.HasPrefix(runDir, "sha256:") {
		return nil, Refuse("argument", "SPEC §8.2", "say reproduces takes the run folder that reproduced it (work/<slug>, made with run new --from %s);\n"+
			"  for anything else use the JSON form: cockpit say --help", runDir)
	}
	cfg, err := c.Config(ctx)
	if err != nil {
		return nil, err
	}
	rel, err := runFolder(cfg, runDir)
	if err != nil {
		return nil, err
	}
	theirs := RunReproduces(filepath.Join(cfg.RepoRoot, filepath.FromSlash(rel), "RUN.md"))
	if theirs == "" {
		return nil, Refuse("reproduces.norecord", "SPEC §8.2", "%s was not made from a record (its RUN.md names none) — make one with: cockpit run new <slug> --from sha256:<record>", rel)
	}
	mine, err := c.runFoton(ctx, cfg, rel)
	if err != nil {
		return nil, err
	}
	r := c.reader(cfg)
	their, err := r.FotonByID(ctx, theirs)
	if err != nil {
		return nil, fotonReadRefusal(err)
	}
	my, err := r.FotonByID(ctx, mine)
	if err != nil {
		return nil, fotonReadRefusal(err)
	}
	for _, o := range their.Outputs {
		for _, m := range my.Outputs {
			if o.Hash == m.Hash {
				return &ReproducesFromRunResult{
					Say: SayRequest{Template: "reproduces", Subject: theirs, SubjectOutputHash: o.Hash,
						ReproducedOutput: m.Path, ReproducedFotonID: mine},
					Line: fmt.Sprintf("(%s reproduces %s: %s has the bytes of its %s)", rel, theirs, m.Path, o.Path),
				}, nil
			}
		}
	}
	// No output has their bytes. Where the repository admits a differs template, the claim is filled for
	// the output of this run with the name of theirs, and Say, comparing them, signs the difference
	// (ADR-037 section 4); otherwise there is nothing to claim.
	if differsUsable(binaries.New(cfg)) {
		for _, o := range their.Outputs {
			for _, m := range my.Outputs {
				if path.Base(m.Path) == path.Base(o.Path) {
					return &ReproducesFromRunResult{
						Say: SayRequest{Template: "reproduces", Subject: theirs, SubjectOutputHash: o.Hash,
							ReproducedOutput: m.Path, ReproducedFotonID: mine},
						Line:    fmt.Sprintf("(%s does not reproduce %s: %s has other bytes than its %s)", rel, theirs, m.Path, o.Path),
						Differs: true,
					}, nil
				}
			}
		}
	}
	return nil, Refuse("reproduces.nomatch", "SPEC §8.2", "%s did not produce the bytes %s records — nothing to claim", rel, theirs)
}

func fotonReadRefusal(err error) error {
	if strings.Contains(err.Error(), "no foton") {
		return Refuse("foton.unknown", "SPEC §12.3", "%v", err)
	}
	return Refuse("kernel", "", "%v", err)
}
