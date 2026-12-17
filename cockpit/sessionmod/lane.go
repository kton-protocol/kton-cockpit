package sessionmod

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"sort"
	"strings"

	"github.com/kton-protocol/kton-cockpit/cockpit"
	"github.com/kton-protocol/kton-cockpit/internal/config"
)

// Lane claims (ADR-035 section 2, MH's decision 1 of 15.12.): a lane is a signed lane@1 claim naming its session,
// key, branch, listen rules and areas. The module reads it only where config.json says where to ask ("lanes": a
// repository with lane@1 admitted); without that pointer, or with no current claim for a session, the session
// runs from config.json exactly as before. The module never names the lane predicate (PRINCIPLES.md 4): it asks
// lane@1's named queries through the cockpit's Go API, as any package query is asked, so only claims a key of that
// repository's trust tiers signed are ever read (the queries need nk:signer, which only a trusted key gives).
//
// Precedence (ADR-035 section 2): the claim says what the lane is (session, key, branch, rules, areas, state); the
// config says how this machine runs it (folder, tmux, program session ids, env). Where both say something, the
// claim wins: its areas over a tree node's attrs.areas, its branch over whatever the folder has checked out (start
// refuses, never checks out, point 2). When the claims can't be read, start and wake refuse (point 5: no fallback
// to config.json, so a lane never runs unsigned); two current claims for one session are not picked from (lane@1's
// lane query: "the reader does not pick"), so start and wake refuse too.
//
// Only the lead tier counts (MH 16.12.): config.json's "lanesTier" names it, the module binds it as lane@1's
// $TIER, and a claim another trusted tier signed is ignored (the session runs as if no claim named it) and
// reported by session lanes. ADR-035 fixes no lead tier (section 4: no fixed lead), so "lanes" without
// "lanesTier" is not guessed at: start and wake refuse with session.lane, naming the missing field.

// LaneClaim is one current lane claim, as lane@1's lane and lanes queries answer it.
type LaneClaim struct {
	Lane    string   `json:"lane"`
	Session string   `json:"session"`
	Key     string   `json:"key"`
	Branch  string   `json:"branch"`
	Rules   string   `json:"rules,omitempty"` // the scope holding its listen rules
	Areas   []string `json:"areas"`
	State   string   `json:"state"` // open or closed
	Claim   string   `json:"claim"`
	Signer  string   `json:"signer"`
	By      string   `json:"by,omitempty"`   // the signer's label in the reader's trust configuration
	Tier    string   `json:"tier,omitempty"` // the signer's tier
	When    string   `json:"when"`
}

// LaneReader asks one of lane@1's named queries in the repository dir with plain bindings and gives its rows. The
// query is named qualified by its package, <package>/<name> (laneQuery), never by its plain name alone.
type LaneReader func(ctx context.Context, dir, query string, bind map[string]string) ([]map[string]string, error)

// lanePackage is lane@1's package name, which qualifies its queries: another admitted package may bring a query of
// the same plain name (lanes-vocabulary@9 brings a lanes), and the plain name then means neither of them
// (query.collision) or, with lane@1 not admitted, the other package's.
const lanePackage = "lane"

// laneQuery is lane@1's query name qualified by its package, the cockpit's qualified form <package>/<name>.
func laneQuery(name string) string { return lanePackage + "/" + name }

