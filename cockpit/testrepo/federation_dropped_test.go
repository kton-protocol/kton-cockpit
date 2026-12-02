package testrepo

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"os"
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
