package cli

import (
	"encoding/json"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/kton-protocol/kton-cockpit/cockpit"
	"github.com/kton-protocol/kton-cockpit/cockpit/testrepo"
)

// `federation pull --json` is cockpit.PullFederation printed: one document, one entry per source it tried,
// with its kind, where it was and is now and whether that moved; a source that failed is in it with its
// error (code source.pull-failed) and the exit code is 1, as for the text; nothing to pull is a refusal
// (source.none, exit 2), still one document (SPEC §9.8).
func TestFederationPull_TheJSONFormNamesEachSource(t *testing.T) {
	r, _ := pullRepo(t)
	out, _, code := r.CockpitSplit(t, "federation", "pull", "--json")
	var got []cockpit.SourcePull
	if err := json.Unmarshal([]byte(out), &got); err != nil || code != 1 {
		t.Fatalf("federation pull --json: want one document and exit 1 (exit %d, %v):\n%s", code, err, out)
	}
	if len(got) != 2 || got[0].Source != "c" || got[0].Error == nil || got[0].Error.Code != cockpit.CodeSourcePullFailed ||
		got[0].Error.Reason == "" || got[0].Moved || got[0].To != "" {
		t.Fatalf("want c first, failed with source.pull-failed: %+v", got)
	}
	b := got[1]
	if b.Source != "b" || b.Kind != "git" || b.Error != nil || b.From != "" || b.To == "" || !b.Moved {
		t.Fatalf("want b cloned to its head and moved: %+v", b)
	}

	out, _, code = r.CockpitSplit(t, "federation", "pull", "b", "--json")
	got = nil
	if err := json.Unmarshal([]byte(out), &got); err != nil || code != 0 || len(got) != 1 {
		t.Fatalf("federation pull b --json (exit %d, %v):\n%s", code, err, out)
	}
	if got[0].Source != "b" || got[0].Moved || got[0].From != b.To || got[0].To != b.To || got[0].Error != nil {
		t.Fatalf("a second pull of b with nothing new: %+v", got[0])
	}

	out, _, code = r.CockpitSplit(t, "federation", "pull", "nosuch", "--json")
	var ref cockpit.Refusal
	if err := json.Unmarshal([]byte(out), &ref); err != nil || code != 2 || ref.Code != cockpit.CodeSourceNone ||
		!strings.Contains(ref.Reason, "no source to pull named nosuch") {
		t.Fatalf("federation pull nosuch --json: want refusal source.none (exit %d, %v):\n%s", code, err, out)
	}
}

// claimSource is a participant whose main branch on its bare remote holds a registry, and a reader trusting
// its keys that reads that branch through one git source named user-a, pulled once.
func claimSource(t *testing.T) (a, b *testrepo.Repo) {
	t.Helper()
	a = testrepo.New(t)
	for _, d := range []string{"plankton", "nekton"} {
		a.Write(t, ".kton/"+d+"/.keep", "")
	}
	gitIn(t, a.Root, "add", "-A")
	gitIn(t, a.Root, "-c", "user.name=user-a", "-c", "user.email=user-a@example.invalid", "commit", "--quiet", "-m", "registry")
	gitIn(t, a.Root, "push", "--quiet", a.Origin, "HEAD:refs/heads/main")
	b = userB(t, a, "main")
	// The source's first copy, as `federation add` makes it: a read that finds none makes it, unrecorded.
	if out, code := b.Cockpit(t, "federation", "pull"); code != 0 {
		t.Fatalf("federation pull exited %d:\n%s", code, out)
	}
	return a, b
}

// sayOnSource has a say a claim and leaves it on its remote's main; it returns the remote's head.
func sayOnSource(t *testing.T, a *testrepo.Repo, step string) string {
	t.Helper()
	if out, code := a.Cockpit(t, "say", "working-on", "urn:example:thing", "step="+step); code != 0 {
		t.Fatalf("say exited %d:\n%s", code, out)
	}
	return a.OriginSHA(t)
}

// sourcePulled decodes the last event of got, which waitEvent ended at events/sourcePulled.
func sourcePulled(t *testing.T, got []serveEvent) cockpit.SourcePulledEvent {
	t.Helper()
	var ev cockpit.SourcePulledEvent
	must(t, json.Unmarshal(got[len(got)-1].Params, &ev))
	return ev
}

// eventsNamed are the events of method among those read so far, after one more request has been answered.
func eventsNamed(c *serveClient, method string) int {
	c.ok("version", nil)
	n := 0
	for _, e := range c.events {
		if e.Method == method {
			n++
		}
	}
	return n
}