// askLanes is the LaneReader of the command line: the cockpit's ask, query sparql by name. The cockpit offers a
// package's query as <package>/<name> where another admitted source brings the same name, and by the plain name
// only where none does; so a qualified name it does not know (query.unknown) is asked once more by its plain
// name, and that answer is read only when it says it came from the package the qualified name names.
func askLanes(ctx context.Context, dir, query string, bind map[string]string) ([]map[string]string, error) {
	// COCKPIT_REPO_DIR replaces the folder the cockpit starts from (SPEC §5.1): another repository's claims
	// would be read as this instance's lanes (as serve refuses it, cockpit/cli/serve.go)
	if env := os.Getenv("COCKPIT_REPO_DIR"); env != "" && !samePath(env, dir) {
		return nil, fmt.Errorf("COCKPIT_REPO_DIR is %s, but config.json's lanes names %s: unset it for the session module", env, dir)
	}
	pkg, plain, qualified := strings.Cut(query, "/")
	if !qualified {
		return nil, fmt.Errorf("query %s is not qualified by its package: lane@1's queries are asked as %s", query, laneQuery(query))
	}
	c := cockpit.New(cockpit.Start{Dir: dir})
	res, err := c.Ask(ctx, cockpit.AskRequest{Query: "sparql", Name: query, Bind: bind})
	var ref *cockpit.Refusal
	if errors.As(err, &ref) && ref.Code == "query.unknown" {
		res, err = c.Ask(ctx, cockpit.AskRequest{Query: "sparql", Name: plain, Bind: bind})
		if err == nil && (res.Sparql == nil || !strings.HasPrefix(res.Sparql.From, pkg+" (")) {
			from := "no package's"
			if res.Sparql != nil && res.Sparql.From != "" {
				from = res.Sparql.From + "'s"
			}
			return nil, fmt.Errorf("query.unknown: no admitted package %s brings the query %s; the query %s is %s", pkg, query, plain, from)
		}
	}
	if errors.As(err, &ref) && ref.Code != "" {
		return nil, fmt.Errorf("%s: %w", ref.Code, err) // the code says why (module.absent, query.unknown, …)
	}
	if err != nil {
		return nil, err
	}
	if res.Sparql == nil {
		return nil, fmt.Errorf("query %s gave no rows", query)
	}
	if res.Sparql.Truncated {
		return nil, fmt.Errorf("query %s stopped at %d rows", query, res.Sparql.Limit)
	}
	return res.Sparql.Rows, nil
}

func samePath(a, b string) bool {
	abs := func(p string) string {
		if q, err := filepath.Abs(p); err == nil {
			p = q
		}
		if q, err := filepath.EvalSymlinks(p); err == nil {
			p = q
		}
		return p
	}
	return abs(a) == abs(b)
}

// lanesDir is the repository whose lane claims the instance reads, "" when config.json names none. A relative
// path is the home's.
func (h *Host) lanesDir() string {
	d := h.Config.Lanes
	if d == "" || filepath.IsAbs(d) {
		return d
	}
	return filepath.Join(h.Home, d)
}

func (h *Host) readLanes(query string, bind map[string]string) ([]LaneClaim, error) {
	if h.Config.LanesTier == "" {
		return nil, fmt.Errorf(`session.lane: %s/config.json names "lanes" but no "lanesTier", the lead's tier whose lane claims alone count (MH 16.12.); ADR-035 fixes none, so no claim is read and nothing starts or wakes from config.json instead`, h.Home)
	}
	read := h.lanes
	if read == nil {
		read = askLanes
	}
	rows, err := read(context.Background(), h.lanesDir(), query, bind)
	if err != nil {
		return nil, fmt.Errorf("session.lane: the lane claims in %s can't be read, so nothing starts or wakes from config.json instead (ADR-035 section 2, point 5): %w", h.lanesDir(), err)
	}
	out := make([]LaneClaim, 0, len(rows))
	for _, r := range rows {
		out = append(out, LaneClaim{Lane: r["lane"], Session: r["session"], Key: r["key"], Branch: r["branch"],
			Rules: r["rules"], Areas: splitAreas(r["areas"]), State: r["state"], Claim: r["c"], Signer: r["s"],
			By: r["by"], Tier: r["byTier"], When: r["when"]})
	}
	return out, nil
}

// splitAreas is lane@1's areas: split at commas, spaces around a name ignored.
func splitAreas(s string) []string {
	out := []string{}
	for _, a := range strings.Split(s, ",") {
		if a = strings.TrimSpace(a); a != "" {
			out = append(out, a)
		}
	}
	return out
}

