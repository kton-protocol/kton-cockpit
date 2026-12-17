package sessionmod

import (
	"context"
	"errors"
	"fmt"
	"os/exec"
	"strings"
	"testing"
	"time"
)

// lanesFake answers lane@1's lane and lanes queries from rows, as the query would: lane filters by SESSION, and
// both by TIER when it is bound. It knows them only qualified by lane@1's package, lane/lane and lane/lanes, as a
// repository where another admitted package brings a query of the same plain name offers them: a plain name is
// refused as that cockpit refuses it (query.collision), and the test asking it fails.
type lanesFake struct {
	rows  []map[string]string
	err   error
	calls []string
}

func (f *lanesFake) read(_ context.Context, dir, query string, bind map[string]string) ([]map[string]string, error) {
	f.calls = append(f.calls, query+" "+bind["SESSION"]+" tier="+bind["TIER"]+" in "+dir)
	if f.err != nil {
		return nil, f.err
	}
	if query != "lane/lane" && query != "lane/lanes" {
		return nil, fmt.Errorf("query.collision: the query %q is brought by lane and lanes-vocabulary: use <package>/%s", query, query)
	}
	var out []map[string]string
	for _, r := range f.rows {
		if query == "lane/lane" && r["session"] != bind["SESSION"] {
			continue
		}
		if t, ok := bind["TIER"]; ok && r["byTier"] != t {
			continue
		}
		out = append(out, r)
	}
	return out, nil
}

func laneRow(session, branch, claim string, more ...string) map[string]string {
	r := map[string]string{"lane": "urn:kton:lane:" + session, "session": session, "key": "0123456789abcdef",
		"branch": branch, "areas": " review , docs", "state": "open", "c": claim, "s": "https://kton.dev/agent/fedcba9876543210",
		"by": "lead", "byTier": "leads", "when": "2026-12-16T10:00:00Z", "rules": "sha256:" + strings.Repeat("ab", 32)}
	for i := 0; i+1 < len(more); i += 2 {
		r[more[i]] = more[i+1]
	}
	return r
}

// gitDir is a folder with a git repository on branch.
func gitDir(t *testing.T, branch string) string {
	t.Helper()
	d := t.TempDir()
	if out, err := exec.Command("git", "init", "-q", "-b", branch, d).CombinedOutput(); err != nil {
		t.Fatalf("git init: %v %s", err, out)
	}
	return d
}

// laneHost is a host with session a in a folder on branch lane/a, reading lanes from f.
func laneHost(t *testing.T, f *lanesFake, lanes string) *Host {
	t.Helper()
	h := host(t, fake{})
	if err := h.Adopt("a", gitDir(t, "lane/a"), ""); err != nil {
		t.Fatal(err)
	}
	h.Config.Lanes = lanes
	if lanes != "" {
		h.Config.LanesTier = "leads" // laneRow's signer's tier
	}
	h.lanes = f.read
	h.folderKey = func(string) (string, error) { return "0123456789ABCDEF", nil } // laneRow's key, as a folder may write it
	return h
}

