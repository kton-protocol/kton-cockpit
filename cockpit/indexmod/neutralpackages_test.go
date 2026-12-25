package indexmod

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"testing"

	"github.com/gitmick/ktonpkg/scope"
	"kton.dev/plankton/core"

	"github.com/kton-protocol/kton-cockpit/cockpit"
	"github.com/kton-protocol/kton-cockpit/cockpit/testrepo"
	"github.com/kton-protocol/kton-cockpit/cockpit/workflowmod"
)

// The conversation packages kton-cockpit ships in packages/ (ADR-035, SPEC §8.11): their sources in
// packages/<name>/, and beside them the sealed build packages/<name>@1/, read from the repository as committed.
var neutralPackages = []string{"threads", "decisions", "lane", "member"}

// sealedPackages are the neutral packages, steps@1 (ADR-037, SPEC §8.12), listen@1 (SPEC §12.7), workgroup@1 (the
// workbench's Sessions view, ADR-033 1.3), tools@1 (ADR-038, SPEC §8.13) and deputy@1, briefing@1 and risk@1
// (SPEC §8.14, deputyPackages): every sealed build kton-cockpit ships in packages/. steps keeps predicates outside https://kton.dev/v/steps/ (the IRIs already signed), tools keeps kton's
// qualifies-as, listen@1 is installed only where a listener runs and workgroup@1 only where a window shows sessions
// (it brings no template or query, only a composition and a host source), so none is one of neutralPackages, which
// every neutral repository installs.
var sealedPackages = append(append([]string(nil), neutralPackages...), "steps", "listen", "workgroup", "tools", "deputy", "briefing", "risk")

// neutralLatest is each package's latest sealed revision: a changed source is a new revision of the same package,
// built into the same folder (as listen@1 gained its revision 2), so the package id an operator allowed stays.
var neutralLatest = map[string]string{"threads": "5", "decisions": "5", "lane": "6", "member": "2", "steps": "2", "listen": "3", "workgroup": "4", "tools": "1", "deputy": "1", "briefing": "1", "risk": "1"}

// neutralFirst is a package's first sealed revision where it is not 1: workgroup@1 was sealed from revision 4, the
// sources the workbench's Sessions view needs (revisions 2 and 3, once in recorder/workgroup/package, removed
// with it in #892, were never sealed with the package key).
var neutralFirst = map[string]int{"workgroup": 4}

// packageKey is the key id of the kton-cockpit package key, which seals every package in packages/.
const packageKey = "f0e3240cff7089ab"

func neutralSource(t *testing.T, name string) string {
	t.Helper()
	dir, err := filepath.Abs(filepath.Join("..", "..", "packages", name))
	if err != nil {
		t.Fatal(err)
	}
	return dir
}

// sealedNeutral is the shipped, sealed build of a package.
func sealedNeutral(t *testing.T, name string) string {
	t.Helper()
	return neutralSource(t, name) + "@1"
}

// neutralRepo is a repository with the four packages installed and allowed, and two more keys in tiers of
// their own: lead (tier leads) and peer (tier peers). own is this repository's key, tier self.
type neutralRepo struct {
	r                *testrepo.Repo
	c                *cockpit.Cockpit
	own, lead, peer  string // key ids, 16 hex
	ownAgent, peerAg string // agent IRIs
	ring             string // the folder of lead's and peer's keys
}

func newNeutralRepo(t *testing.T, image string) *neutralRepo {
	t.Helper()
	return newNeutralRepoOf(t, image, neutralPackages)
}

// newNeutralRepoOf is newNeutralRepo with only the packages names installed and allowed.
func newNeutralRepoOf(t *testing.T, image string, names []string) *neutralRepo {
	t.Helper()
	var dirs []string
	for _, name := range names {
		dirs = append(dirs, sealedNeutral(t, name))
	}
	return newNeutralRepoWith(t, image, dirs)
}