// laneOf is the current lane claim of a session, read now (never cached): nil when config.json names no lanes
// repository or no claim a key of the lead tier signed names the session (lane@1's $TIER bound to lanesTier: a
// claim another tier signed is not even answered).
func (h *Host) laneOf(name string) (*LaneClaim, error) {
	if h.Config.Lanes == "" {
		return nil, nil
	}
	l, err := h.readLanes(laneQuery("lane"), map[string]string{"SESSION": name, "TIER": h.Config.LanesTier})
	if err != nil {
		return nil, err
	}
	switch len(l) {
	case 0:
		return nil, nil
	case 1:
		return &l[0], nil
	}
	return nil, fmt.Errorf("session.lane: %s", ambiguous(l))
}

func ambiguous(l []LaneClaim) string {
	var ids []string
	for _, c := range l {
		ids = append(ids, c.Claim)
	}
	return fmt.Sprintf("%d current lane claims name session %q (%s): the module does not pick one, so it does not start or wake", len(l), l[0].Session, strings.Join(ids, ", "))
}

// laneGate is what a session's lane claim says about running it now: refused while the claims can't be read,
// when two claims name it, when its lane is closed (session.closed), and, when it is to start, when its folder
// is not on the lane's branch (session.branch; the module never checks out). A session no claim names passes.
func (h *Host) laneGate(name string, starting bool) (*LaneClaim, error) {
	lc, err := h.laneOf(name)
	if err != nil || lc == nil {
		return nil, err
	}
	if lc.State == "closed" {
		return lc, fmt.Errorf("session.closed: %s's lane %s is closed (claim %s)", name, lc.Lane, lc.Claim)
	}
	if starting {
		s, err := h.session(name)
		if err != nil {
			return lc, err
		}
		if b := checkedOut(s.Dir); b != lc.Branch {
			return lc, fmt.Errorf("session.branch: %s's lane %s writes on branch %q, but %s %s; the module never checks out (ADR-035 section 2, point 2)", name, lc.Lane, lc.Branch, s.Dir, onBranch(b))
		}
	}
	return lc, nil
}

// checkedOut is the branch dir has checked out, "" when none (not a git folder, or a detached head).
func checkedOut(dir string) string {
	out, err := exec.Command("git", "-C", dir, "symbolic-ref", "--quiet", "--short", "HEAD").Output()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}

func onBranch(b string) string {
	if b == "" {
		return "is on no branch"
	}
	return fmt.Sprintf("is on %q", b)
}

// LaneReport is what `session lanes` prints: each session with where its lane comes from, and what disagrees or
// is ignored, in the control tree's problem style (Claim names the claim, Node the session).
type LaneReport struct {
	// Repository is the repository asked, "" when config.json names none (every session then runs from it).
	Repository string `json:"repository"`
	// Tier is the lead's tier (config.json's lanesTier): only its claims count.
	Tier     string    `json:"tier,omitempty"`
	Sessions []LaneRow `json:"sessions"`
	Problems []Problem `json:"problems"`
}

// LaneRow is one session of the instance. From is "claim" (its lane claim counts), "config.json" (no claim names
// it: it runs as before) or "refused" (start and wake refuse: unreadable claims, or more than one).
type LaneRow struct {
	Session string     `json:"session"`
	Dir     string     `json:"dir"`
	From    string     `json:"from"`
	Lane    *LaneClaim `json:"lane,omitempty"`
	// CheckedOut is the branch the session's folder is on now, beside a claim's branch.
	CheckedOut string `json:"checkedOut,omitempty"`
	// FolderKey is the key id the session's folder signs claims with (its .kton/local/identity.json), beside a
	// claim's key; KeyMismatch says how the two differ, or that the folder's identity can't be read (reported,
	// never refused: MH 16.12.).
	FolderKey   string `json:"folderKey,omitempty"`
	KeyMismatch string `json:"keyMismatch,omitempty"`
	// Ignored are the current claims naming the session that a key of another trusted tier signed: never read
	// as its lane (MH 16.12.), each also a problem.
	Ignored []LaneClaim `json:"ignored,omitempty"`
}

