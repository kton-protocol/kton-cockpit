package cockpit

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/kton-protocol/kton-cockpit/cockpit/testrepo"
)

// A ref field takes a whole id or an IRI and nothing else, in every form of say (coordination 20cdcf99,
// v0.5.28 dry run): bare hex was signed as a literal the index answered with, while sha256:1234 was
// refused. A refused value writes nothing, nor the rest of its batch; a bare hex prefix of a claim is
// answered with the whole id.
func TestSay_ARefFieldTakesAWholeIDOrAnIRI(t *testing.T) {
	r := testrepo.New(t)
	r.Write(t, ".kton/templates/cites.json", `{"name": "cites", "target": "either",
  "predicate": "https://example.org/cites", "fields": {"cites": {"type": "ref", "required": true}, "note": {"type": "string"}}}`)
	raw := testrepo.DefaultConfig()
	raw.Claims.AllowedTemplates = append(raw.Claims.AllowedTemplates, "cites")
	r.WriteConfig(t, raw)
	r.Use(t)
	ctx := context.Background()
	c := New(Start{})
	subj := "sha256:" + strings.Repeat("b", 64)
	say := func(cites string) (*SayResult, error) {
		return c.Say(ctx, SayRequest{Subject: subj, Template: "cites", Fields: map[string]string{"cites": cites}})
	}
	first, err := say(subj)
	if err != nil {
		t.Fatalf("a whole id: %v", err)
	}
	count := func() int {
		t.Helper()
		a, err := c.Ask(ctx, AskRequest{Query: "about", Ref: subj})
		if err != nil {
			t.Fatal(err)
		}
		return len(a.Claims)
	}
	before := count()
	refused := func(what string, err error, hint string) {
		t.Helper()
		var ref *Refusal
		if !errors.As(err, &ref) || ref.Code != "argument" {
			t.Fatalf("%s: want an argument refusal, got %v", what, err)
		}
		if hint != "" && !strings.Contains(ref.Reason, hint) {
			t.Errorf("%s: the refusal names the whole id %s: %s", what, hint, ref.Reason)
		}
	}
	bare := strings.TrimPrefix(first.ClaimID, "sha256:")[:8]
	_, err = say(bare)
	refused("bare hex", err, first.ClaimID)
	_, err = say("sha256:1234")
	refused("a short id", err, "")
	for _, v := range []string{"a note", "data.txt", "ex:thing", strings.Repeat("c", 64)} {
		_, err = say(v)
		refused(v, err, "")
	}
	_, err = c.SayBatch(ctx, SayBatchRequest{Claims: []SayRequest{
		{Subject: subj, Template: "cites", Fields: map[string]string{"cites": first.ClaimID}},
		{Subject: subj, Template: "cites", Fields: map[string]string{"cites": bare}},
	}})
	refused("a batch with bare hex", err, first.ClaimID)
	if err != nil && !strings.Contains(err.Error(), "claim 2") {
		t.Errorf("a batch's refusal names the line: %v", err)
	}
	if n := count(); n != before {
		t.Errorf("nothing refused is written, nor the rest of its batch: %d claims, %d before", n, before)
	}
	// A string field is not a ref: bare hex there is text, as it was.
	if _, err := c.Say(ctx, SayRequest{Subject: subj, Template: "cites", Fields: map[string]string{"cites": first.ClaimID, "note": bare}}); err != nil {
		t.Errorf("bare hex in a string field: %v", err)
	}
	// An IRI names something as a subject may (nekton's spec, section 2.1: a Ref is a hash or a uri).
	for _, v := range []string{"https://example.org/paper/1", "urn:example:item", "oci://alpine@sha256:" + strings.Repeat("d", 64)} {
		if _, err := say(v); err != nil {
			t.Errorf("the IRI %s: %v", v, err)
		}
	}
	if _, err := c.SayBatch(ctx, SayBatchRequest{Claims: []SayRequest{
		{Subject: subj, Template: "cites", Fields: map[string]string{"cites": first.ClaimID}},
		{Subject: subj, Template: "cites", Fields: map[string]string{"cites": "https://example.org/paper/2"}},
	}}); err != nil {
		t.Errorf("a batch of a whole id and an IRI: %v", err)
	}
}