// builtNeutral builds the package name from its sources in packages/<name>/, with a key of the test's own, into a
// new folder: what the next sealed revision will hold, before the package key seals it.
func builtNeutral(t *testing.T, name string) string {
	t.Helper()
	_, key, err := ed25519.GenerateKey(rand.Reader)
	need(t, err)
	dir := filepath.Join(t.TempDir(), name+"@1")
	if _, _, err := scope.BuildVerticle(dir, name, "1", neutralSource(t, name), key, scope.Options{}); err != nil {
		t.Fatalf("build %s from its sources: %v", name, err)
	}
	return dir
}

// newNeutralRepoWith is newNeutralRepo with the packages in the folders dirs installed and allowed.
func newNeutralRepoWith(t *testing.T, image string, dirs []string) *neutralRepo {
	t.Helper()
	ctx := context.Background()
	r := testrepo.New(t)
	ring := t.TempDir()
	ids := map[string]string{}
	for name, tier := range map[string]string{"lead": "leads", "peer": "peers"} {
		pub, priv, err := ed25519.GenerateKey(rand.Reader)
		need(t, err)
		need(t, os.WriteFile(filepath.Join(ring, name+"-claims.key"), []byte(hex.EncodeToString(priv.Seed())+"\n"), 0o600))
		need(t, os.WriteFile(filepath.Join(ring, name+"-claims.pub"), []byte(hex.EncodeToString(pub)+"\n"), 0o644))
		r.Write(t, filepath.Join(".kton", "keys", tier, name+"-claims.pub"), hex.EncodeToString(pub)+"\n")
		ids[name] = core.KeyIDHex(pub)
	}
	raw := testrepo.DefaultConfig()
	raw.Trust.Tiers = append(raw.Trust.Tiers, "leads", "peers")
	raw.Query.Image = image
	r.SetKeyring(t, ring)
	r.WriteConfig(t, raw)
	r.Use(t)
	ownPub, err := os.ReadFile(filepath.Join(r.Keys, testrepo.SessionID+"-claims.pub"))
	need(t, err)
	pk, err := core.ParsePublicKeyHex(strings.TrimSpace(string(ownPub)))
	need(t, err)
	n := &neutralRepo{r: r, c: cockpit.New(cockpit.Start{}), own: core.KeyIDHex(pk), lead: ids["lead"], peer: ids["peer"], ring: ring}
	n.ownAgent, n.peerAg = "https://kton.dev/agent/"+n.own, "https://kton.dev/agent/"+n.peer
	for _, dir := range dirs {
		inst, err := workflowmod.Install(ctx, n.c, workflowmod.InstallRequest{Path: dir, Allow: true})
		if err != nil || !inst.Allowed {
			t.Fatalf("install %s --allow: %+v %v", filepath.Base(dir), inst, err)
		}
	}
	return n
}

// say signs one claim as who ("" is this repository's own key) and returns its id.
func (n *neutralRepo) say(t *testing.T, who, template, subject string, fields map[string]string) string {
	t.Helper()
	res, err := n.c.Say(context.Background(), cockpit.SayRequest{Subject: subject, Template: template, As: who, Fields: fields})
	if err != nil {
		t.Fatalf("say %s %s as %q %v: %v", template, subject, who, fields, err)
	}
	return res.ClaimID
}