// keyCheck compares a lane claim's key with the key the session's folder signs as: "" when they are the same
// key, else why not, or why the folder's identity can't be read. Never a refusal (MH 16.12.: "session list and
// start report a mismatch between the folder identity and the claimed key; no new mechanism").
func (h *Host) keyCheck(dir, claimed string) (folder, mismatch string) {
	read := h.folderKey
	if read == nil {
		read = readFolderKey
	}
	k, err := read(dir)
	switch {
	case err != nil:
		return "", fmt.Sprintf("the lane claims key %s, but the folder's signing identity can't be read: %v", claimed, err)
	case k == "":
		return "", fmt.Sprintf("the lane claims key %s, but the folder has no identity (.kton/local/identity.json): it signs as no one", claimed)
	case !strings.EqualFold(k, claimed):
		return k, fmt.Sprintf("the lane claims key %s, but the folder signs as key %s (its .kton/local/identity.json)", claimed, k)
	}
	return k, ""
}

// readFolderKey is the key id dir's checkout signs claims with, read as the cockpit reads it when it signs there:
// its configuration and identity (config.Load), the claims key checked as the identity verb checks it
// (cockpit.CheckKey, never asking for a passphrase). "" with no error: the checkout has no identity.
func readFolderKey(dir string) (string, error) {
	// COCKPIT_REPO_DIR replaces the folder (SPEC §5.1): another checkout's identity would be read as this one's
	if env := os.Getenv("COCKPIT_REPO_DIR"); env != "" && !samePath(env, dir) {
		return "", fmt.Errorf("COCKPIT_REPO_DIR is %s, not this folder", env)
	}
	cfg, err := config.Load(context.Background(), dir)
	if err != nil {
		return "", err
	}
	if cfg.Identity.SessionID == "" {
		return "", nil
	}
	k := cockpit.CheckKey(cfg, "claims", cfg.Identity.SessionID, cfg.NektonKey)
	if k.KeyID == "" {
		if f, ok := k.Fact(cockpit.FactKey); ok && f.Why != "" {
			return "", errors.New(f.Why)
		}
		return "", fmt.Errorf("its claims key %s can't be read", filepath.Base(cfg.NektonKey))
	}
	return k.KeyID, nil
}

