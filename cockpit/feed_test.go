package cockpit

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/kton-protocol/kton-cockpit/cockpit/source"
	"github.com/kton-protocol/kton-cockpit/cockpit/testrepo"
	"github.com/kton-protocol/kton-cockpit/internal/binaries"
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

// Two sources that name one place are one registry: its records come once, under the first name, and paging
// ends. Read a second time, it put the cursor back to where the page had begun, and the page came again for ever.
func TestFeed_APlaceNamedTwiceIsReadOnceAndEnds(t *testing.T) {
	theirs := describesRepo(t)
	want := []string{publishOne(t, theirs).FotonID}
	for _, v := range []string{"a", "b", "c"} {
		want = append(want, sayValue(t, want[0], "describes", v))
	}
	ours := describesRepo(t)
	feedSourceTheirs(t, ours, theirs)
	raw := ours.Config(t).Raw
	b, _ := json.Marshal(map[string]string{"name": "again", "kind": "dir", "path": theirs.Root})
	var spec source.Spec
	noErr(t, json.Unmarshal(b, &spec))
	raw.Federation.Sources = append(raw.Federation.Sources, spec)
	ours.WriteConfig(t, raw)

	for _, limit := range []int{1, 2, 0} { // 0: the default, all on one page
		seen := map[string]int{}
		cursor := ""
		for pages := 0; ; pages++ {
			pg := feedAsk(t, AskRequest{Cursor: cursor, Limit: limit})
			for _, rec := range pg.Records {
				seen[rec.ID]++
				if rec.Registry != "theirs" {
					t.Errorf("limit %d: want the first name, theirs, not %s", limit, rec.Registry)
				}
			}
			cursor = pg.Cursor
			if !pg.More {
				break
			}
			if pages > 10 {
				t.Fatalf("limit %d: paging does not end: %v", limit, seen)
			}
		}
		if len(seen) != len(want) {
			t.Errorf("limit %d: want %d records, got %v", limit, len(want), seen)
		}
		for _, id := range want {
			if seen[id] != 1 {
				t.Errorf("limit %d: %s came %d times, want once", limit, id, seen[id])
			}
		}
	}
}

// feedPast is ask feed's answer whole: the page and the sources it could not read.
func feedPast(t *testing.T, cursor string) (*FeedPage, []binaries.UnreadSource) {
	t.Helper()
	res, out, err := Ask(context.Background(), nil, AskRequest{Query: "feed", Cursor: cursor})
	if err != nil || res.IsError {
		t.Fatalf("ask feed: %v %s", err, errText(res))
	}
	return out.Feed, out.UnreadSources
}

// feedSourceTheirs makes theirs a dir source of ours, named theirs, whose keys ours trusts as peer; ours is used.
func feedSourceTheirs(t *testing.T, ours, theirs *testrepo.Repo) {
	t.Helper()
	ours.Use(t)
	raw := ours.Config(t).Raw
	b, _ := json.Marshal(map[string]string{"name": "theirs", "kind": "dir", "path": theirs.Root})
	var spec source.Spec
	noErr(t, json.Unmarshal(b, &spec))
	raw.Federation.Sources = []source.Spec{spec}
	ours.WriteConfig(t, raw)
	_, err := New(Start{}).TrustAdd(context.Background(), TrustAddRequest{Tier: "peer", Source: "theirs", Yes: true})
	noErr(t, err)
}