// Each package builds, passes ktonpkg's structural check, installs and is allowed, and every template signs:
// the packages are packages like any other (SPEC §8.11). Values outside an enum are refused.
func TestNeutralPackages_InstallAndSignWithEveryTemplate(t *testing.T) {
	n := newNeutralRepo(t, "")
	subject := publishOne(t, n.r).FotonID
	root := n.say(t, "lead", "opens", subject, map[string]string{"title": "a question", "area": "review", "window": "P1D"})
	for _, c := range []struct {
		template string
		fields   map[string]string
	}{
		{"takes", map[string]string{"as": "reviewer"}},
		{"hands", map[string]string{"to": "peer-claims", "as": "reviewer"}},
		{"posts", map[string]string{"text": "see this", "kind": "question", "cites": subject}},
		{"waits", map[string]string{"on": "peer"}},
		{"resumes", map[string]string{"note": "answered"}},
		{"reviews", map[string]string{"verdict": "accept", "ref": "repo@" + strings.Repeat("a", 40)}},
		{"closes", map[string]string{"outcome": "done"}},
	} {
		n.say(t, "", c.template, root, c.fields)
	}
	// lists (one team's product lists) is not a thread: it stays in that team's own package.
	if _, err := n.c.Say(context.Background(), cockpit.SayRequest{Subject: subject, Template: "lists", Fields: map[string]string{"product": "p", "kind": "bug"}}); err == nil {
		t.Error("say lists: no neutral package brings it")
	}

	prop := n.say(t, "", "proposes", root, map[string]string{"title": "t", "text": "x", "why": "y",
		"options": `[{"id":"a","label":"A","consequence":"c"}]`, "recommended": "a"})
	n.say(t, "lead", "decides", prop, map[string]string{"outcome": "https://schema.org/AcceptAction", "choice": "a", "thread": root})
	n.say(t, "", "withdraws", prop, map[string]string{"text": "moot", "thread": root})
	n.say(t, "lead", "lane", "urn:kton:lane:alpha", map[string]string{"session": "alpha", "key": n.peer, "branch": "lane/alpha", "areas": "review"})
	n.say(t, "", "read", root, nil)
	n.say(t, "", "member", n.ownAgent, map[string]string{"branch": "member/own"})
	n.say(t, "", "key", n.peerAg, map[string]string{"person": n.own, "note": "agent key"})

	for _, c := range []struct {
		template, subject string
		fields            map[string]string
	}{
		{"decides", prop, map[string]string{"outcome": "maybe"}},
		{"reviews", root, map[string]string{"verdict": "maybe", "ref": "x"}},
		{"lane", "urn:kton:lane:beta", map[string]string{"session": "b", "key": n.peer, "branch": "b", "areas": "x", "state": "paused"}},
		{"member", n.ownAgent, map[string]string{"branch": "b", "state": "gone"}},
		{"key", n.peerAg, map[string]string{"person": n.own, "state": "gone"}},
	} {
		if _, err := n.c.Say(context.Background(), cockpit.SayRequest{Subject: c.subject, Template: c.template, Fields: c.fields}); err == nil {
			t.Errorf("say %s %v: want the value outside the enum refused", c.template, c.fields)
		}
	}
}

// decisions@1 declares exactly one control of kind decision, decide, which signs decides; withdraw signs
// withdraws and is not a decision, so a window finds the decide control by its kind alone (ADR-035 section 3).
// threads@1's reply and end are of kind decision from revision 3 (the person's own statement, signed with the
// person key through the sign dialog), but their templates answer no template: they are the Answer dialog's two
// choices, never a proposal's decision, which stays the control whose template answers proposes.
func TestNeutralPackages_DecisionsHasOneDecisionControl(t *testing.T) {
	cs := sealedControls(t, "decisions")
	var decision []string
	for name, c := range cs {
		if c.EffectiveKind() == scope.ControlDecision {
			decision = append(decision, name+"="+c.Say.Template)
		}
	}
	if len(decision) != 1 || decision[0] != "decide=decides" {
		t.Fatalf("want exactly one control of kind decision, decide signing decides: %v", decision)
	}
	if w, ok := cs["withdraw"]; !ok || w.Say.Template != "withdraws" || w.EffectiveKind() == scope.ControlDecision {
		t.Fatalf("want a withdraw control signing withdraws, of a kind that is not decision: %+v", cs["withdraw"])
	}
	// The decision control for a claim is the one whose template answers that claim's template (ktonpkg's
	// template field answers): decides and withdraws both answer proposes, so a window binds decide to a proposal by
	// that declaration and its kind, never by a review view that happens to apply to every claim.
	p, err := scope.Open(sealedNeutral(t, "decisions"))
	need(t, err)
	rev, _, err := p.Sealed()
	need(t, err)
	ts, err := rev.Templates()
	need(t, err)
	for _, c := range []string{"decide", "withdraw"} {
		if a, err := scope.TemplateAnswers(ts[cs[c].Say.Template]); err != nil || a != "proposes" {
			t.Errorf("control %s signs %s, which answers %q (%v): want proposes", c, cs[c].Say.Template, a, err)
		}
	}
	if a, _ := scope.TemplateAnswers(ts["proposes"]); a != "" {
		t.Errorf("proposes answers %q: a proposal answers nothing", a)
	}
	tp, err := scope.Open(sealedNeutral(t, "threads"))
	need(t, err)
	trev, _, err := tp.Sealed()
	need(t, err)
	tts, err := trev.Templates()
	need(t, err)
	for name, c := range sealedControls(t, "threads") {
		if c.EffectiveKind() != scope.ControlDecision {
			t.Errorf("threads@1 control %s is of kind %s: want decision, the person's own statement", name, c.EffectiveKind())
		}
		if a, err := scope.TemplateAnswers(tts[c.Say.Template]); err != nil || a != "" {
			t.Errorf("threads@1 control %s signs %s, which answers %q (%v): want it to answer nothing, so it never decides a proposal", name, c.Say.Template, a, err)
		}
	}
	for _, name := range []string{"lane", "member"} {
		if _, err := os.Stat(filepath.Join(neutralSource(t, name), "controls")); err == nil {
			t.Errorf("%s brings controls: only decisions and threads do", name)
		}
	}
}