// serve's federation/pull answers what `federation pull --json` prints, by the same function: a claim pushed
// to a source's remote is read once it is pulled, and the connection's events then say so, sourcePulled with
// the claim counted and where the pull moved the source from and to (SPEC §9.8, SPEC §12.5).
func TestServe_FederationPullBringsAPushedClaimAndItsEvent(t *testing.T) {
	a, b := claimSource(t)
	c := startServe(t)
	c.ok("initialize", map[string]any{"root": b.Root, "events": map[string]any{"intervalMs": 500}})
	var first []cockpit.SourcePull
	must(t, json.Unmarshal(c.ok("federation/pull", map[string]any{"source": "user-a"}), &first))
	if len(first) != 1 || first[0].Source != "user-a" || first[0].Error != nil {
		t.Fatalf("federation/pull: %+v", first)
	}
	head := sayOnSource(t, a, "one")
	var got []cockpit.SourcePull
	must(t, json.Unmarshal(c.ok("federation/pull", nil), &got))
	if len(got) != 1 || got[0].Source != "user-a" || got[0].Kind != "git" || !got[0].Moved || got[0].From != first[0].To || got[0].To != head {
		t.Fatalf("federation/pull after the say: want user-a moved from %s to %s, got %+v", first[0].To, head, got)
	}
	ev := sourcePulled(t, c.waitEvent("events/sourcePulled"))
	if ev.Source != "user-a" || ev.NewIDs < 1 || ev.Head != head || ev.From != first[0].To || ev.To != head || ev.Cursor == "" {
		t.Fatalf("events/sourcePulled: want user-a's claim, from %s to %s, got %+v", first[0].To, head, ev)
	}
	if p := cockpit.LastPulls(b.Config(t))["user-a"]; p.By != cockpit.PulledByServe || !p.OK || p.Now != head {
		t.Errorf("the pull is recorded as serve's: %+v", p)
	}
	// One that cannot be pulled is a refusal, as at the command line.
	if r := c.call("federation/pull", map[string]any{"source": "nosuch"}); r.Error == nil || !strings.Contains(string(r.Error.Data), cockpit.CodeSourceNone) {
		t.Fatalf("federation/pull nosuch: want source.none, got %+v", r)
	}
}

// lowPullMs lets a test pull every few hundred milliseconds.
func lowPullMs(t *testing.T) {
	was := minPullMs
	minPullMs = 200
	t.Cleanup(func() { minPullMs = was })
}

// pullMs pulls the sources in the background while the connection lasts, without a request: a claim pushed to
// a source's remote arrives as one sourcePulled, and pulls that bring nothing new send nothing (SPEC §12.5).
func TestServe_PullMsPullsWithoutARequestAndSaysEachChangeOnce(t *testing.T) {
	lowPullMs(t)
	a, b := claimSource(t)
	c := startServe(t)
	c.ok("initialize", map[string]any{"root": b.Root, "events": map[string]any{"intervalMs": 500, "pullMs": 300}})
	head := sayOnSource(t, a, "one")
	ev := sourcePulled(t, c.waitEvent("events/sourcePulled"))
	if ev.Source != "user-a" || ev.NewIDs < 1 || ev.To != head {
		t.Fatalf("events/sourcePulled: want user-a at %s, got %+v", head, ev)
	}
	if p := cockpit.LastPulls(b.Config(t))["user-a"]; p.By != cockpit.PulledByServe {
		t.Errorf("want the pull recorded as serve's: %+v", p)
	}
	time.Sleep(2 * time.Second) // several pulls, each bringing nothing
	if n := eventsNamed(c, "events/sourcePulled"); n != 0 {
		t.Fatalf("pulls that brought nothing sent %d sourcePulled", n)
	}
	next := sayOnSource(t, a, "two")
	if ev := sourcePulled(t, c.waitEvent("events/sourcePulled")); ev.From != head || ev.To != next {
		t.Fatalf("the second claim: want from %s to %s, got %+v", head, next, ev)
	}
}

// Without pullMs serve pulls nothing: a push is not read until something pulls; pullMs below the least is
// raised to it, and 0 is off (SPEC §12.5).
func TestServe_PullMsIsOffByDefault(t *testing.T) {
	lowPullMs(t)
	a, b := claimSource(t)
	c := startServe(t)
	before := cockpit.LastPulls(b.Config(t))["user-a"]
	c.ok("initialize", map[string]any{"root": b.Root, "events": map[string]any{"intervalMs": 500}})
	sayOnSource(t, a, "one")
	time.Sleep(1500 * time.Millisecond)
	if n := eventsNamed(c, "events/sourcePulled"); n != 0 {
		t.Fatalf("serve without pullMs pulled: %d sourcePulled", n)
	}
	if p := cockpit.LastPulls(b.Config(t))["user-a"]; p != before {
		t.Fatalf("serve without pullMs recorded a pull: %+v", p)
	}
	minPullMs = 10000
	for in, want := range map[int]time.Duration{0: 0, -5: 0, 1: 10 * time.Second, 60000: time.Minute} {
		if got := (&ServeEvents{PullMs: in}).pullEvery(); got != want {
			t.Errorf("pullMs %d: want %s, got %s", in, want, got)
		}
	}
}

// pullMs retrying a source whose remote is gone sends its failure once, not once per attempt; each attempt is
// still recorded (SPEC §12.5).
func TestServe_PullMsReportsAFailingSourceOnce(t *testing.T) {
	lowPullMs(t)
	a, b := claimSource(t)
	c := startServe(t)
	c.ok("initialize", map[string]any{"root": b.Root, "events": map[string]any{"intervalMs": 500, "pullMs": 300}})
	must(t, os.RemoveAll(a.Origin))
	got := c.waitEvent("events/sourcePullFailed")
	var ev cockpit.SourcePullFailedEvent
	must(t, json.Unmarshal(got[len(got)-1].Params, &ev))
	if ev.Source != "user-a" || ev.Error == "" {
		t.Fatalf("events/sourcePullFailed: %+v", ev)
	}
	time.Sleep(2 * time.Second)
	if n := eventsNamed(c, "events/sourcePullFailed"); n != 0 {
		t.Fatalf("the same failure was sent %d more times", n)
	}
	if p := cockpit.LastPulls(b.Config(t))["user-a"]; p.OK || p.By != cockpit.PulledByServe || p.At == ev.At {
		t.Errorf("want later failed attempts recorded by serve: %+v (first at %s)", p, ev.At)
	}
}
