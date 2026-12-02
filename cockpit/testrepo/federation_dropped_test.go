package testrepo

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/kton-protocol/kton-cockpit/cockpit/source"
	"github.com/kton-protocol/kton-cockpit/internal/binaries"
)

// A source whose store holds a record its own load would refuse (here a claim line without its
// signature) does not give a clean-looking union with that record silently missing: the union reads
// every record on disk and judges it as Add does, so it fails naming the record, as a plankton record
// that does not load fails it (kton-review F1 on #198).
func TestFederation_ARecordASourceCannotLoadFailsTheUnion(t *testing.T) {
	theirs := New(t)
	tc := theirs.Config(t)
	if _, err := binaries.New(tc).Annotate(context.Background(), "urn:example:x", "working-on",
		map[string]string{"step": "a", "by-session": SessionID}, tc.NektonKey, nil); err != nil {
		t.Fatal(err)
	}
	var store string
	filepath.WalkDir(tc.NektonDir, func(p string, d os.DirEntry, err error) error {
		if err == nil && strings.HasSuffix(p, ".nekton.jsonl") {
			if b, _ := os.ReadFile(p); len(b) > 0 {
				store = p
			}
		}
		return nil
	})
	if store == "" {
		t.Fatal("no nekton store file with a record")
	}
	b, err := os.ReadFile(store)
	if err != nil {
		t.Fatal(err)
	}
	first := strings.SplitN(strings.TrimSpace(string(b)), "\n", 2)[0]
	var line map[string]any
	if err := json.Unmarshal([]byte(first), &line); err != nil {
		t.Fatal(err)
	}
	stripped := false
	var strip func(v any)
	strip = func(v any) {
		if m, ok := v.(map[string]any); ok {
			if _, has := m["signatures"]; has {
				m["signatures"] = []any{}
				stripped = true
			}
			for _, x := range m {
				strip(x)
			}
		}
	}
	strip(line)
	if !stripped {
		t.Fatalf("no signatures in the store line: %s", first)
	}
	out, _ := json.Marshal(line)
	f, err := os.OpenFile(store, os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		t.Fatal(err)
	}
	f.Write(append(out, '\n'))
	f.Close()

	ours := New(t)
	oc := ours.Config(t)
	var spec source.Spec
	sb, _ := json.Marshal(map[string]string{"name": "theirs", "kind": "dir", "path": tc.RepoRoot})
	if err := json.Unmarshal(sb, &spec); err != nil {
		t.Fatal(err)
	}
	oc.Raw.Federation.Sources = []source.Spec{spec}
	_, err = binaries.New(oc).About(context.Background(), "urn:example:x")
	if err == nil || !strings.Contains(err.Error(), "source theirs") {
		t.Errorf("a source with a record that does not load: want the union refused naming the source, got %v", err)
	}
}

// A source whose store holds a line that does not parse (half a line, as a torn write leaves) fails the
// union naming the source, rather than giving a union that looks whole without that record (kton-review
// F2 on #200; nekton Registry.Unreadable, kton v0.4.2).
func TestFederation_ALineASourceCannotParseFailsTheUnion(t *testing.T) {
	theirs := New(t)
	tc := theirs.Config(t)
	if _, err := binaries.New(tc).Annotate(context.Background(), "urn:example:x", "working-on",
		map[string]string{"step": "a", "by-session": SessionID}, tc.NektonKey, nil); err != nil {
		t.Fatal(err)
	}
	var store string
	filepath.WalkDir(tc.NektonDir, func(p string, d os.DirEntry, err error) error {
		if err == nil && strings.HasSuffix(p, ".nekton.jsonl") {
			if b, _ := os.ReadFile(p); len(b) > 0 {
				store = p
			}
		}
		return nil
	})
	if store == "" {
		t.Fatal("no nekton store file with a record")
	}
	b, err := os.ReadFile(store)
	if err != nil {
		t.Fatal(err)
	}
	first := strings.SplitN(strings.TrimSpace(string(b)), "\n", 2)[0]
	f, err := os.OpenFile(store, os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		t.Fatal(err)
	}
	f.WriteString(first[:len(first)/2] + "\n") // half of a line
	f.Close()

	ours := New(t)
	oc := ours.Config(t)
	var spec source.Spec
	sb, _ := json.Marshal(map[string]string{"name": "theirs", "kind": "dir", "path": tc.RepoRoot})
	if err := json.Unmarshal(sb, &spec); err != nil {
		t.Fatal(err)
	}
	oc.Raw.Federation.Sources = []source.Spec{spec}
	_, err = binaries.New(oc).About(context.Background(), "urn:example:x")
	if err == nil || !strings.Contains(err.Error(), "source theirs") || !strings.Contains(err.Error(), "do not parse") {
		t.Errorf("a source with a line that does not parse: want the union refused naming the source, got %v", err)
	}
}