// The folder's signing identity against the claim's key (MH 16.12.): a mismatch, no identity or one that can't
// be read is reported on start (which goes ahead), in session list and in session lanes; never refused.
func TestLane_KeyMismatchReported(t *testing.T) {
	for _, c := range []struct {
		name, key string
		err       error
		want      string
	}{
		{"other key", "1111222233334444", nil, "the folder signs as key 1111222233334444"},
		{"no identity", "", nil, "the folder has no identity"},
		{"unreadable", "", errors.New("no cockpit.config.json"), "can't be read: no cockpit.config.json"},
	} {
		t.Run(c.name, func(t *testing.T) {
			f := &lanesFake{rows: []map[string]string{laneRow("a", "lane/a", "c1")}}
			h := laneHost(t, f, "repo")
			h.folderKey = func(dir string) (string, error) {
				if dir != h.Config.Sessions["a"].Dir {
					t.Errorf("asked the identity of %s", dir)
				}
				return c.key, c.err
			}
			if err := h.Start("a", false); err != nil {
				t.Fatalf("start is never refused for the key: %v", err)
			}
			if len(h.Warnings) != 1 || !strings.HasPrefix(h.Warnings[0], "session.key: a: the lane claims key 0123456789abcdef") ||
				!strings.Contains(h.Warnings[0], c.want) || !strings.HasSuffix(h.Warnings[0], "started anyway") {
				t.Fatalf("start's warnings %q", h.Warnings)
			}
			if _, _, up := h.pane("a"); !up {
				t.Fatal("not started")
			}
			r, _ := h.Lanes()
			if row := r.Sessions[0]; row.FolderKey != c.key || !strings.Contains(row.KeyMismatch, c.want) {
				t.Fatalf("lanes row %+v", row)
			}
			if len(r.Problems) != 1 || r.Problems[0].Claim != "c1" || r.Problems[0].Node != "a" || !strings.Contains(r.Problems[0].Reason, c.want) {
				t.Fatalf("problems %+v", r.Problems)
			}
			l, err := h.List()
			if err != nil {
				t.Fatal(err)
			}
			if l[0].KeyMismatch != "" {
				t.Fatalf("List (the host's listing, serve) asks no lanes: %+v", l[0])
			}
			h.markKeys(l)
			if !strings.Contains(l[0].KeyMismatch, c.want) {
				t.Fatalf("session list's marker: %+v", l[0])
			}
			var b strings.Builder
			if err := WriteTable(&b, l, time.Now()); err != nil {
				t.Fatal(err)
			}
			lines := strings.Split(strings.TrimSpace(b.String()), "\n")
			if len(lines) != 3 || !strings.HasSuffix(lines[1], "⚠ key") || !strings.HasPrefix(lines[2], "⚠ key a: ") || !strings.Contains(lines[2], c.want) {
				t.Fatalf("table:\n%s", b.String())
			}
		})
	}
	// the same key (case aside): nothing reported, and the list's table is as before
	f := &lanesFake{rows: []map[string]string{laneRow("a", "lane/a", "c1")}}
	h := laneHost(t, f, "repo")
	if err := h.Start("a", false); err != nil || len(h.Warnings) != 0 {
		t.Fatalf("start: %v %q", err, h.Warnings)
	}
	r, _ := h.Lanes()
	if row := r.Sessions[0]; row.FolderKey != "0123456789ABCDEF" || row.KeyMismatch != "" || len(r.Problems) != 0 {
		t.Fatalf("lanes %+v %+v", row, r.Problems)
	}
	l, _ := h.List()
	h.markKeys(l)
	var b strings.Builder
	WriteTable(&b, l, time.Now())
	if l[0].KeyMismatch != "" || strings.Contains(b.String(), "key") {
		t.Fatalf("list: %+v\n%s", l[0], b.String())
	}
}

// Without "lanes" in config.json the module asks nothing and runs every session from config.json as before.
func TestLane_NoPointerAsksNothing(t *testing.T) {
	f := &lanesFake{err: errors.New("must not be asked")}
	h := laneHost(t, f, "")
	if err := h.Start("a", false); err != nil {
		t.Fatalf("start: %v", err)
	}
	r, err := h.Lanes()
	if err != nil || r.Repository != "" || len(r.Problems) != 0 || len(r.Sessions) != 1 || r.Sessions[0].From != "config.json" || r.Sessions[0].Lane != nil {
		t.Fatalf("lanes: %+v %v", r, err)
	}
	if len(f.calls) != 0 {
		t.Fatalf("asked %v without a lanes repository", f.calls)
	}
}

// A lanes repository with no claim a trusted key signed for the session (none, or only ones no trusted key
// verifies, which lane@1's queries never answer): it runs from config.json, and the listing says so.
func TestLane_NoClaimRunsFromConfig(t *testing.T) {
	f := &lanesFake{}
	h := laneHost(t, f, "repo")
	if err := h.Start("a", false); err != nil {
		t.Fatalf("start: %v", err)
	}
	if len(f.calls) != 1 || f.calls[0] != "lane/lane a tier=leads in "+h.Home+"/repo" {
		t.Fatalf("start asks lane by session in the home's repo: %v", f.calls)
	}
	r, err := h.Lanes()
	if err != nil || r.Sessions[0].From != "config.json" || len(r.Problems) != 1 || r.Problems[0].Node != "a" ||
		!strings.Contains(r.Problems[0].Reason, "no current lane claim a key of the lead tier leads signed") {
		t.Fatalf("lanes: %+v %v", r, err)
	}
}

