package raymod

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"path"
	"sort"
	"strings"

	"github.com/gitmick/ktonpkg"

	"github.com/kton-protocol/kton-cockpit/cockpit"
	"github.com/kton-protocol/kton-cockpit/cockpit/executor"
	"github.com/kton-protocol/kton-cockpit/internal/binaries"
	"github.com/kton-protocol/kton-cockpit/internal/config"
)

// A potential from executions that already ran (ADR-006), read from any source (ADR-036 section 3).
//
// Nothing here holds a ray rule of its own: grouping into runs and steps, the candidates and the package come
// from ktonpkg.Propose and ktonpkg.Extract. What lives here is the selection, the cockpit's usual one: from
// the records a source resolves, upstream by lineage, only records that verify against the configured trust
// tiers; and the reader of a verified record as a backend-neutral execution.

// ProposeRequest names the end points of the runs and where they are read from.
type ProposeRequest struct {
	// From is the source: "" or repo, or a name ray.sources lists.
	From string `json:"from,omitempty" jsonschema:"where the runs are read from: repo (the default) or a name ray.sources lists"`
	// Ends are the end points: results (files or hashes) or records (foton ids, or a unique start of one).
	Ends []string `json:"ends" jsonschema:"the end points of the runs: repo files, hashes, or foton ids (a unique start is enough)"`
	// Cut leaves executions out of the ray (foton ids, or a unique start), and what only they lead to.
	Cut []string `json:"cut,omitempty" jsonschema:"optional: executions to leave out (foton ids or a unique start), with what reaches the end points only through them"`
}

// Proposal is what the runs offer: decided nothing.
type Proposal struct {
	From        string            `json:"from"`
	Ends        []string          `json:"ends"`
	Included    []string          `json:"included"` // the verified records the ray is read from
	Proposal    *ktonpkg.Proposal `json:"proposal"`
	Fingerprint string            `json:"proposalFingerprint"`
	Candidates  []Candidate       `json:"candidates"`
	// Endpoints are the runs' end points, hash → the path a record names for it.
	Endpoints  map[string]string   `json:"endpoints,omitempty"`
	Executions []ktonpkg.Execution `json:"executions,omitempty"`
	// UnreadSources are federation sources the walk read past (SPEC §9.8): their runs are not in the proposal.
	UnreadSources []binaries.UnreadSource `json:"unreadSources,omitempty"`
	Raw           string                  `json:"raw"`
}

// Propose proposes a ray from the executions behind the end points (cockpit ray propose). It signs nothing.
func Propose(ctx context.Context, c *cockpit.Cockpit, in ProposeRequest) (*Proposal, error) {
	cfg, err := c.Config(ctx)
	if err != nil {
		return nil, err
	}
	if err := on(cfg); err != nil {
		return nil, err
	}
	ctx, unread := binaries.ReadPast(ctx)
	p, err := propose(ctx, c, cfg, binaries.New(cfg), in, &cockpit.AskFilter{})
	if u := unread(); len(u) > 0 {
		if p != nil {
			p.UnreadSources = u
		}
		err = readPast(err, u)
	}
	return p, err
}

// readPast names, in a refusal over a partial union, each source it did not read (as Ask does).
func readPast(err error, unread []binaries.UnreadSource) error {
	if r, ok := err.(*cockpit.Refusal); ok {
		for _, s := range unread {
			r.Reason += "\n" + cockpit.UnreadLine(s)
		}
	}
	return err
}

// selection is what a walk found: the executions, where each file's bytes are named, and the records.
type selection struct {
	execs []ktonpkg.Execution
	where map[string]string
	ids   []string
	src   RaySource
}

func propose(ctx context.Context, c *cockpit.Cockpit, cfg *config.Config, r binaries.Reader, in ProposeRequest, filter *cockpit.AskFilter) (*Proposal, error) {
	sel, err := selectExecutions(ctx, c, cfg, r, in, filter)
	if err != nil {
		return nil, err
	}
	p, err := ktonpkg.Propose(sel.execs)
	if err != nil {
		return nil, cockpit.Refuse("ray.propose", "SPEC §12.11", "%v", err)
	}
	endpoints := map[string]string{}
	for _, ru := range p.Runs {
		for _, e := range ru.Endpoints {
			endpoints[e] = sel.where[e]
		}
	}
	fp := proposalFingerprint(p)
	out := &Proposal{From: fromName(in.From), Ends: in.Ends, Included: sel.ids, Proposal: p, Fingerprint: fp,
		Candidates: Candidates(p), Endpoints: endpoints, Executions: sel.execs,
		Raw: fmt.Sprintf("%d run(s), %d step(s), %d file candidate(s), %d parameter candidate(s), %d conflict(s), %d ambiguous input(s); proposal %s",
			len(p.Runs), len(p.Steps), len(p.Files), len(p.Params), len(p.Conflicts), len(p.Ambiguous), fp)}
	return out, nil
}

