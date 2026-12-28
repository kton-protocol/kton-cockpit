package listenmod

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"strings"
	"testing"
	"time"

	nclaim "kton.dev/nekton/claim"
	nregistry "kton.dev/nekton/registry"
)

func noErr(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

// A rule with on-about-field and not-signer wakes the lane of an area on any post on a thread of that area, but its
// own (MH 25.12.): a thread names its area in its opens, the posts on it do not repeat it.
func TestListen_OnAboutFieldMatchesPostsOnTheThreadsOfAnArea(t *testing.T) {
	f := newFixture(t)
	agentKey(t, f, "")
	installThreadWords(t, f.c)
	f.rule(t, map[string]string{"on": "posts", "on-about-field": "area=area-a", "not-signer": "agent-claims", "workflow": "greet", "hole": "name", "value": "id"})
	ours := f.say(t, "opens", "urn:example:thread:a", "", map[string]string{"title": "a question", "area": "area-a"})
	other := f.say(t, "opens", "urn:example:thread:ab", "", map[string]string{"title": "another area", "area": "area-ab"})
	none := f.say(t, "opens", "urn:example:thread:none", "", map[string]string{"title": "area=area-a"})

	for _, c := range []struct {
		what, about, as string
		runs            bool
	}{
		{"another key's post on a thread of the area", ours, "", true},
		{"the same, the thread named by its node in the projection", "https://kton.dev/o/" + ours[len("sha256:"):], "", true},
		{"the lane's own post on it", ours, "agent", false},
		{"a post on a thread of another area", other, "", false},
		{"a post on a thread without an area", none, "", false},
	} {
		start := f.now(t)
		said := f.say(t, "posts", c.about, c.as, map[string]string{"text": c.what})
		res := f.pass(t, start)
		if c.runs && (len(res.Ran) != 1 || res.Ran[0].Claim != said) || !c.runs && len(res.Ran) != 0 {
			t.Errorf("%s: want runs=%v: %+v", c.what, c.runs, res)
		}
	}
}

// The area of a thread no trusted key verifies says nothing: a post on it matches no on-about-field.
func TestListen_OnAboutFieldNeedsATrustedClaimItIsAbout(t *testing.T) {
	f := newFixture(t)
	installThreadWords(t, f.c)
	_, priv, err := ed25519.GenerateKey(rand.Reader)
	noErr(t, err)
	env, stranger, err := nclaim.SignWith(nclaim.Spec{
		Subject:   []nclaim.SubjectSpec{{URI: "urn:example:thread:stranger"}},
		Predicate: opensPred,
		Object:    map[string]any{"title": "a stranger's question", "area": "area-a"},
		By:        "key:stranger", When: time.Now().UTC().Format(time.RFC3339),
	}, priv)
	noErr(t, err)
	reg, err := nregistry.OpenForWrite(f.r.Config(t).NektonDir)
	noErr(t, err)
	_, _, err = reg.Add(env)
	noErr(t, err)
	f.rule(t, map[string]string{"on": "posts", "on-about-field": "area=area-a", "workflow": "greet", "hole": "name", "value": "id"})
	start := f.now(t)
	f.say(t, "posts", stranger, "", map[string]string{"text": "on a stranger's thread"})
	if res := f.pass(t, start); len(res.Ran) != 0 {
		t.Fatalf("a thread no trusted key verifies has no area here: %+v", res)
	}
}

// on-about-signer and on-about-field in one rule must hold of one claim, and not-signer works without either; an
// on-about-field that is not NAME=VALUE is not followed.
func TestListen_OnAboutFieldWithOnAboutSignerAndNotSignerAlone(t *testing.T) {
	f := newFixture(t)
	kid := agentKey(t, f, "")
	installThreadWords(t, f.c)
	both := f.rule(t, map[string]string{"on": "posts", "on-about-signer": "agent-claims", "on-about-field": "area=area-a", "workflow": "greet", "hole": "name", "value": "id"})
	alone := f.rule(t, map[string]string{"on": "opens", "not-signer": kid, "workflow": "greet", "hole": "name", "value": "id"})
	bad := f.rule(t, map[string]string{"on": "posts", "on-about-field": "area-a", "workflow": "greet", "hole": "name", "value": "id"})
	rules, err := Rules(context.Background(), f.c)
	noErr(t, err)
	if len(rules.Rules) != 2 || len(rules.Ignored) != 1 || rules.Ignored[0].ID != bad || !strings.Contains(rules.Ignored[0].Why, "NAME=VALUE") {
		t.Fatalf("want two rules followed and the malformed one listed with why: %+v", rules)
	}

	start := f.now(t)
	theirs := f.say(t, "opens", "urn:example:thread:agent", "agent", map[string]string{"title": "agent's, area-a", "area": "area-a"})
	theirsB := f.say(t, "opens", "urn:example:thread:agent-b", "agent", map[string]string{"title": "agent's, area-b", "area": "area-b"})
	if res := f.pass(t, start); len(res.Ran) != 0 {
		t.Fatalf("not-signer leaves out what agent signed: %+v", res)
	}
	start = f.now(t)
	mine := f.say(t, "opens", "urn:example:thread:own", "", map[string]string{"title": "own, area-a", "area": "area-a"})
	if res := f.pass(t, start); len(res.Ran) != 1 || res.Ran[0].Rule != alone || res.Ran[0].Claim != mine {
		t.Fatalf("not-signer lets another key's claim through: %+v", res)
	}
	start = f.now(t)
	f.say(t, "posts", theirsB, "", map[string]string{"text": "agent's thread, another area"})
	f.say(t, "posts", mine, "", map[string]string{"text": "the area, another key's thread"})
	hit := f.say(t, "posts", theirs, "", map[string]string{"text": "agent's thread in the area"})
	if res := f.pass(t, start); len(res.Ran) != 1 || res.Ran[0].Rule != both || res.Ran[0].Claim != hit {
		t.Fatalf("want only the post on agent's thread in area-a: %+v", res)
	}
}