// sealedControls are the controls of a package's latest sealed revision.
func sealedControls(t *testing.T, name string) map[string]scope.Control {
	t.Helper()
	p, err := scope.Open(sealedNeutral(t, name))
	need(t, err)
	rev, _, err := p.Sealed()
	need(t, err)
	cs, err := rev.Controls()
	need(t, err)
	return cs
}

// controlInput is what a control's input schema says (ktonpkg verticle profile: input is JSON Schema): the
// fields a caller must give and the values it fixes (const).
type controlInput struct {
	Required   []string `json:"required"`
	Properties map[string]struct {
		Const *string `json:"const"`
	} `json:"properties"`
}

// controlFields fills a control's input as a caller would: each fixed value as fixed, each other field it
// requires with a sample value, plus more.
func controlFields(t *testing.T, c scope.Control, more map[string]string) map[string]string {
	t.Helper()
	var in controlInput
	need(t, json.Unmarshal(c.Input, &in))
	f := map[string]string{}
	for _, r := range in.Required {
		f[r] = "sample " + r
	}
	for name, p := range in.Properties {
		if p.Const != nil {
			f[name] = *p.Const
		}
	}
	for k, v := range more {
		f[k] = v
	}
	return f
}

// threads@1 brings two controls, both of kind decision on the thread in view (ADR-035 section 5, the Answer dialog):
// reply signs posts with kind answer fixed and text required; end signs closes with outcome required. Every field
// a control's input names is a field of the template it says, and signing what the input asks for signs.
func TestNeutralPackages_ThreadsReplyAndEndControls(t *testing.T) {
	cs := sealedControls(t, "threads")
	if len(cs) != 2 {
		t.Fatalf("threads@1: want the controls reply and end: %v", cs)
	}
	for _, c := range []struct {
		control, template string
		required          []string
		fixed             map[string]string
	}{
		{"reply", "posts", []string{"kind", "text"}, map[string]string{"kind": "answer"}},
		{"end", "closes", []string{"outcome"}, map[string]string{}},
	} {
		got, ok := cs[c.control]
		if !ok || got.Say.Template != c.template || len(got.Say.Templates) != 0 || got.EffectiveKind() != scope.ControlDecision || string(got.About) != `"subject.claim"` {
			t.Errorf("control %s: want a decision saying %s about the claim in view: %+v", c.control, c.template, got)
			continue
		}
		var in controlInput
		need(t, json.Unmarshal(got.Input, &in))
		req := append([]string(nil), in.Required...)
		sort.Strings(req)
		if !reflect.DeepEqual(req, c.required) {
			t.Errorf("control %s requires %v, want %v", c.control, req, c.required)
		}
		fixed := map[string]string{}
		for name, p := range in.Properties {
			if p.Const != nil {
				fixed[name] = *p.Const
			}
		}
		if !reflect.DeepEqual(fixed, c.fixed) {
			t.Errorf("control %s fixes %v, want %v", c.control, fixed, c.fixed)
		}
		var tpl struct {
			Fields map[string]struct {
				Required bool `json:"required"`
			} `json:"fields"`
		}
		b, err := os.ReadFile(filepath.Join(neutralSource(t, "threads"), "templates", c.template+".json"))
		need(t, err)
		need(t, json.Unmarshal(b, &tpl))
		for name := range in.Properties {
			if _, ok := tpl.Fields[name]; !ok {
				t.Errorf("control %s names the field %s, which %s does not have", c.control, name, c.template)
			}
		}
		for name, f := range tpl.Fields {
			if f.Required && !slices.Contains(in.Required, name) {
				t.Errorf("control %s does not require %s, which %s requires", c.control, name, c.template)
			}
		}
	}

	n := newNeutralRepo(t, "")
	root := n.say(t, "lead", "opens", publishOne(t, n.r).FotonID, map[string]string{"title": "a question", "area": "review"})
	n.say(t, "", cs["reply"].Say.Template, root, controlFields(t, cs["reply"], nil))
	n.say(t, "", cs["end"].Say.Template, root, controlFields(t, cs["end"], nil))
}