// The read path of the kernel indexes a signed record that is not a foton, which Add refuses
// (registry.CheckAdmissible). A source holding one fails the union naming the source, as the copy the
// union used to be failed on its Add.
func TestFederation_ARecordAddWouldRefuseFailsTheUnion(t *testing.T) {
	ctx := context.Background()
	theirs := New(t)
	tc := theirs.Config(t)
	if _, err := binaries.New(tc).Author(ctx, work(t, theirs)); err != nil {
		t.Fatal(err)
	}
	payload := []byte(`{"_type":"https://in-toto.io/Statement/v1","predicate":{},"predicateType":"https://example.org/not-a-foton","subject":[]}`)
	env := map[string]any{"payloadType": "application/vnd.in-toto+json",
		"payload":    base64.StdEncoding.EncodeToString(payload),
		"signatures": []map[string]string{{"keyid": "k", "sig": "c2ln"}}}
	b, _ := json.Marshal(map[string]any{"envelope": env})
	sum := sha256.Sum256(payload)
	obj := filepath.Join(tc.PlanktonDir, "objects", "sha256", hex.EncodeToString(sum[:])+".json")
	if err := os.WriteFile(obj, b, 0o644); err != nil {
		t.Fatal(err)
	}

	ours := New(t)
	oc := ours.Config(t)
	withSource(t, oc, "theirs", tc.RepoRoot)
	_, err := binaries.OpenUnion(ctx, oc)
	if err == nil || !strings.Contains(err.Error(), "source theirs") {
		t.Errorf("a source with a record Add refuses: want the union refused naming the source, got %v", err)
	}
}

// The union is the kernels' union of the registries where they are: a read copies nothing into the cache
// and writes nothing into the own registry or a source.
func TestFederation_TheUnionIsReadInPlace(t *testing.T) {
	ctx := context.Background()
	cache := t.TempDir()
	t.Setenv("XDG_CACHE_HOME", cache)
	theirs := New(t)
	tc := theirs.Config(t)
	a, err := binaries.New(tc).Author(ctx, work(t, theirs))
	if err != nil {
		t.Fatal(err)
	}
	ours := New(t)
	oc := ours.Config(t)
	if _, err := binaries.New(oc).Annotate(ctx, "urn:example:x", "working-on",
		map[string]string{"step": "a", "by-session": SessionID}, oc.NektonKey, nil); err != nil {
		t.Fatal(err)
	}
	withSource(t, oc, "theirs", tc.RepoRoot)
	own, src := files(t, filepath.Join(ours.Root, ".kton")), files(t, filepath.Join(theirs.Root, ".kton"))
	if d, err := binaries.New(oc).FotonByID(ctx, a.ID); err != nil || d.ID != a.ID {
		t.Fatalf("the source's record is not read through the union: %v", err)
	}
	if after := files(t, filepath.Join(ours.Root, ".kton")); after != own {
		t.Fatalf("reading the union wrote into the own registry:\nbefore\n%s\nafter\n%s", own, after)
	}
	if after := files(t, filepath.Join(theirs.Root, ".kton")); after != src {
		t.Fatalf("reading the union wrote into the source:\nbefore\n%s\nafter\n%s", src, after)
	}
	filepath.WalkDir(cache, func(p string, d os.DirEntry, err error) error {
		if err == nil && strings.HasPrefix(d.Name(), "union") {
			t.Errorf("a read left a union copy in the cache: %s", p)
		}
		return nil
	})
}

