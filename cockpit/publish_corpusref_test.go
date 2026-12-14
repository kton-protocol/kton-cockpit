package cockpit

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/kton-protocol/kton-cockpit/cockpit/testrepo"
)

// A corpus entry is a whole id or an IRI, as a ref field of say takes (SPEC §7.1): an empty entry, bare
// hex, a short id or other text is refused before anything is written, naming the entry, and a short id
// or bare hex that one record begins with is answered with that whole id. A refused publish writes no
// corpus manifest, records nothing and commits nothing.
func TestPublish_ACorpusEntryIsAWholeIDOrAnIRI(t *testing.T) {
	r := testrepo.New(t)
	r.Use(t)
	basis := publishOne(t, r)
	r.Write(t, "data/derived.csv", "built on the above\n")
	ctx := context.Background()
	c := New(Start{})
	publish := func(corpus ...string) (*PublishResult, error) {
		return c.Publish(ctx, PublishRequest{
			Inputs:  []string{"data/out.csv"},
			Outputs: []string{"data/derived.csv"},
			Cmd:     "derive from data/out.csv",
			Corpus:  corpus,
		})
	}
	head := r.HeadSHA(t)
	refused := func(what string, err error, entry, hint string) {
		t.Helper()
		var ref *Refusal
		if !errors.As(err, &ref) || ref.Code != "argument" {
			t.Fatalf("%s: want an argument refusal, got %v", what, err)
		}
		if !strings.Contains(ref.Reason, entry) {
			t.Errorf("%s: the refusal names the entry %s: %s", what, entry, ref.Reason)
		}
		if hint != "" && !strings.Contains(ref.Reason, hint) {
			t.Errorf("%s: the refusal names the whole id %s: %s", what, hint, ref.Reason)
		}
	}
	_, err := publish("")
	refused("an empty entry", err, `corpus entry 1 = ""`, "")
	_, err = publish(basis.FotonID, "")
	refused("an empty second entry", err, `corpus entry 2 = ""`, "")
	bare := strings.TrimPrefix(basis.FotonID, "sha256:")[:8]
	_, err = publish(bare)
	refused("bare hex", err, bare, basis.FotonID)
	short := basis.FotonID[:15]
	_, err = publish(short)
	refused("a short id", err, short, basis.FotonID)
	for _, v := range []string{"sha256:1234", "a note", "data/out.csv", "ex:thing", strings.Repeat("c", 64), " " + basis.FotonID} {
		_, err = publish(v)
		refused(v, err, "corpus entry 1", "")
	}
	// A whole id the kernel would fold into its normal form is refused too, naming that form: the entry is
	// recorded as given, and a reader follows the normal form (kton-review F1 on #619).
	hexPart := strings.TrimPrefix(basis.FotonID, "sha256:")
	for _, v := range []string{"SHA256:" + hexPart, "sha256:" + strings.ToUpper(hexPart), basis.FotonID + " "} {
		_, err = publish(v)
		refused(v, err, "corpus entry 1", basis.FotonID)
	}
	// Through the MCP handler the refusal is the same.
	res, _, err := Publish(ctx, nil, PublishRequest{Inputs: []string{"data/out.csv"}, Outputs: []string{"data/derived.csv"},
		Cmd: "derive from data/out.csv", Corpus: []string{""}})
	if err != nil || !res.IsError || !strings.Contains(errText(res), `corpus entry 1 = ""`) {
		t.Errorf("cockpit_publish with an empty corpus entry: want it refused naming the entry, got %v %s", err, errText(res))
	}
	if got := r.HeadSHA(t); got != head {
		t.Errorf("a refused publish committed: HEAD %s, was %s", got, head)
	}
	if _, err := os.Stat(filepath.Join(r.Root, "corpus")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("a refused publish wrote a corpus manifest: %v", err)
	}

	// A whole id and an IRI are taken, and recorded as given.
	iri := "https://example.org/paper/1"
	ok, err := publish(basis.FotonID, iri)
	if err != nil {
		t.Fatalf("a whole id and an IRI: %v", err)
	}
	f, err := c.Foton(ctx, ok.FotonID)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(f.Corpus, []string{basis.FotonID, iri}) {
		t.Errorf("the recorded corpus: %v", f.Corpus)
	}
}