// Lanes reports every session's lane: one ask of lane@1's lanes, so it lists the claims naming a session this
// instance does not have too.
func (h *Host) Lanes() (*LaneReport, error) {
	r := &LaneReport{Repository: h.lanesDir(), Tier: h.Config.LanesTier, Sessions: []LaneRow{}, Problems: []Problem{}}
	names := h.Config.names()
	if h.Config.Lanes == "" {
		for _, n := range names {
			r.Sessions = append(r.Sessions, LaneRow{Session: n, Dir: h.Config.Sessions[n].Dir, From: "config.json"})
		}
		return r, nil
	}
	all, err := h.readLanes(laneQuery("lanes"), nil)
	if err != nil {
		r.Problems = append(r.Problems, Problem{Reason: err.Error()})
		for _, n := range names {
			r.Sessions = append(r.Sessions, LaneRow{Session: n, Dir: h.Config.Sessions[n].Dir, From: "refused"})
		}
		return r, nil
	}
	// lanes is asked for every trusted tier, so the claims of the others can be reported; only the lead tier's
	// count, as the lane query start and wake ask has $TIER bound
	by, other := map[string][]LaneClaim{}, map[string][]LaneClaim{}
	for _, c := range all {
		if c.Tier == r.Tier {
			by[c.Session] = append(by[c.Session], c)
		} else {
			other[c.Session] = append(other[c.Session], c)
		}
	}
	bad := func(claim, node, why string, a ...any) {
		r.Problems = append(r.Problems, Problem{Claim: claim, Node: node, Reason: fmt.Sprintf(why, a...)})
	}
	ignored := func(node string, l []LaneClaim) {
		for _, c := range l {
			tier := c.Tier
			if tier == "" {
				tier = "(none)"
			}
			bad(c.Claim, node, "the lane claim of %s (session %q) is signed by tier %s, not the lead tier %s: ignored (config.json's lanesTier; MH 16.12.)", c.Lane, c.Session, tier, r.Tier)
		}
	}
	for _, n := range names {
		s := h.Config.Sessions[n]
		row := LaneRow{Session: n, Dir: s.Dir, Ignored: other[n]}
		ignored(n, other[n])
		switch l := by[n]; len(l) {
		case 0:
			row.From = "config.json"
			bad("", n, "no current lane claim a key of the lead tier %s signed names this session: it runs from config.json as before (a claim no key of %s's trust tiers verifies is not read, one another tier signed is ignored)", r.Tier, r.Repository)
		case 1:
			c := l[0]
			row.From, row.Lane, row.CheckedOut = "claim", &c, checkedOut(s.Dir)
			if c.State == "closed" {
				bad(c.Claim, n, "its lane %s is closed: start and wake refuse (session.closed)", c.Lane)
			}
			if row.CheckedOut != c.Branch {
				bad(c.Claim, n, "the claim's branch %q wins over the folder, which %s: start refuses and never checks out (ADR-035 section 2, point 2)", c.Branch, onBranch(row.CheckedOut))
			}
			if row.FolderKey, row.KeyMismatch = h.keyCheck(s.Dir, c.Key); row.KeyMismatch != "" {
				bad(c.Claim, n, "%s", row.KeyMismatch)
			}
			if a, ok := h.nodeAreas(n); ok && !sameAreas(a, c.Areas) {
				bad(c.Claim, n, "config.json's tree gives it areas %v, the claim %v: the claim's count (ADR-035 section 2: the claim says what the lane is, the config how this machine runs it)", a, c.Areas)
			}
		default:
			row.From = "refused"
			bad(l[0].Claim, n, "%s", ambiguous(l))
		}
		r.Sessions = append(r.Sessions, row)
	}
	var ghosts []string
	for s := range by {
		if h.Config.Sessions[s] == nil {
			ghosts = append(ghosts, s)
		}
	}
	for s := range other {
		if h.Config.Sessions[s] == nil && by[s] == nil {
			ghosts = append(ghosts, s)
		}
	}
	sort.Strings(ghosts)
	for _, s := range ghosts {
		ignored("", other[s])
		for _, c := range by[s] {
			bad(c.Claim, "", "the lane claim of %s names session %q, which this instance's config.json does not have: its folder is machine-local (ADR-035 section 2), so nothing runs it here", c.Lane, s)
		}
	}
	return r, nil
}

// nodeAreas is attrs.areas of the tree node of session name, when config.json gives it as a list of strings (as
// the workbench's shell reads it).
func (h *Host) nodeAreas(name string) ([]string, bool) {
	if h.Config.Tree == nil {
		return nil, false
	}
	for _, n := range h.Config.Tree.Nodes {
		if n.Session != name {
			continue
		}
		l, ok := n.Attrs["areas"].([]any)
		if !ok {
			return nil, false
		}
		var out []string
		for _, x := range l {
			if s, ok := x.(string); ok {
				out = append(out, s)
			}
		}
		return out, true
	}
	return nil, false
}

func sameAreas(a, b []string) bool {
	a, b = slices.Clone(a), slices.Clone(b)
	slices.Sort(a)
	slices.Sort(b)
	return slices.Equal(slices.Compact(a), slices.Compact(b))
}

// markKeys sets KeyMismatch on the sessions of l whose lane claim names a key their folder does not sign as (or
// whose folder's identity can't be read): session list's marker. Nothing when config.json names no lanes
// repository, and nothing when the claims can't be read (session lanes says why; list is never refused for it).
func (h *Host) markKeys(l []State) {
	if h.Config.Lanes == "" {
		return
	}
	r, err := h.Lanes()
	if err != nil {
		return
	}
	why := map[string]string{}
	for _, row := range r.Sessions {
		why[row.Session] = row.KeyMismatch
	}
	for i := range l {
		l[i].KeyMismatch = why[l[i].Name]
	}
}
