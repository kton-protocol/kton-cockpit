package cockpit

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/kton-protocol/kton-cockpit/cockpit/source"
	"github.com/kton-protocol/kton-cockpit/cockpit/testrepo"
	"github.com/kton-protocol/kton-cockpit/internal/binaries"
)

// citesTemplate allows a template with two ref fields and a string field in r.
func citesTemplate(t *testing.T, r *testrepo.Repo, sources ...source.Spec) {
	t.Helper()
	r.Write(t, ".kton/templates/cites.json", `{"name": "cites", "target": "either",
  "predicate": "https://example.org/cites", "fields": {"cites": {"type": "ref", "required": true}, "also": {"type": "ref"}, "note": {"type": "string"}}}`)
	raw := testrepo.DefaultConfig()
	raw.Claims.AllowedTemplates = append(raw.Claims.AllowedTemplates, "cites")
	raw.Federation.Sources = sources
	r.WriteConfig(t, raw)
}

func dirSource(t *testing.T, name, path string) source.Spec {
	t.Helper()
	var spec source.Spec
	b, _ := json.Marshal(map[string]string{"name": name, "kind": "dir", "path": path})
	if err := json.Unmarshal(b, &spec); err != nil {
		t.Fatal(err)
	}
	return spec
}

// A ref field whose whole id names nothing a say can see is said and named (userinterface's dry run on v0.5.27:
// an id completed by hand from ask's short form signed silently): one warning per such field in the
// answer, and the claim stored. A ref to a claim, a record or a file a record names, in the own registries
// or in a federation source, and an IRI, warn nothing; a ref the own registries hold reads no source.
func TestSay_ARefToNothingIsSaidAndNamed(t *testing.T) {
	ctx := context.Background()
	theirs := testrepo.New(t)
	theirs.Use(t)
	citesTemplate(t, theirs)
	subj := "sha256:" + strings.Repeat("b", 64)
	their, err := New(Start{}).Say(ctx, SayRequest{Subject: subj, Template: "cites", Fields: map[string]string{"cites": "https://example.org/paper/1"}})
	if err != nil {
		t.Fatal(err)
	}

	r := testrepo.New(t)
	citesTemplate(t, r, dirSource(t, "theirs", theirs.Root))
	r.Use(t)
	c := New(Start{})
	r.Write(t, "data/in.csv", "id\n1\n")
	r.Write(t, "data/out.csv", "id\n2\n")
	pub, err := c.Publish(ctx, PublishRequest{Inputs: []string{"data/in.csv"}, Outputs: []string{"data/out.csv"}, Cmd: "iq check"})
	if err != nil {
		t.Fatal(err)
	}
	first, err := c.Say(ctx, SayRequest{Subject: subj, Template: "cites", Fields: map[string]string{"cites": pub.FotonID}})
	if err != nil {
		t.Fatal(err)
	}
	if len(first.Warnings) != 0 {
		t.Errorf("a ref to a record: %q", first.Warnings)
	}

	// Held here: a claim, a record, a file a record names, the subject of a claim; and an IRI. No source is read.
	before := binaries.RefSourceReads.Load()
	for _, v := range []string{first.ClaimID, pub.FotonID, pub.OutputHashes["data/out.csv"], subj, "https://example.org/x"} {
		res, err := c.Say(ctx, SayRequest{Subject: subj, Template: "cites", Fields: map[string]string{"cites": v}})
		if err != nil {
			t.Fatalf("cites=%s: %v", v, err)
		}
		if len(res.Warnings) != 0 {
			t.Errorf("cites=%s is held here: %q", v, res.Warnings)
		}
	}
	if n := binaries.RefSourceReads.Load() - before; n != 0 {
		t.Errorf("refs the own registries hold read the sources %d time(s), want none", n)
	}
	// Bytes the content store keeps are held: a file a say kept, which no record names.
	blob := "sha256:" + strings.Repeat("ab", 32)
	r.Write(t, filepath.Join(".kton", "blobs", blob[7:9], blob[7:]), "kept bytes")
	if res, err := c.Say(ctx, SayRequest{Subject: subj, Template: "cites", Fields: map[string]string{"cites": blob}}); err != nil || len(res.Warnings) != 0 {
		t.Errorf("a ref to bytes in .kton/blobs is held: %v %q", err, res.Warnings)
	}
	before = binaries.RefSourceReads.Load()
	// Held by a source: found there, with one read.
	res, err := c.Say(ctx, SayRequest{Subject: subj, Template: "cites", Fields: map[string]string{"cites": their.ClaimID}})
	if err != nil || len(res.Warnings) != 0 {
		t.Errorf("a ref to a source's claim: %v %q", err, res.Warnings)
	}
	if n := binaries.RefSourceReads.Load() - before; n != 1 {
		t.Errorf("a ref only a source holds: %d source read(s), want one", n)
	}

	// Held nowhere: one line per field, naming field and id, and the claim is stored.
	nothing := "sha256:" + strings.Repeat("0123456789abcdef", 4)
	other := "sha256:" + strings.Repeat("fedcba9876543210", 4)
	res, err = c.Say(ctx, SayRequest{Subject: subj, Template: "cites", Fields: map[string]string{"cites": "sha256:" + strings.ToUpper(nothing[7:]), "also": other, "note": nothing}})
	if err != nil {
		t.Fatalf("a ref to nothing is said: %v", err)
	}
	if len(res.Warnings) != 2 || !strings.HasPrefix(res.Warnings[0], "field also: "+other+" names no claim") ||
		!strings.HasPrefix(res.Warnings[1], "field cites: "+nothing+" names no claim") {
		t.Errorf("want one warning per ref field, the string field none: %q", res.Warnings)
	}
	about, err := c.Ask(ctx, AskRequest{Query: "about", Ref: subj})
	if err != nil {
		t.Fatal(err)
	}
	stored := false
	for _, cl := range about.Claims {
		stored = stored || cl.ID == res.ClaimID
	}
	if !stored {
		t.Errorf("the claim citing nothing is not stored: %s", res.ClaimID)
	}

	// A batch: each claim its own lines, once per field.
	batch, err := c.SayBatch(ctx, SayBatchRequest{Claims: []SayRequest{
		{Subject: subj, Template: "cites", Fields: map[string]string{"cites": first.ClaimID}},
		{Subject: subj, Template: "cites", Fields: map[string]string{"cites": nothing, "also": nothing}},
		{Subject: subj, Template: "cites", Fields: map[string]string{"cites": their.ClaimID, "also": other}},
	}})
	if err != nil {
		t.Fatal(err)
	}
	got := [][]string{batch.Claims[0].Warnings, batch.Claims[1].Warnings, batch.Claims[2].Warnings}
	if len(got[0]) != 0 || len(got[1]) != 2 || len(got[2]) != 1 || !strings.HasPrefix(got[2][0], "field also: "+other) {
		t.Errorf("a batch: want no line, two, and one (also): %q", got)
	}

	// A source that cannot be read: the claim is said, and the line says the sources were not read.
	gone := testrepo.New(t)
	lost := testrepo.New(t)
	citesTemplate(t, lost, dirSource(t, "gone", gone.Root))
	if err := os.RemoveAll(filepath.Join(gone.Root, ".kton")); err != nil {
		t.Fatal(err)
	}
	lost.Use(t)
	res, err = New(Start{}).Say(ctx, SayRequest{Subject: subj, Template: "cites", Fields: map[string]string{"cites": nothing}})
	if err != nil {
		t.Fatalf("a say with an unreadable source: %v", err)
	}
	if len(res.Warnings) != 1 || !strings.Contains(res.Warnings[0], "the federation sources could not be read (") {
		t.Errorf("want the line to name the unread sources: %q", res.Warnings)
	}
}
