package cockpit

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/kton-protocol/kton-cockpit/cockpit/source"
)

func feedAsk(t *testing.T, in AskRequest) *FeedPage {
	t.Helper()
	in.Query = "feed"
	res, out, err := Ask(context.Background(), nil, in)
	if err != nil || res.IsError {
		t.Fatalf("ask feed: %v %s", err, errText(res))
	}
	return out.Feed
}

func feedIDs(p *FeedPage) map[string]string {
	ids := map[string]string{}
	for _, r := range p.Records {
		ids[r.ID] = r.Kind
	}
	return ids
}

// Query feed is the union's trusted records after a cursor, each with the key that verifies it and
// the name the trust configuration gives that key, and the cursor to ask from next: nothing again
// when nothing moved, only the new record when one arrived, every record once across pages.
func TestFeed_TheRecordsAfterACursorWithTheirSigner(t *testing.T) {
	r := describesRepo(t)
	f1 := publishOne(t, r).FotonID
	c1 := sayValue(t, f1, "describes", "the first step")

	p := feedAsk(t, AskRequest{})
	if ids := feedIDs(p); len(ids) != 2 || ids[f1] != "foton" || ids[c1] != "claim" || p.More || p.Untrusted != 0 {
		t.Fatalf("from the start: want the foton and the claim: %+v", p)
	}
	for _, rec := range p.Records {
		if len(rec.Signers) != 1 || rec.Signers[0].KeyID == "" || rec.Signers[0].Tier == "" || rec.Signers[0].Name == "" || rec.Registry != "own" || len(rec.Envelope) == 0 {
			t.Errorf("want the verifying key, its tier and name, the registry and the envelope: %+v", rec)
		}
	}

	if again := feedAsk(t, AskRequest{Cursor: p.Cursor}); len(again.Records) != 0 {
		t.Fatalf("nothing moved: want no record: %+v", again)
	}

	c2 := sayValue(t, f1, "rationale", "why it was run")
	next := feedAsk(t, AskRequest{Cursor: p.Cursor})
	if ids := feedIDs(next); len(ids) != 1 || ids[c2] != "claim" {
		t.Fatalf("one new claim: want it alone: %+v", next)
	}

	seen := map[string]int{}
	cursor := ""
	for pages := 0; ; pages++ {
		pg := feedAsk(t, AskRequest{Cursor: cursor, Limit: 1})
		for _, rec := range pg.Records {
			seen[rec.ID]++
		}
		cursor = pg.Cursor
		if !pg.More {
			break
		}
		if pages > 10 {
			t.Fatal("paging does not end")
		}
	}
	if len(seen) != 3 || seen[f1] != 1 || seen[c1] != 1 || seen[c2] != 1 {
		t.Errorf("one record per page: want each of the three once: %v", seen)
	}
}

func TestFeed_RefusesWhatItDoesNotTake(t *testing.T) {
	r := describesRepo(t)
	publishOne(t, r)
	for name, in := range map[string]AskRequest{
		"ref":    {Query: "feed", Ref: "sha256:00"},
		"filter": {Query: "feed", Filter: &AskFilter{TrustTier: "self"}},
		"cursor": {Query: "feed", Cursor: "not-a-cursor"},
		"limit":  {Query: "feed", Limit: -1},
	} {
		if res, _, _ := Ask(context.Background(), nil, in); res == nil || !res.IsError {
			t.Errorf("%s: want a refusal", name)
		}
	}
}

// A registry whose numbering changed since the cursor is read again from its start, and the page names
// it (reread) until it has been read to its end, so a reader can tell records it saw before from new ones
// by where they came from (ADR-026 section 3). A cursor from the beginning names nothing.
func TestFeed_ARenumberedRegistryIsNamedReread(t *testing.T) {
	r := describesRepo(t)
	f1 := publishOne(t, r).FotonID
	sayValue(t, f1, "describes", "one")
	sayValue(t, f1, "describes", "two")
	p := feedAsk(t, AskRequest{})
	if len(p.Reread) != 0 {
		t.Fatalf("from the beginning: nothing is read again: %+v", p.Reread)
	}
	seq := filepath.Join(r.Config(t).NektonDir, ".seq")
	b, err := os.ReadFile(seq)
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]any
	if err := json.Unmarshal(b, &m); err != nil {
		t.Fatal(err)
	}
	m["epoch"] = "renumbered-by-the-test"
	b, _ = json.Marshal(m)
	if err := os.WriteFile(seq, b, 0o644); err != nil {
		t.Fatal(err)
	}
	first := feedAsk(t, AskRequest{Cursor: p.Cursor, Limit: 1})
	if !slices.Contains(first.Reread, "own") || len(first.Records) != 1 || !first.More {
		t.Fatalf("renumbered: want own named reread, one record, more: %+v", first)
	}
	second := feedAsk(t, AskRequest{Cursor: first.Cursor})
	if !slices.Contains(second.Reread, "own") || len(second.Records) != 1 || second.More {
		t.Fatalf("the rest of the renumbered registry: still named reread: %+v", second)
	}
	if after := feedAsk(t, AskRequest{Cursor: second.Cursor}); len(after.Reread) != 0 || len(after.Records) != 0 {
		t.Fatalf("read to its end: not named again: %+v", after)
	}
	// A new record makes the registry read again, from where it was, and it is no longer named (N1 on #350).
	sayValue(t, f1, "describes", "three")
	if after := feedAsk(t, AskRequest{Cursor: second.Cursor}); len(after.Reread) != 0 || len(after.Records) != 1 {
		t.Fatalf("a new record after the full read: want it alone, not named reread: %+v", after)
	}
}

// A source the cursor does not know (it joined the federation since) is read from its start and named
// reread; the own registry the cursor does not know held nothing then and is not (ADR-026 section 3).
func TestFeed_ASourceThatJoinedIsNamedReread(t *testing.T) {
	theirs := describesRepo(t)
	f1 := publishOne(t, theirs).FotonID
	sayValue(t, f1, "describes", "theirs")
	ours := describesRepo(t)
	start := feedAsk(t, AskRequest{}).Cursor
	raw := ours.Config(t).Raw
	b, _ := json.Marshal(map[string]string{"name": "theirs", "kind": "dir", "path": theirs.Root})
	var spec source.Spec
	if err := json.Unmarshal(b, &spec); err != nil {
		t.Fatal(err)
	}
	raw.Federation.Sources = []source.Spec{spec}
	ours.WriteConfig(t, raw)
	p := feedAsk(t, AskRequest{Cursor: start})
	if !slices.Contains(p.Reread, "theirs") || slices.Contains(p.Reread, "own") {
		t.Fatalf("want the joined source named reread, the own registry not: %+v", p.Reread)
	}
	if again := feedAsk(t, AskRequest{Cursor: p.Cursor}); len(again.Reread) != 0 {
		t.Errorf("read to its end: not named again: %+v", again.Reread)
	}
}
