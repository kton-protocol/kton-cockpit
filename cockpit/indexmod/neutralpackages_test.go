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
	"sort"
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

// packageKey is the key id of the kton-cockpit package key, which seals listen@1 and these packages.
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
}

func newNeutralRepo(t *testing.T, image string) *neutralRepo {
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
	n := &neutralRepo{r: r, c: cockpit.New(cockpit.Start{}), own: core.KeyIDHex(pk), lead: ids["lead"], peer: ids["peer"]}
	n.ownAgent, n.peerAg = "https://kton.dev/agent/"+n.own, "https://kton.dev/agent/"+n.peer
	for _, name := range neutralPackages {
		inst, err := workflowmod.Install(ctx, n.c, workflowmod.InstallRequest{Path: sealedNeutral(t, name), Allow: true})
		if err != nil || !inst.Allowed {
			t.Fatalf("install %s@1 --allow: %+v %v", name, inst, err)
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
	n.say(t, "", "member", n.ownAgent, map[string]string{"branch": "member/own"})

	for _, c := range []struct {
		template, subject string
		fields            map[string]string
	}{
		{"decides", prop, map[string]string{"outcome": "maybe"}},
		{"reviews", root, map[string]string{"verdict": "maybe", "ref": "x"}},
		{"lane", "urn:kton:lane:beta", map[string]string{"session": "b", "key": n.peer, "branch": "b", "areas": "x", "state": "paused"}},
		{"member", n.ownAgent, map[string]string{"branch": "b", "state": "gone"}},
	} {
		if _, err := n.c.Say(context.Background(), cockpit.SayRequest{Subject: c.subject, Template: c.template, Fields: c.fields}); err == nil {
			t.Errorf("say %s %v: want the value outside the enum refused", c.template, c.fields)
		}
	}
}

// decisions@1 declares exactly one control of kind decision, decide, which signs decides; withdraw signs
// withdraws and is not a decision, so a window finds the decide control by its kind alone (ADR-035 section 3).
func TestNeutralPackages_DecisionsHasOneDecisionControl(t *testing.T) {
	p, err := scope.Open(sealedNeutral(t, "decisions"))
	need(t, err)
	rev, _, err := p.Sealed()
	need(t, err)
	cs, err := rev.Controls()
	need(t, err)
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
	for _, name := range []string{"threads", "lane", "member"} {
		if _, err := os.Stat(filepath.Join(neutralSource(t, name), "controls")); err == nil {
			t.Errorf("%s brings controls: only decisions does", name)
		}
	}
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
	for _, name := range neutralPackages {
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
	if files < 4*3 {
		t.Fatalf("read %d files of the packages: the sources are missing", files)
	}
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

func need(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

// The shipped builds are the sources sealed with the kton-cockpit package key: each passes ktonpkg's check, has
// one revision, 1, whose seal verifies under that key alone, and brings exactly the templates, queries and
// controls its sources hold, byte for byte. Each installs as it is; admitting it stays the operator's
// --allow, as for listen@1 (SPEC §8.1).
func TestNeutralPackages_TheSealedBuildsAreTheSourcesSealedWithThePackageKey(t *testing.T) {
	for _, name := range neutralPackages {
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
		if rev.Label != "1" || seal.Signer != packageKey {
			t.Errorf("%s@1: revision %q sealed by %q, want revision 1 sealed by %s", name, rev.Label, seal.Signer, packageKey)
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
			var want scope.Control
			need(t, json.Unmarshal(b, &want))
			if got, ok := cs[strings.TrimSuffix(filepath.Base(f), ".json")]; !ok || !reflect.DeepEqual(got, want) {
				t.Errorf("%s@1 does not bring controls/%s as written: rebuild it", name, filepath.Base(f))
			}
		}
	}

	r := testrepo.New(t)
	r.Use(t)
	c := cockpit.New(cockpit.Start{})
	for _, name := range neutralPackages {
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
