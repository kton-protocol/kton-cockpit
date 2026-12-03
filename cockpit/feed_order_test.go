package cockpit

import (
	"context"
	"testing"
)

// Pages of the feed give every record once also where a registry holds scoped and unscoped claims, which
// the kernel holds apart and not in the order of their positions (found with the listener, #352).
func TestFeed_PagesGiveEveryRecordOnceAcrossScopes(t *testing.T) {
	r := describesRepo(t)
	f1 := publishOne(t, r).FotonID
	seed := r.SeedScope(t, "rules")
	raw := r.Config(t).Raw
	raw.Claims.Scopes = map[string]string{"rules": seed}
	r.WriteConfig(t, raw)
	want := map[string]bool{}
	for _, v := range []string{"a", "b", "c", "d", "e"} {
		res, err := New(Start{}).Say(context.Background(), SayRequest{Subject: f1, Template: "describes", Scope: "rules", Fields: map[string]string{"value": "s" + v}})
		if err != nil {
			t.Fatal(err)
		}
		want[res.ClaimID] = true
		want[sayValue(t, f1, "describes", v)] = true
	}
	all := feedAsk(t, AskRequest{})
	seen := map[string]int{}
	cursor := ""
	for i := 0; i < 50; i++ {
		pg := feedAsk(t, AskRequest{Cursor: cursor, Limit: 1})
		for _, rec := range pg.Records {
			seen[rec.ID]++
		}
		cursor = pg.Cursor
		if !pg.More {
			break
		}
	}
	if len(seen) != len(all.Records) {
		t.Errorf("paged %d records, one page holds %d", len(seen), len(all.Records))
	}
	for id := range want {
		if seen[id] != 1 {
			t.Errorf("missing %s", id)
		}
	}
}