func fromName(from string) string {
	if from == "" {
		return repoSource
	}
	return from
}

// selectExecutions resolves the end points through the source and walks upstream from their records by
// lineage, keeping only records that verify against the trust tiers (and pass filter), then reads each as an
// execution. A record that does not verify never reaches the proposal.
func selectExecutions(ctx context.Context, c *cockpit.Cockpit, cfg *config.Config, r binaries.Reader, in ProposeRequest,
	filter *cockpit.AskFilter) (*selection, error) {
	if len(in.Ends) == 0 {
		return nil, cockpit.Refuse("argument", "", "a ray needs at least one end point")
	}
	src, err := openSource(c, cfg, in.From)
	if err != nil {
		return nil, err
	}
	seen := map[string]bool{}
	var ids []string
	add := func(id string) {
		if !seen[id] {
			seen[id] = true
			ids = append(ids, id)
		}
	}
	endpoints := map[string]bool{}
	recs := map[string]*binaries.FotonDetail{}
	for _, end := range in.Ends {
		resolved, err := src.Resolve(ctx, []string{end})
		if err != nil {
			return nil, err
		}
		any := false
		for _, rid := range resolved {
			rec, err := r.FotonByID(ctx, rid)
			if err != nil {
				return nil, cockpit.Refuse("kernel", "", "%v", err)
			}
			ok, err := verified(ctx, cfg, r, rec, filter)
			if err != nil {
				return nil, err
			}
			if !ok {
				continue
			}
			any = true
			add(rid)
			recs[rid] = rec
			for _, o := range rec.Outputs {
				endpoints[o.Hash] = true
			}
			for _, f := range rec.Inputs {
				up, err := cockpit.AskLineage(ctx, cfg, r, cockpit.AskRequest{Query: "lineage", Ref: f.Hash}, filter)
				if err != nil {
					return nil, err
				}
				for _, id := range up.Included {
					add(id)
				}
			}
		}
		if !any {
			return nil, cockpit.Refuse("ray.empty", "SPEC §12.11",
				"nothing verified leads to %s — a ray is extracted only from records that verify against a configured trust tier", end)
		}
	}
	sort.Strings(ids)
	for _, id := range ids {
		if recs[id] != nil {
			continue
		}
		rec, err := r.FotonByID(ctx, id)
		if err != nil {
			return nil, cockpit.Refuse("kernel", "", "%v", err)
		}
		recs[id] = rec
	}
	if len(in.Cut) > 0 {
		if ids, err = cutLineage(ids, recs, endpoints, in.Cut); err != nil {
			return nil, cockpit.Refuse("argument", "SPEC §12.11", "%v", err)
		}
	}
	sel := &selection{where: map[string]string{}, ids: ids, src: src}
	for _, id := range ids {
		rec := recs[id]
		e, err := readExecution(cockpit.RecordOf(rec), cfg.Raw.Execution.Entrypoint)
		if err != nil {
			return nil, err
		}
		for _, f := range append(append([]binaries.FotonFile{}, rec.Inputs...), rec.Outputs...) {
			sel.where[f.Hash] = f.Path
		}
		sel.execs = append(sel.execs, e)
	}
	return sel, nil
}

// verified reports whether rec verifies against the trust tiers and passes filter: lineage's own path, asked
// of the record's first output, includes it then.
func verified(ctx context.Context, cfg *config.Config, r binaries.Reader, rec *binaries.FotonDetail, filter *cockpit.AskFilter) (bool, error) {
	if len(rec.Outputs) == 0 {
		return false, nil
	}
	out, err := cockpit.AskLineage(ctx, cfg, r, cockpit.AskRequest{Query: "producer", Ref: rec.Outputs[0].Hash}, filter)
	if err != nil {
		return false, err
	}
	for _, id := range out.Included {
		if id == rec.ID {
			return true, nil
		}
	}
	return false, nil
}

// ownForm names the module's own reader, form (a): the person's call.
const ownForm = "call"

// readExecution reads a verified record as an execution: with the module's own reader where the record is the
// person's call (form (a)), otherwise with the first registered RecordForm that takes it. A record no reader
// takes is refused ray.form, naming it.
func readExecution(rec *cockpit.Record, entrypoint string) (ktonpkg.Execution, error) {
	if !strings.Contains(rec.Cmd, toolFormMark) {
		e, err := executionOf(rec, entrypoint)
		if err != nil {
			return e, cockpit.Refuse("ray.adapter", "SPEC §12.11", "%v", err)
		}
		return e, nil
	}
	for _, read := range registeredForms() {
		e, ok, err := read(rec)
		if err != nil {
			return e, cockpit.Refuse("ray.form", "SPEC §12.11", "%s: %v", rec.ID, err)
		}
		if ok {
			return e, nil
		}
	}
	return ktonpkg.Execution{}, cockpit.Refuse("ray.form", "SPEC §12.11",
		"%s is recorded in a form no reader in this build takes (the tool's form, %s): cockpit-improve brings its reader", rec.ID, toolFormMark)
}