// A claim on the folder's branch: start runs it, and the listing takes session, key, branch, rules and areas
// from the claim.
func TestLane_ClaimCounts(t *testing.T) {
	f := &lanesFake{rows: []map[string]string{laneRow("a", "lane/a", "c1")}}
	h := laneHost(t, f, "/abs/repo")
	if err := h.Start("a", false); err != nil {
		t.Fatalf("start: %v", err)
	}
	r, err := h.Lanes()
	if err != nil || r.Repository != "/abs/repo" || len(r.Problems) != 0 {
		t.Fatalf("lanes: %+v %v", r, err)
	}
	row := r.Sessions[0]
	if row.From != "claim" || row.CheckedOut != "lane/a" || row.Lane == nil {
		t.Fatalf("row %+v", row)
	}
	l := row.Lane
	if l.Session != "a" || l.Key != "0123456789abcdef" || l.Branch != "lane/a" || l.Rules == "" || strings.Join(l.Areas, "|") != "review|docs" ||
		l.State != "open" || l.Claim != "c1" || l.Tier != "leads" || l.By != "lead" {
		t.Fatalf("lane %+v", l)
	}
}

// The claim's branch wins over the folder: start refuses and never checks out; a running session is not touched.
func TestLane_BranchDisagrees(t *testing.T) {
	f := &lanesFake{rows: []map[string]string{laneRow("a", "lane/other", "c1")}}
	h := laneHost(t, f, "repo")
	err := h.Start("a", false)
	if err == nil || !strings.HasPrefix(err.Error(), "session.branch:") || !strings.Contains(err.Error(), `"lane/other"`) {
		t.Fatalf("start: %v", err)
	}
	if _, _, up := h.pane("a"); up {
		t.Fatal("started on the wrong branch")
	}
	if b := checkedOut(h.Config.Sessions["a"].Dir); b != "lane/a" {
		t.Fatalf("the folder was checked out: %s", b)
	}
	r, _ := h.Lanes()
	if len(r.Problems) != 1 || r.Problems[0].Claim != "c1" || !strings.Contains(r.Problems[0].Reason, "the claim's branch \"lane/other\" wins") {
		t.Fatalf("problems %+v", r.Problems)
	}
	// a wake that would start it keeps the wake, as any start that fails
	if got, err := h.Wake("a", "look"); err != nil || !strings.Contains(got, "session.branch") {
		t.Fatalf("wake: %q %v", got, err)
	}
	if _, err := h.Fresh("a", ""); err == nil || !strings.HasPrefix(err.Error(), "session.branch:") {
		t.Fatalf("fresh: %v", err)
	}
}

// A closed lane: start, wake, a rule's wake and fresh refuse with session.closed; nothing is kept; a running
// session is not stopped.
func TestLane_Closed(t *testing.T) {
	f := &lanesFake{}
	h := laneHost(t, f, "repo")
	h.Config.Look = "look"
	h.spawn = func(...string) error { return nil }
	if err := h.Start("a", false); err != nil {
		t.Fatal(err)
	}
	pane, pid, _ := h.pane("a")
	hook(t, h, pid, pane, "SessionStart") // running and idle: flush would type
	f.rows = []map[string]string{laneRow("a", "lane/a", "c1", "state", "closed")}
	for what, do := range map[string]func() error{
		"start": func() error { return h.Start("a", false) },
		"wake":  func() error { _, err := h.Wake("a", "look"); return err },
		"rule":  func() error { _, err := h.RuleWake("a"); return err },
		"fresh": func() error { _, err := h.Fresh("a", ""); return err },
		"flush": func() error { h.keepPending("a", Pending{Text: "x", Why: whyRule}); _, err := h.Flush("a"); return err },
	} {
		if err := do(); err == nil || !strings.HasPrefix(err.Error(), "session.closed:") {
			t.Errorf("%s: want session.closed, got %v", what, err)
		}
	}
	if p := h.pending("a"); len(p) != 1 || p[0].Text != "x" {
		t.Fatalf("only flush's own kept wake stays, never lost: %+v", p)
	}
	if _, _, up := h.pane("a"); !up {
		t.Fatal("a closed lane's running session was stopped")
	}
	r, _ := h.Lanes()
	if len(r.Problems) != 1 || !strings.Contains(r.Problems[0].Reason, "is closed") {
		t.Fatalf("problems %+v", r.Problems)
	}
}