// waitingClaim makes a repository holding one claim chained into a scope whose seed it does not hold (its
// line taken out of the store, as a partial mirror leaves it): the kernel holds the claim waiting. It returns
// the repository, the claim and the store file that holds it.
func waitingClaim(t *testing.T) (*Repo, string, string) {
	t.Helper()
	r := New(t)
	scope := r.SeedScope(t, "review")
	id := r.ChainClaimDirectly(t, "sha256:"+strings.Repeat("a", 64), scope, scope, "waits")
	var store string
	filepath.WalkDir(filepath.Join(r.Root, ".kton", "nekton"), func(p string, d os.DirEntry, err error) error {
		if err != nil || !strings.HasSuffix(p, ".nekton.jsonl") {
			return nil
		}
		b, _ := os.ReadFile(p)
		var keep []string
		for _, line := range strings.Split(strings.TrimSpace(string(b)), "\n") {
			var l struct {
				ClaimID string `json:"claimId"`
			}
			json.Unmarshal([]byte(line), &l)
			if l.ClaimID == scope {
				continue
			}
			if l.ClaimID == id {
				store = p
			}
			keep = append(keep, line)
		}
		if err := os.WriteFile(p, []byte(strings.Join(keep, "\n")+"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		return nil
	})
	if store == "" {
		t.Fatalf("no store line for the claim %s", id)
	}
	return r, id, store
}

// appendLine appends line, changed by edit, to the store file.
func appendLine(t *testing.T, store, claimID string, edit func(env map[string]any)) {
	t.Helper()
	b, err := os.ReadFile(store)
	if err != nil {
		t.Fatal(err)
	}
	for _, line := range strings.Split(strings.TrimSpace(string(b)), "\n") {
		var l map[string]any
		if json.Unmarshal([]byte(line), &l) != nil || l["claimId"] != claimID {
			continue
		}
		edit(l["envelope"].(map[string]any))
		out, _ := json.Marshal(l)
		f, err := os.OpenFile(store, os.O_APPEND|os.O_WRONLY, 0o644)
		if err != nil {
			t.Fatal(err)
		}
		f.Write(append(out, '\n'))
		f.Close()
		return
	}
	t.Fatalf("no line of %s in %s", claimID, store)
}

// mirror copies r's registries into a new directory, as a second source holding the same records.
func mirror(t *testing.T, r *Repo) string {
	t.Helper()
	dst := filepath.Join(t.TempDir(), "mirror")
	if err := os.MkdirAll(filepath.Join(dst, ".kton"), 0o755); err != nil {
		t.Fatal(err)
	}
	if out, err := exec.Command("cp", "-r", filepath.Join(r.Root, ".kton", "nekton"), filepath.Join(dst, ".kton")).CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	return dst
}

// unionOf opens the union of a fresh repository with the named sources.
func unionOf(t *testing.T, sources map[string]string) (*binaries.Union, error) {
	t.Helper()
	oc := New(t).Config(t)
	for _, name := range []string{"a", "b"} {
		if p, ok := sources[name]; ok {
			withSource(t, oc, name, p)
		}
	}
	return binaries.OpenUnion(context.Background(), oc)
}

// A claim waiting for a seed no registry holds, mirrored by two sources, is two lines the kernel holds
// waiting (Dropped 2, Deferred 1), not a refused line: the union is whole (kton-review F1 on #328).
func TestFederation_AClaimWaitingInTwoSourcesDoesNotFailTheUnion(t *testing.T) {
	a, id, _ := waitingClaim(t)
	u, err := unionOf(t, map[string]string{"a": a.Root, "b": mirror(t, a)})
	if err != nil {
		t.Fatalf("a mirrored waiting claim failed the union: %v", err)
	}
	if _, _, ok := u.Nekton.DeferredClaim(id); !ok {
		t.Fatalf("the claim is not held waiting in the union")
	}
}

// A co-signed waiting claim is two lines in one store, one claim waiting: the union is whole.
func TestFederation_ACoSignedWaitingClaimDoesNotFailTheUnion(t *testing.T) {
	a, id, store := waitingClaim(t)
	appendLine(t, store, id, func(env map[string]any) {
		env["signatures"] = append(env["signatures"].([]any), map[string]any{"keyid": "cosigner", "sig": "c2ln"})
	})
	if _, err := unionOf(t, map[string]string{"a": a.Root}); err != nil {
		t.Fatalf("a co-signed waiting claim failed the union: %v", err)
	}
}

// A line the kernel refuses is still named beside waiting lines, even when it carries the id of the claim
// that waits: an unsigned copy of it is not counted as waiting.
func TestFederation_ARefusedLineBesideAWaitingClaimFailsTheUnion(t *testing.T) {
	a, id, store := waitingClaim(t)
	b := mirror(t, a)
	rel, err := filepath.Rel(a.Root, store)
	if err != nil {
		t.Fatal(err)
	}
	appendLine(t, filepath.Join(b, rel), id, func(env map[string]any) { env["signatures"] = []any{} })
	_, err = unionOf(t, map[string]string{"a": a.Root, "b": b})
	if err == nil || !strings.Contains(err.Error(), "source b") || !strings.Contains(err.Error(), "refused") {
		t.Fatalf("want the union refused naming source b, got %v", err)
	}
}

// A plankton object that does not load (corrupt bytes) fails the union naming the source: the kernel skips
// and counts it (Degraded), and a partial union must not pass for a whole one.
func TestFederation_ACorruptObjectInASourceFailsTheUnion(t *testing.T) {
	theirs := New(t)
	tc := theirs.Config(t)
	if _, err := binaries.New(tc).Author(context.Background(), work(t, theirs)); err != nil {
		t.Fatal(err)
	}
	obj := filepath.Join(tc.PlanktonDir, "objects", "sha256", strings.Repeat("e", 64)+".json")
	if err := os.WriteFile(obj, []byte("{not json"), 0o644); err != nil {
		t.Fatal(err)
	}
	_, err := unionOf(t, map[string]string{"a": theirs.Root})
	if err == nil || !strings.Contains(err.Error(), "source a") || !strings.Contains(err.Error(), "skipped") {
		t.Fatalf("want the union refused naming source a, got %v", err)
	}
}

// A signed line whose stored claimId names the waiting claim but whose envelope derives another claim (a
// planted id) is refused, not counted as waiting: the union counts a line as waiting by the id its envelope
// derives, never by the stored field (kton-review N2 on #328).
func TestFederation_APlantedIdBesideAWaitingClaimFailsTheUnion(t *testing.T) {
	a, id, store := waitingClaim(t)
	other := New(t)
	oc := other.Config(t)
	if _, err := binaries.New(oc).Annotate(context.Background(), "urn:example:planted", "working-on",
		map[string]string{"step": "p", "by-session": SessionID}, oc.NektonKey, nil); err != nil {
		t.Fatal(err)
	}
	var planted map[string]any
	filepath.WalkDir(oc.NektonDir, func(p string, d os.DirEntry, err error) error {
		if err != nil || planted != nil || !strings.HasSuffix(p, ".nekton.jsonl") {
			return nil
		}
		b, _ := os.ReadFile(p)
		for _, line := range strings.Split(strings.TrimSpace(string(b)), "\n") {
			var l map[string]any
			if json.Unmarshal([]byte(line), &l) == nil && l["envelope"] != nil {
				planted = l
				return nil
			}
		}
		return nil
	})
	if planted == nil {
		t.Fatal("no signed claim line to plant")
	}
	if planted["claimId"] == id {
		t.Fatal("the planted claim is the waiting one")
	}
	planted["claimId"] = id
	b := mirror(t, a)
	rel, err := filepath.Rel(a.Root, store)
	if err != nil {
		t.Fatal(err)
	}
	out, _ := json.Marshal(planted)
	f, err := os.OpenFile(filepath.Join(b, rel), os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		t.Fatal(err)
	}
	f.Write(append(out, '\n'))
	f.Close()
	_, err = unionOf(t, map[string]string{"a": a.Root, "b": b})
	if err == nil || !strings.Contains(err.Error(), "source b") || !strings.Contains(err.Error(), "refused") {
		t.Fatalf("want the union refused naming source b, got %v", err)
	}
}