// The packages are neutral (ADR-035 section 4): every IRI in them is under kton.dev or a standard vocabulary, every
// predicate under https://kton.dev/v/<package>/, no company or workgroup namespace, and no person's name (the
// authors of this repository's history stand for the people who would leak into it; "MH" is the one initial
// pair the workgroup uses).
func TestNeutralPackages_CarryNoNonNeutralIRIAndNoPersonName(t *testing.T) {
	allowed := []string{"https://kton.dev/", "https://schema.org/", "http://www.w3.org/", "http://purl.org/dc/terms/", "urn:kton:"}
	iri := regexp.MustCompile(`(https?://[^\s"'<>)\]}]+|urn:[A-Za-z0-9:._-]+)`)
	predicate := regexp.MustCompile(`"predicate":\s*"([^"]+)"`)
	words := map[string]bool{"mh": true}
	if out, err := exec.Command("git", "log", "--format=%an").Output(); err == nil {
		for _, author := range strings.Split(string(out), "\n") {
			parts := strings.Fields(author)
			if len(parts) < 2 { // a person's name is a first and a last name; handles and bots are not
				continue
			}
			for _, p := range parts {
				if len(p) >= 3 && p[0] >= 'A' && p[0] <= 'Z' {
					words[strings.ToLower(p)] = true
				}
			}
		}
	}
	if len(words) < 2 {
		t.Log("no author names from git log: checking the namespaces and MH only")
	}
	wordRe := regexp.MustCompile(`[A-Za-z]+`)
	files := 0
	for _, name := range slices.Concat(neutralPackages, deputyPackages) {
		root := neutralSource(t, name)
		need(t, filepath.WalkDir(root, func(p string, d os.DirEntry, err error) error {
			if err != nil || d.IsDir() {
				return err
			}
			files++
			b, err := os.ReadFile(p)
			if err != nil {
				return err
			}
			s, rel := string(b), strings.TrimPrefix(p, root+string(filepath.Separator))
			for _, bad := range []string{"scinteco", "/ns/lanes", "/ns/threads", "example.org", "isResponsibleFor"} {
				if strings.Contains(strings.ToLower(s), strings.ToLower(bad)) {
					t.Errorf("%s@1/%s names %q", name, rel, bad)
				}
			}
			for _, m := range iri.FindAllString(s, -1) {
				ok := false
				for _, a := range allowed {
					ok = ok || strings.HasPrefix(m, a)
				}
				if !ok {
					t.Errorf("%s@1/%s names the IRI %s, outside the neutral namespaces %v", name, rel, m, allowed)
				}
			}
			for _, m := range predicate.FindAllStringSubmatch(s, -1) {
				if !strings.HasPrefix(m[1], "https://kton.dev/v/"+name+"/") {
					t.Errorf("%s@1/%s: predicate %s is not under https://kton.dev/v/%s/", name, rel, m[1], name)
				}
			}
			seen := map[string]bool{}
			for _, w := range wordRe.FindAllString(s, -1) {
				if lw := strings.ToLower(w); words[lw] && !seen[lw] && (lw != "mh" || w == "MH") {
					seen[lw] = true
					t.Errorf("%s@1/%s names %q, a person", name, rel, w)
				}
			}
			return nil
		}))
	}
	if files < 7*3 {
		t.Fatalf("read %d files of the packages: the sources are missing", files)
	}
}