// toolFormMark marks form (b), the tool's form: its command line names the command file as this word.
const toolFormMark = "<command-file>"

// executionOf reads a recorded foton as an execution. What it concludes are facts of the record,
// not guesses:
//
//   - A command `cd <dir> && …` ran in <dir>; otherwise it ran at the repository root.
//   - A slot is a path relative to where the command ran.
//   - The command file is the first word of the command line that is exactly an input slot, because
//     a program is named before its arguments.
//   - The step name is the last element of the working directory. It is a name, not a meaning.
//   - With an entrypoint configured (execution.entrypoint), the command line takes a package's form:
//     the image from the foton's envRef as the first line, and the entrypoint dropped, because the
//     tool supplies it. A command line that does not start with that entrypoint is refused rather
//     than turned into something else.
//   - A record whose envRef is host:<name> ran on a machine, not in an image (ADR-028): there is no
//     image for a first line, so its command line is kept as it ran, interpreter first, and the step
//     names no image. It runs again under an executor that needs none.
//
// A limit: the command line is split at spaces, so quoting is not understood.
func executionOf(rec *cockpit.Record, entrypoint string) (ktonpkg.Execution, error) {
	dir, rest := "", rec.Cmd
	if strings.HasPrefix(rest, "cd ") {
		if d, after, ok := strings.Cut(strings.TrimPrefix(rest, "cd "), " && "); ok {
			dir, rest = d, after
		}
	}
	slot := func(p string) string {
		if dir != "" && strings.HasPrefix(p, dir+"/") {
			return strings.TrimPrefix(p, dir+"/")
		}
		return p
	}
	e := ktonpkg.Execution{ID: rec.ID, Command: strings.Fields(rest), Environment: rec.EnvRef}
	if dir != "" {
		e.Name = path.Base(dir)
	}
	inSlots := map[string]bool{}
	for _, f := range rec.Inputs {
		e.Inputs = append(e.Inputs, ktonpkg.ExecFile{Slot: slot(f.Path), Hash: f.Hash})
		inSlots[slot(f.Path)] = true
	}
	for _, f := range rec.Outputs {
		e.Outputs = append(e.Outputs, ktonpkg.ExecFile{Slot: slot(f.Path), Hash: f.Hash})
	}
	for _, tok := range e.Command {
		if inSlots[tok] {
			e.CommandFile = tok
			break
		}
	}
	if entrypoint != "" && !strings.HasPrefix(rec.EnvRef, executor.HostPrefix) {
		if len(e.Command) == 0 || e.Command[0] != entrypoint {
			return e, fmt.Errorf("%s: the command line %q does not start with the tool's entrypoint %s", rec.ID, rest, entrypoint)
		}
		if rec.EnvRef == "" {
			return e, fmt.Errorf("%s: no envRef, so there is no image for the package's first line", rec.ID)
		}
		img := strings.TrimPrefix(strings.TrimPrefix(rec.EnvRef, "oci://"), "docker.io/")
		e.Command = append([]string{img}, e.Command[1:]...)
	}
	return e, nil
}

// cutLineage leaves the cut executions out of ids, and every execution that reaches the endpoints only
// through them: what remains is what the endpoints' bytes lead back to without passing a cut one. A cut
// names a foton id or a unique prefix of one among ids; one that names none, or several, is refused.
func cutLineage(ids []string, recs map[string]*binaries.FotonDetail, endpoints map[string]bool, cut []string) ([]string, error) {
	gone := map[string]bool{}
	for _, c := range cut {
		c = strings.TrimSpace(c)
		var hit []string
		for _, id := range ids {
			if id == c || strings.HasPrefix(id, c) || strings.HasPrefix(strings.TrimPrefix(id, "sha256:"), c) {
				hit = append(hit, id)
			}
		}
		switch len(hit) {
		case 0:
			return nil, fmt.Errorf("cut %s names no execution of this ray", c)
		case 1:
			gone[hit[0]] = true
		default:
			return nil, fmt.Errorf("cut %s names %d executions of this ray: give more of the id", c, len(hit))
		}
	}
	// Walk back from the endpoints by bytes: an execution stays when one of its outputs is an endpoint
	// or an input of an execution that stays, and it is not cut.
	wanted := map[string]bool{}
	for h := range endpoints {
		wanted[h] = true
	}
	keep := map[string]bool{}
	for changed := true; changed; {
		changed = false
		for _, id := range ids {
			if keep[id] || gone[id] {
				continue
			}
			for _, o := range recs[id].Outputs {
				if wanted[o.Hash] {
					keep[id], changed = true, true
					for _, in := range recs[id].Inputs {
						wanted[in.Hash] = true
					}
					break
				}
			}
		}
	}
	var out []string
	for _, id := range ids {
		if keep[id] {
			out = append(out, id)
		}
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("the cut leaves nothing that leads to the endpoints")
	}
	return out, nil
}