// Claims that can't be read: start and wake refuse, no fallback to config.json (ADR-035 section 2, point 5);
// the listing reports it and every session as refused.
func TestLane_UnreadableRefuses(t *testing.T) {
	f := &lanesFake{err: errors.New("query.unknown: no allowed package brings the query \"lane\"")}
	h := laneHost(t, f, "repo")
	if err := h.Start("a", false); err == nil || !strings.HasPrefix(err.Error(), "session.lane:") || !strings.Contains(err.Error(), "query.unknown") {
		t.Fatalf("start: %v", err)
	}
	if got, err := h.Wake("a", "look"); err == nil || got != "" {
		t.Fatalf("wake: %q %v", got, err)
	}
	if p := h.pending("a"); len(p) != 0 {
		t.Fatalf("a refused wake is kept: %+v", p)
	}
	if _, err := h.Fresh("a", ""); err == nil || !strings.HasPrefix(err.Error(), "session.lane:") {
		t.Fatalf("fresh: %v", err)
	}
	r, err := h.Lanes()
	if err != nil || len(r.Problems) != 1 || r.Problems[0].Node != "" || r.Sessions[0].From != "refused" {
		t.Fatalf("lanes: %+v %v", r, err)
	}
}

// Two current claims name the session: the module does not pick (lane@1's lane query).
func TestLane_TwoClaimsRefuse(t *testing.T) {
	f := &lanesFake{rows: []map[string]string{laneRow("a", "lane/a", "c1"), laneRow("a", "lane/a", "c2")}}
	h := laneHost(t, f, "repo")
	if err := h.Start("a", false); err == nil || !strings.Contains(err.Error(), "does not pick") || !strings.Contains(err.Error(), "c1, c2") {
		t.Fatalf("start: %v", err)
	}
	if got, err := h.Wake("a", "look"); err == nil || got != "" || !strings.Contains(err.Error(), "does not pick") {
		t.Fatalf("wake: %q %v", got, err)
	}
	if _, err := h.Fresh("a", ""); err == nil || !strings.Contains(err.Error(), "does not pick") {
		t.Fatalf("fresh: %v", err)
	}
	r, _ := h.Lanes()
	if r.Sessions[0].From != "refused" || len(r.Problems) != 1 || !strings.Contains(r.Problems[0].Reason, "2 current lane claims") {
		t.Fatalf("lanes: %+v", r)
	}
}

// config.json's tree gives the session other areas than its claim: the claim's count, and the listing says so; a
// claim naming a session config.json does not have is reported, never run.
func TestLane_ConfigDisagrees(t *testing.T) {
	f := &lanesFake{rows: []map[string]string{laneRow("a", "lane/a", "c1"), laneRow("ghost", "lane/ghost", "c9")}}
	h := laneHost(t, f, "repo")
	h.Config.Tree = &TreeConfig{Nodes: []NodeConfig{{Node: "na", Session: "a", Attrs: map[string]any{"areas": []any{"review", "ops"}}}}}
	r, err := h.Lanes()
	if err != nil || len(r.Problems) != 2 {
		t.Fatalf("lanes: %+v %v", r, err)
	}
	if p := r.Problems[0]; p.Node != "a" || p.Claim != "c1" || !strings.Contains(p.Reason, "areas [review ops], the claim [review docs]: the claim's count") {
		t.Errorf("areas: %+v", p)
	}
	if p := r.Problems[1]; p.Node != "" || p.Claim != "c9" || !strings.Contains(p.Reason, `names session "ghost"`) {
		t.Errorf("ghost: %+v", p)
	}
	if r.Sessions[0].Lane == nil || strings.Join(r.Sessions[0].Lane.Areas, ",") != "review,docs" {
		t.Errorf("the claim's areas: %+v", r.Sessions[0])
	}
	// the same areas, in another order and with spaces, agree
	h.Config.Tree.Nodes[0].Attrs["areas"] = []any{"docs", "review"}
	if r, _ := h.Lanes(); len(r.Problems) != 1 {
		t.Errorf("same areas: %+v", r.Problems)
	}
}

func TestLane_SplitAreas(t *testing.T) {
	if got := strings.Join(splitAreas(" review ,, review-ui ,"), "|"); got != "review|review-ui" {
		t.Fatal(got)
	}
}

