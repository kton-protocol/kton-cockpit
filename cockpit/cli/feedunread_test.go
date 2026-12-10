package cli

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/kton-protocol/kton-cockpit/cockpit"
)

// ask feed goes past a federation source it cannot read as every ask does (SPEC §9.8, SPEC §9.10): user-b
// follows user-a's branch beside three sources that cannot be read; the feed gives user-a's claim, exits 0,
// and names each of the three once, in unreadSources and on stderr, in the JSON, --json and text forms.
func TestFeed_ReadsPastASourceItCannotReadAndSaysIt(t *testing.T) {
	a, _, claim, _ := userABranch(t)
	b := userB(t, a, "user-a")
	addSources(t, b, unreadable(t, a)...)
	want := map[string]string{"no-branch": "no branch nobody", "no-registry": "no registry", "no-remote": "git fetch"}

	for _, args := range [][]string{{"ask", `{"query":"feed"}`}, {"ask", "feed", "--json"}} {
		out, errOut, code := b.CockpitSplit(t, args...)
		if code != 0 {
			t.Fatalf("%v exited %d past the unreadable sources:\n%s%s", args, code, out, errOut)
		}
		var res cockpit.AskResult
		if err := json.Unmarshal([]byte(out), &res); err != nil || res.Feed == nil {
			t.Fatalf("%v: %v\n%s", args, err, out)
		}
		if !slices.ContainsFunc(res.Feed.Records, func(r cockpit.FeedRecord) bool { return r.ID == claim && r.Registry == "user-a" }) {
			t.Fatalf("%v: user-a's claim %s is not in the feed past the unreadable sources: %s", args, claim, out)
		}
		wantUnread(t, res.UnreadSources, errOut, want)
	}

	out, errOut, code := b.CockpitSplit(t, "ask", "feed")
	if code != 0 || !strings.Contains(out, claim) || !strings.Contains(out, "cursor: ") {
		t.Fatalf("ask feed exited %d without user-a's claim and the cursor:\n%s%s", code, out, errOut)
	}
	for n := range want {
		if strings.Count(errOut, "source "+n+" can't be read: ") != 1 {
			t.Errorf("the text form does not name %s once on stderr:\n%s", n, errOut)
		}
	}
}

// A window's events flow past a federation source that cannot be read (SPEC §12.5): initialize with events is
// not refused, a say is still an events/said, and each source the feed cannot read is one
// events/sourcePullFailed with why, not one per tick.
func TestServe_EventsFlowPastASourceTheFeedCannotRead(t *testing.T) {
	a, _, _, _ := userABranch(t)
	b := userB(t, a, "user-a")
	addSources(t, b, unreadable(t, a)...)
	raw := b.Config(t).Raw
	raw.Claims.AllowedTemplates = append(raw.Claims.AllowedTemplates, "describes")
	b.WriteConfig(t, raw)
	b.Use(t)

	c := startServe(t)
	c.ok("initialize", map[string]any{"root": b.Root, "events": map[string]any{"intervalMs": 500}})
	var res struct {
		ClaimID string `json:"claimId"`
	}
	must(t, json.Unmarshal(c.ok("say", map[string]any{"subject": "urn:example:x", "template": "describes",
		"fields": map[string]string{"value": "said past the unreadable sources"}}), &res))
	got := c.waitEvent("events/said")
	for !strings.Contains(string(got[len(got)-1].Params), res.ClaimID) {
		got = append(got, c.waitEvent("events/said")...)
	}
	got = append(got, c.waitEvent("events/indexMoved")...)
	time.Sleep(1500 * time.Millisecond) // later ticks: the sources are looked at again and are still unread
	c.ok("version", nil)                // reads what arrived before its answer
	failed := map[string]int{}
	for _, e := range append(got, c.events...) {
		if e.Method != "events/sourcePullFailed" {
			continue
		}
		var ev cockpit.SourcePullFailedEvent
		must(t, json.Unmarshal(e.Params, &ev))
		if ev.Error == "" || ev.At == "" {
			t.Errorf("events/sourcePullFailed without why or when: %s", e.Params)
		}
		failed[ev.Source]++
	}
	for _, n := range []string{"no-branch", "no-registry", "no-remote"} {
		if failed[n] != 1 {
			t.Errorf("source %s: %d events/sourcePullFailed, want one (%v)", n, failed[n], failed)
		}
	}
	if failed["user-a"] != 0 {
		t.Errorf("the readable source user-a was said to fail: %v", failed)
	}
}