// ---- numbered candidates ---------------------------------------------------------------------------

// Candidate is one numbered choice a proposal offers: a file that could become a hole, or a place
// on a command line that could become a parameter. propose prints the numbers, extract takes them
// (--hole NAME=N, --param NAME=N); both number from this one function over the same proposal,
// which is recomputed from the same results and so comes out the same.
type Candidate struct {
	N        int               `json:"n"`
	Kind     string            `json:"kind"` // "file" or "param"
	Step     string            `json:"step"`
	Slot     string            `json:"slot,omitempty"`
	Position int               `json:"position,omitempty"`
	Values   map[string]string `json:"values"` // run -> hash or value
}

// Candidates numbers what a proposal offers: files first (the command files excluded — code is not a
// hole), then parameters, each in the proposal's order.
func Candidates(p *ktonpkg.Proposal) []Candidate {
	var out []Candidate
	for _, f := range p.Files {
		if f.CommandFile {
			continue
		}
		out = append(out, Candidate{N: len(out) + 1, Kind: "file", Step: f.Step, Slot: f.Slot, Values: f.Hashes})
	}
	for _, pc := range p.Params {
		out = append(out, Candidate{N: len(out) + 1, Kind: "param", Step: pc.Step, Position: pc.Position, Values: pc.Values})
	}
	return out
}

// Pick names a numbered candidate: --hole NAME=N or --param NAME=N.
type Pick struct {
	Name   string `json:"name"`
	Kind   string `json:"kind"` // "hole" or "param"
	Number int    `json:"number"`
}

// resolvePicks turns numbered picks into the choice's holes and parameters.
func resolvePicks(p *ktonpkg.Proposal, picks []Pick, ch *ktonpkg.Choice) error {
	cands := Candidates(p)
	for _, pk := range picks {
		if pk.Number < 1 || pk.Number > len(cands) {
			return fmt.Errorf("%s=%d: the proposal has candidates 1 to %d", pk.Name, pk.Number, len(cands))
		}
		c := cands[pk.Number-1]
		switch {
		case pk.Kind == "hole" && c.Kind == "file":
			ch.Holes = append(ch.Holes, ktonpkg.HoleChoice{Name: pk.Name, Step: c.Step, Slot: c.Slot})
		case pk.Kind == "param" && c.Kind == "param":
			ch.Params = append(ch.Params, ktonpkg.ParamChoice{Name: pk.Name, Step: c.Step, Position: c.Position})
		case pk.Kind == "hole":
			return fmt.Errorf("--hole %s=%d: candidate %d is a place on a command line — use --param", pk.Name, pk.Number, pk.Number)
		default:
			return fmt.Errorf("--param %s=%d: candidate %d is a file — use --hole", pk.Name, pk.Number, pk.Number)
		}
	}
	return nil
}

// proposalFingerprint names a proposal's numbered candidate list: the numbers of extract's picks refer to
// it, so the same list gives the same fingerprint and any change in it another one.
func proposalFingerprint(p *ktonpkg.Proposal) string {
	b, _ := json.Marshal(Candidates(p))
	h := sha256.Sum256(b)
	return hex.EncodeToString(h[:8])
}

// picksMatchProposal holds numbered picks to the proposal they were read from: without its fingerprint
// they are refused (proposal.unpinned), and against another proposal too (proposal.changed), since the
// same number would name another candidate there (kton-review C1 on #289).
func picksMatchProposal(prop *ktonpkg.Proposal, picks []Pick, given string) error {
	if len(picks) == 0 {
		return nil
	}
	// Neither refusal names the fingerprint extract computed: after a forgotten --cut it is the wrong
	// proposal's, and pasting it would bind the wrong candidate again (kton-review on #289).
	switch {
	case given == "":
		return cockpit.Refuse("proposal.unpinned", "SPEC §12.11",
			"numbered picks need the proposal they were read from: give the --proposal fingerprint propose printed for that list (propose again, with the same --cut, if you do not have it)")
	case given != proposalFingerprint(prop):
		return cockpit.Refuse("proposal.changed", "SPEC §12.11",
			"the candidates and their numbers are not the ones of proposal %s (another --cut, or the records moved): propose again, with the --cut you mean, and pick from that list", given)
	}
	return nil
}