// Only the lead tier counts (MH 16.12.): start and wake ask lane with $TIER bound to lanesTier, so a claim another
// trusted tier signed neither makes two claims of one session nor gives a session a lane; session lanes asks for
// every tier and reports each such claim as ignored.
func TestLane_OnlyTheLeadTierCounts(t *testing.T) {
	f := &lanesFake{rows: []map[string]string{
		laneRow("a", "lane/a", "c1"),
		laneRow("a", "lane/elsewhere", "c2", "byTier", "members", "by", "member"),
		laneRow("b", "lane/b", "c3", "byTier", "members"),
		laneRow("ghost", "lane/ghost", "c4", "byTier", ""),
	}}
	h := laneHost(t, f, "repo")
	if err := h.Adopt("b", gitDir(t, "main"), ""); err != nil {
		t.Fatal(err)
	}
	// a: c2 is no second claim, and its branch is not a's; b: c3's branch would refuse it, but it runs from config.json
	for _, n := range []string{"a", "b"} {
		if err := h.Start(n, false); err != nil {
			t.Fatalf("start %s: %v", n, err)
		}
	}
	if strings.Join(f.calls, "|") != "lane/lane a tier=leads in "+h.Home+"/repo|lane/lane b tier=leads in "+h.Home+"/repo" {
		t.Fatalf("start asks lane with the lead tier bound: %v", f.calls)
	}
	if _, err := h.Wake("b", "look"); err != nil {
		t.Fatalf("wake b: %v", err)
	}
	f.calls = nil
	r, err := h.Lanes()
	if err != nil {
		t.Fatal(err)
	}
	if len(f.calls) != 1 || f.calls[0] != "lane/lanes  tier= in "+h.Home+"/repo" {
		t.Fatalf("session lanes asks lanes for every tier: %v", f.calls)
	}
	if r.Tier != "leads" || len(r.Sessions) != 2 {
		t.Fatalf("report %+v", r)
	}
	a, b := r.Sessions[0], r.Sessions[1]
	if a.From != "claim" || a.Lane == nil || a.Lane.Claim != "c1" || len(a.Ignored) != 1 || a.Ignored[0].Claim != "c2" || a.Ignored[0].Tier != "members" {
		t.Fatalf("a %+v", a)
	}
	if b.From != "config.json" || b.Lane != nil || len(b.Ignored) != 1 || b.Ignored[0].Claim != "c3" {
		t.Fatalf("b %+v", b)
	}
	want := []Problem{
		{Claim: "c2", Node: "a", Reason: `the lane claim of urn:kton:lane:a (session "a") is signed by tier members, not the lead tier leads: ignored`},
		{Claim: "c3", Node: "b", Reason: `the lane claim of urn:kton:lane:b (session "b") is signed by tier members, not the lead tier leads: ignored`},
		{Claim: "", Node: "b", Reason: "no current lane claim a key of the lead tier leads signed names this session: it runs from config.json"},
		{Claim: "c4", Node: "", Reason: `the lane claim of urn:kton:lane:ghost (session "ghost") is signed by tier (none), not the lead tier leads: ignored`},
	}
	if len(r.Problems) != len(want) {
		t.Fatalf("problems %+v", r.Problems)
	}
	for i, w := range want {
		if p := r.Problems[i]; p.Claim != w.Claim || p.Node != w.Node || !strings.HasPrefix(p.Reason, w.Reason) {
			t.Errorf("problem %d: %+v, want %+v", i, p, w)
		}
	}
}

// "lanes" without "lanesTier": ADR-035 fixes no lead tier, so the module does not guess one. Nothing is asked,
// start and wake refuse with session.lane naming the missing field, and session lanes says so.
func TestLane_MissingTierRefuses(t *testing.T) {
	f := &lanesFake{rows: []map[string]string{laneRow("a", "lane/a", "c1")}}
	h := laneHost(t, f, "repo")
	h.Config.LanesTier = ""
	if err := h.Start("a", false); err == nil || !strings.HasPrefix(err.Error(), "session.lane:") || !strings.Contains(err.Error(), `no "lanesTier"`) {
		t.Fatalf("start: %v", err)
	}
	if _, _, up := h.pane("a"); up {
		t.Fatal("started without a lead tier")
	}
	if got, err := h.Wake("a", "look"); err == nil || got != "" || !strings.Contains(err.Error(), `no "lanesTier"`) {
		t.Fatalf("wake: %q %v", got, err)
	}
	if _, err := h.Fresh("a", ""); err == nil || !strings.Contains(err.Error(), `no "lanesTier"`) {
		t.Fatalf("fresh: %v", err)
	}
	r, err := h.Lanes()
	if err != nil || len(r.Problems) != 1 || !strings.Contains(r.Problems[0].Reason, `no "lanesTier"`) || r.Sessions[0].From != "refused" {
		t.Fatalf("lanes: %+v %v", r, err)
	}
	if len(f.calls) != 0 {
		t.Fatalf("asked %v without a lead tier", f.calls)
	}
}