// A federation source that cannot be read is gone past by the feed as by every ask (SPEC §9.8): the own
// registry's new records come, the source is named in unreadSources, and its place in the cursor is kept, so
// once it can be read again its records after that place come exactly once: none skipped, none again.
func TestFeed_ReadsPastASourceItCannotReadAndKeepsItsPlace(t *testing.T) {
	theirs := describesRepo(t)
	f1 := publishOne(t, theirs).FotonID
	c1 := sayValue(t, f1, "describes", "theirs, before")
	ours := describesRepo(t)
	o1 := sayValue(t, f1, "describes", "ours, before")
	feedSourceTheirs(t, ours, theirs)

	start, unread := feedPast(t, "")
	if ids := feedIDs(start); ids[f1] == "" || ids[c1] == "" || ids[o1] == "" || len(unread) != 0 {
		t.Fatalf("from the start, every source readable: want theirs and ours, nothing unread: %+v %+v", start, unread)
	}

	theirs.Use(t)
	c2 := sayValue(t, f1, "describes", "theirs, while away")
	ours.Use(t)
	o2 := sayValue(t, f1, "describes", "ours, while theirs is away")
	away := theirs.Root + ".away"
	noErr(t, os.Rename(theirs.Root, away))

	past, unread := feedPast(t, start.Cursor)
	if ids := feedIDs(past); len(ids) != 1 || ids[o2] != "claim" {
		t.Fatalf("theirs cannot be read: want ours' new claim alone: %+v", past)
	}
	if len(unread) != 1 || unread[0].Name != "theirs" || unread[0].Code != binaries.SourceUnreadable || unread[0].Reason == "" {
		t.Fatalf("want theirs named unread with why: %+v", unread)
	}
	again, unread := feedPast(t, past.Cursor)
	if len(again.Records) != 0 || len(unread) != 1 {
		t.Fatalf("nothing moved, theirs still away: want no record and theirs named: %+v %+v", again, unread)
	}

	noErr(t, os.Rename(away, theirs.Root))
	back, unread := feedPast(t, again.Cursor)
	if ids := feedIDs(back); len(ids) != 1 || ids[c2] != "claim" || len(back.Reread) != 0 || len(unread) != 0 {
		t.Fatalf("theirs back: want its claim from while it was away, once, nothing reread or unread: %+v %+v", back, unread)
	}
	if after, _ := feedPast(t, back.Cursor); len(after.Records) != 0 {
		t.Fatalf("after theirs came back: nothing again: %+v", after)
	}
}

// The events read the feed past a source that cannot be read: the own registry's records are still said, the
// source is said once as a sourcePullFailed with why, and, once it can be read again, its records come as one
// sourcePulled and it may be said again when it next fails (SPEC §12.5).
func TestEvents_FlowPastASourceTheFeedCannotRead(t *testing.T) {
	theirs := describesRepo(t)
	f1 := publishOne(t, theirs).FotonID
	ours := describesRepo(t)
	feedSourceTheirs(t, ours, theirs)
	away := theirs.Root + ".away"
	noErr(t, os.Rename(theirs.Root, away))

	ctx := context.Background()
	start, err := New(Start{}).StartEvents(ctx, "")
	if err != nil {
		t.Fatalf("a start with a source that cannot be read: %v", err)
	}
	var got []string
	var failed []SourcePullFailedEvent
	var pulled []SourcePulledEvent
	w := &watcher{cfg: ours.Config(t), cursor: start.Cursor, labels: map[string]string{},
		emit: func(m string, p any) {
			got = append(got, m)
			switch ev := p.(type) {
			case SourcePullFailedEvent:
				failed = append(failed, ev)
			case SourcePulledEvent:
				pulled = append(pulled, ev)
			}
		},
		update: func(context.Context) (string, ViewState, error) { return "slot", nil, nil }}
	sayValue(t, f1, "describes", "ours")
	noErr(t, w.tick(ctx))
	noErr(t, w.tick(ctx))
	if !slices.Contains(got, EventSaid) || len(failed) != 1 || failed[0].Source != "theirs" || failed[0].Error == "" || failed[0].At == "" {
		t.Fatalf("want ours' claim said and theirs said unread once: %v %+v", got, failed)
	}

	noErr(t, os.Rename(away, theirs.Root))
	noErr(t, w.tick(ctx))
	if len(pulled) != 1 || pulled[0].Source != "theirs" || pulled[0].NewIDs != 1 || len(failed) != 1 {
		t.Fatalf("theirs back: want one sourcePulled with its foton, no new failure: %+v %+v", pulled, failed)
	}
	noErr(t, os.Rename(theirs.Root, away))
	noErr(t, w.tick(ctx))
	if len(failed) != 2 {
		t.Fatalf("theirs away again after it was read: want it said again: %+v", failed)
	}
}