// anyMap forgets a map's value type, for counting and naming its entries.
func anyMap[V any](m map[string]V) map[string]any {
	out := make(map[string]any, len(m))
	for k, v := range m {
		out[k] = v
	}
	return out
}

// colOf returns the column col of rows, sorted.
func colOf(rows []map[string]string, col string) []string {
	var out []string
	for _, r := range rows {
		out = append(out, r[col])
	}
	sort.Strings(out)
	return out
}

// sameJSON says whether a and b encode to the same JSON value, whatever the spacing of their raw parts.
func sameJSON(t *testing.T, a, b any) bool {
	t.Helper()
	var x, y any
	for _, p := range []struct {
		v   any
		out *any
	}{{a, &x}, {b, &y}} {
		raw, err := json.Marshal(p.v)
		need(t, err)
		need(t, json.Unmarshal(raw, p.out))
	}
	return reflect.DeepEqual(x, y)
}

func need(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

// The shipped builds are the sources sealed with the kton-cockpit package key: each passes ktonpkg's check, its
// revisions are 1 (neutralFirst) up to its latest (neutralLatest), each sealed by that key alone, and the latest brings exactly
// the templates, queries, controls, compositions and host sources its sources hold, byte for byte. Each installs as it is; admitting it stays the operator's
// --allow, as for listen@1 (SPEC §8.1).
func TestNeutralPackages_TheSealedBuildsAreTheSourcesSealedWithThePackageKey(t *testing.T) {
	for _, name := range sealedPackages {
		p, err := scope.Open(sealedNeutral(t, name))
		need(t, err)
		if probs := p.Verify(); len(probs) > 0 {
			t.Fatalf("%s@1 fails ktonpkg's structural check: %v", name, probs)
		}
		if p.Name != name {
			t.Errorf("%s@1 is the package %q", name, p.Name)
		}
		rev, seal, err := p.Sealed()
		need(t, err)
		if rev.Label != neutralLatest[name] || seal.Signer != packageKey {
			t.Errorf("%s@1: revision %q sealed by %q, want revision %s sealed by %s", name, rev.Label, seal.Signer, neutralLatest[name], packageKey)
		}
		revs, err := p.Revisions()
		need(t, err)
		var labels []string
		for _, r := range revs {
			labels = append(labels, r.Label)
		}
		latest, err := strconv.Atoi(neutralLatest[name])
		need(t, err)
		first := neutralFirst[name]
		if first == 0 {
			first = 1
		}
		var wantLabels []string
		for i := first; i <= latest; i++ {
			wantLabels = append(wantLabels, strconv.Itoa(i))
		}
		if !reflect.DeepEqual(labels, wantLabels) {
			t.Errorf("%s@1 has the revisions %v, want %v", name, labels, wantLabels)
		}
		seals, err := p.Seals()
		need(t, err)
		for _, s := range seals {
			if s.Signer != packageKey {
				t.Errorf("%s@1: a seal by %s, want every seal by %s", name, s.Signer, packageKey)
			}
		}
		if len(seals) != len(wantLabels) {
			t.Errorf("%s@1: %d seals for %d revisions", name, len(seals), len(wantLabels))
		}
		keys, err := os.ReadDir(filepath.Join(sealedNeutral(t, name), "keys"))
		need(t, err)
		if len(keys) != 1 || keys[0].Name() != packageKey+".pub" {
			t.Errorf("%s@1 carries the keys %v, want only %s.pub", name, keys, packageKey)
		}
		src := neutralSource(t, name)
		for _, part := range []struct {
			dir, ext string
			get      func() (map[string][]byte, error)
		}{{"templates", ".json", rev.Templates}, {"queries", ".rq", rev.Queries}} {
			got, err := part.get()
			need(t, err)
			files, _ := filepath.Glob(filepath.Join(src, part.dir, "*"+part.ext))
			if len(got) != len(files) {
				t.Errorf("%s@1 brings %d %s, its sources hold %d: rebuild it", name, len(got), part.dir, len(files))
			}
			for _, f := range files {
				want, err := os.ReadFile(f)
				need(t, err)
				if b, ok := got[strings.TrimSuffix(filepath.Base(f), part.ext)]; !ok || string(b) != string(want) {
					t.Errorf("%s@1 does not bring %s/%s as written: rebuild it", name, part.dir, filepath.Base(f))
				}
			}
		}
		cs, err := rev.Controls()
		need(t, err)
		files, _ := filepath.Glob(filepath.Join(src, "controls", "*.json"))
		if len(cs) != len(files) {
			t.Errorf("%s@1 brings %d controls, its sources hold %d: rebuild it", name, len(cs), len(files))
		}
		for _, f := range files {
			b, err := os.ReadFile(f)
			need(t, err)
			// The reader hands a control back re-encoded (Revision.Controls), so its parts compare as JSON values;
			// the bytes as written are the blob their hash names.
			var want scope.Control
			need(t, json.Unmarshal(b, &want))
			got, ok := cs[strings.TrimSuffix(filepath.Base(f), ".json")]
			if !ok || !sameJSON(t, got, want) {
				t.Errorf("%s@1 does not bring controls/%s as written: rebuild it", name, filepath.Base(f))
			}
			hex := strings.TrimPrefix(core.HashBytes(b), "sha256:")
			if _, err := os.Stat(filepath.Join(sealedNeutral(t, name), "blobs", hex[:2], hex)); err != nil {
				t.Errorf("%s@1 does not carry controls/%s byte for byte: rebuild it", name, filepath.Base(f))
			}
		}
		comps, err := rev.Compositions()
		need(t, err)
		hosts, err := rev.HostSources()
		need(t, err)
		for _, part := range []struct {
			dir string
			got map[string]any
		}{{filepath.Join("ui", "compositions"), anyMap(comps)}, {filepath.Join("ui", "host"), anyMap(hosts)}} {
			files, _ := filepath.Glob(filepath.Join(src, part.dir, "*.json"))
			if len(part.got) != len(files) {
				t.Errorf("%s@1 brings %d of %s, its sources hold %d: rebuild it", name, len(part.got), part.dir, len(files))
			}
			for _, f := range files {
				b, err := os.ReadFile(f)
				need(t, err)
				if _, ok := part.got[strings.TrimSuffix(filepath.Base(f), ".json")]; !ok {
					t.Errorf("%s@1 does not bring %s/%s: rebuild it", name, part.dir, filepath.Base(f))
				}
				hex := strings.TrimPrefix(core.HashBytes(b), "sha256:")
				if _, err := os.Stat(filepath.Join(sealedNeutral(t, name), "blobs", hex[:2], hex)); err != nil {
					t.Errorf("%s@1 does not carry %s/%s byte for byte: rebuild it", name, part.dir, filepath.Base(f))
				}
			}
		}
	}

	r := testrepo.New(t)
	r.Use(t)
	c := cockpit.New(cockpit.Start{})
	for _, name := range sealedPackages {
		inst, err := workflowmod.Install(context.Background(), c, workflowmod.InstallRequest{Path: sealedNeutral(t, name)})
		if err != nil || inst.Allowed {
			t.Fatalf("install %s@1 without --allow: want it installed, not admitted: %+v %v", name, inst, err)
		}
	}
	if _, err := c.Say(context.Background(), cockpit.SayRequest{Subject: "urn:kton:lane:a", Template: "lane",
		Fields: map[string]string{"session": "a", "key": packageKey, "branch": "a", "areas": "a"}}); err == nil {
		t.Error("say lane before lane@1 is admitted: want it refused")
	}
}
