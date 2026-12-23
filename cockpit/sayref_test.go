package cockpit

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/kton-protocol/kton-cockpit/cockpit/testrepo"
	"github.com/kton-protocol/kton-cockpit/internal/binaries"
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

// A ref field also takes a CURIE or a term the repository's alias file resolves, and signs what the kernel
// signs for it: the full IRI (kton #354, kton v0.5.6). A prefix the alias file does not declare is refused
// naming the prefix and the file, in a single say and in a batch, and nothing of the batch is written.
func TestSay_ARefFieldTakesACURIETheAliasFileResolves(t *testing.T) {
	r := testrepo.New(t)
	r.Write(t, ".kton/templates/cites.json", `{"name": "cites", "target": "either",
  "predicate": "https://example.org/cites", "fields": {"cites": {"type": "ref", "required": true}}}`)
	r.Write(t, ".kton/aliases.json", `{"prefixes": {"ex": "https://example.org/thing/"}, "terms": {"baseline": "https://example.org/thing/baseline"}}`)
	raw := testrepo.DefaultConfig()
	raw.Claims.AllowedTemplates = append(raw.Claims.AllowedTemplates, "cites")
	r.WriteConfig(t, raw)
	r.Use(t)
	ctx := context.Background()
	c := New(Start{})
	subj := "sha256:" + strings.Repeat("b", 64)
	line := func(cites string) SayRequest {
		return SayRequest{Subject: subj, Template: "cites", Fields: map[string]string{"cites": cites}}
	}
	signed := func() map[string]any {
		t.Helper()
		a, err := c.Ask(ctx, AskRequest{Query: "about", Ref: subj})
		if err != nil {
			t.Fatal(err)
		}
		out := map[string]any{}
		for _, cl := range a.Claims {
			if o, ok := cl.Object.(map[string]any); ok {
				out[cl.ID] = o["cites"]
			}
		}
		return out
	}
	for v, want := range map[string]string{
		"ex:paper-1": "https://example.org/thing/paper-1",
		"baseline":   "https://example.org/thing/baseline",
	} {
		res, err := c.Say(ctx, line(v))
		if err != nil {
			t.Errorf("%s, which the alias file resolves: %v", v, err)
			continue
		}
		if got := signed()[res.ClaimID]; got != want {
			t.Errorf("%s is signed as %v, want the IRI it resolves to, %s", v, got, want)
		}
	}
	if _, err := c.SayBatch(ctx, SayBatchRequest{Claims: []SayRequest{line(subj), line("ex:paper-2")}}); err != nil {
		t.Errorf("a batch of a whole id and a CURIE: %v", err)
	}

	before := len(signed())
	refused := func(what string, err error) {
		t.Helper()
		var ref *Refusal
		if !errors.As(err, &ref) || ref.Code != "argument" {
			t.Fatalf("%s: want an argument refusal, got %v", what, err)
		}
		if !strings.Contains(ref.Reason, `prefix "nope"`) || !strings.Contains(ref.Reason, ".kton/aliases.json") {
			t.Errorf("%s: the refusal names the prefix and where aliases are declared: %s", what, ref.Reason)
		}
	}
	_, err := c.Say(ctx, line("nope:thing"))
	refused("an undeclared prefix", err)
	_, err = c.SayBatch(ctx, SayBatchRequest{Claims: []SayRequest{line("ex:paper-3"), line("nope:thing")}})
	refused("a batch with an undeclared prefix", err)
	if err != nil && !strings.Contains(err.Error(), "claim 2") {
		t.Errorf("a batch's refusal names the line: %v", err)
	}
	if n := len(signed()); n != before {
		t.Errorf("nothing refused is written, nor the rest of its batch: %d claims, %d before", n, before)
	}
}

// A content node, https://kton.dev/o/<64 hex> as the threads and lane queries print a thread, is the record or
// claim sha256:<hex>: as the subject and in a ref field say signs the id, so an answer said about a thread as
// new-for prints it is about the thread's id and is listed under it (v0.5.46, real use: the thread view said "No
// answer yet" and listed the answer as a thread of its own).
func TestSay_AContentNodeIsSignedAsTheIDItNames(t *testing.T) {
	r := testrepo.New(t)
	r.Write(t, ".kton/templates/cites.json", `{"name": "cites", "target": "either",
  "predicate": "https://example.org/cites", "fields": {"cites": {"type": "ref", "required": true}, "note": {"type": "string"}}}`)
	raw := testrepo.DefaultConfig()
	raw.Claims.AllowedTemplates = append(raw.Claims.AllowedTemplates, "cites")
	r.WriteConfig(t, raw)
	r.Use(t)
	ctx := context.Background()
	c := New(Start{})
	hex := strings.Repeat("b", 64)
	other := strings.Repeat("d", 64)
	node := "https://kton.dev/o/" + strings.ToUpper(hex)
	fields := map[string]string{"cites": "https://kton.dev/o/" + other, "note": "https://kton.dev/o/" + other}
	res, err := c.Say(ctx, SayRequest{Subject: node, Template: "cites", Fields: fields})
	if err != nil {
		t.Fatalf("say about a content node: %v", err)
	}
	if fields["cites"] != "https://kton.dev/o/"+other {
		t.Errorf("say rewrote the caller's fields: %v", fields)
	}
	a, err := c.Ask(ctx, AskRequest{Query: "about", Ref: "sha256:" + hex})
	if err != nil {
		t.Fatal(err)
	}
	var got *binaries.ClaimAxis
	for i := range a.Claims {
		if a.Claims[i].ID == res.ClaimID {
			got = &a.Claims[i]
		}
	}
	if got == nil {
		t.Fatalf("ask about sha256:%s does not find the claim said about %s: %+v", hex, node, a.Claims)
	}
	o, _ := json.Marshal(got.Object)
	if !strings.Contains(string(o), `"cites":"sha256:`+other+`"`) {
		t.Errorf("the ref field is signed as the id it names: %s", o)
	}
	if !strings.Contains(string(o), `"note":"https://kton.dev/o/`+other+`"`) {
		t.Errorf("a string field keeps its text: %s", o)
	}
	for _, v := range []string{"https://kton.dev/o/" + hex[:63], "https://kton.dev/o/" + hex + "/x"} {
		if id, ok := contentNodeID(v); ok {
			t.Errorf("%s is no content node, got %s", v, id)
		}
	}
}
