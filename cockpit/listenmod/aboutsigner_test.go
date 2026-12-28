package listenmod

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"os"
	"path/filepath"
	"testing"
	"time"

	nclaim "kton.dev/nekton/claim"
	nregistry "kton.dev/nekton/registry"
	"kton.dev/plankton/core"

	"github.com/gitmick/ktonpkg/scope"

	"github.com/kton-protocol/kton-cockpit/cockpit"
	"github.com/kton-protocol/kton-cockpit/cockpit/workflowmod"
)

const (
	opensPred = "https://example.org/threading/opens"
	postsPred = "https://example.org/threading/posts"
)

// installThreadWords installs and allows a package with a thread's two words: opens, a claim about anything
// whose id is the thread, and posts, a claim about the thread.
func installThreadWords(t *testing.T, c *cockpit.Cockpit) {
	t.Helper()
	src := t.TempDir()
	for name, body := range map[string]string{
		"opens.json": `{"name": "opens", "target": "either", "predicate": "` + opensPred + `", "fields": {"title": {"type": "string", "required": true}, "area": {"type": "string"}}}`,
		"posts.json": `{"name": "posts", "target": "claim", "predicate": "` + postsPred + `", "fields": {"text": {"type": "string", "required": true}}}`,
	} {
		if err := os.WriteFile(filepath.Join(src, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	_, key, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	pkg := filepath.Join(t.TempDir(), "threading")
	if _, _, err := scope.BuildTemplates(pkg, "threading", "v1", src, t.TempDir(), key, scope.Options{}); err != nil {
		t.Fatal(err)
	}
	if _, err := workflowmod.Install(context.Background(), c, workflowmod.InstallRequest{Path: pkg, Allow: true}); err != nil {
		t.Fatal(err)
	}
}

// say says a claim of template about subject, as the key as names ("" for the checkout's own).
func (f *fixture) say(t *testing.T, template, subject, as string, fields map[string]string) string {
	t.Helper()
	res, err := f.c.Say(context.Background(), cockpit.SayRequest{Subject: subject, Template: template, Fields: fields, As: as})
	if err != nil {
		t.Fatalf("say %s: %v", template, err)
	}
	return res.ClaimID
}

// A rule with on-about-signer wakes the key that opened a thread on an answer by someone else (MH 22.12.:
// any post on a thread wakes the lane that opened it): a post by another key on a thread the key opened
// matches; the key's own post on its own thread does not, nor a post on a thread another key opened.
func TestListen_OnAboutSignerMatchesAnswersOnWhatTheKeySaid(t *testing.T) {
	f := newFixture(t)
	agentKey(t, f, "")
	installThreadWords(t, f.c)
	f.rule(t, map[string]string{"on": "posts", "on-about-signer": "agent-claims", "workflow": "greet", "hole": "name", "value": "id"})
	theirs := f.say(t, "opens", "urn:example:thread:agent", "agent", map[string]string{"title": "a question"})
	mine := f.say(t, "opens", "urn:example:thread:own", "", map[string]string{"title": "another question"})

	start := f.now(t)
	answer := f.say(t, "posts", theirs, "", map[string]string{"text": "an answer"})
	if res := f.pass(t, start); len(res.Ran) != 1 || res.Ran[0].Claim != answer {
		t.Fatalf("another key's post on the thread agent opened matches: %+v", res)
	}

	start = f.now(t)
	f.say(t, "posts", theirs, "agent", map[string]string{"text": "agent's own post"})
	if res := f.pass(t, start); len(res.Ran) != 0 {
		t.Fatalf("agent's own post on its own thread does not match: %+v", res)
	}

	start = f.now(t)
	f.say(t, "posts", mine, "", map[string]string{"text": "a post on a thread agent did not open"})
	if res := f.pass(t, start); len(res.Ran) != 0 {
		t.Fatalf("a post on a thread another key opened does not match: %+v", res)
	}
}

// A claim the post is about that no trusted key verifies, or that is not held here, has no signer the rule
// can name: the rule does not match.
func TestListen_OnAboutSignerNeedsATrustedClaimItIsAbout(t *testing.T) {
	f := newFixture(t)
	installThreadWords(t, f.c)
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	env, stranger, err := nclaim.SignWith(nclaim.Spec{
		Subject:   []nclaim.SubjectSpec{{URI: "urn:example:thread:stranger"}},
		Predicate: opensPred,
		Object:    map[string]any{"title": "a stranger's question"},
		By:        "key:stranger", When: time.Now().UTC().Format(time.RFC3339),
	}, priv)
	if err != nil {
		t.Fatal(err)
	}
	reg, err := nregistry.OpenForWrite(f.r.Config(t).NektonDir)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := reg.Add(env); err != nil {
		t.Fatal(err)
	}
	strangerKey := core.KeyIDHex(pub)
	f.rule(t, map[string]string{"on": "posts", "on-about-signer": strangerKey, "workflow": "greet", "hole": "name", "value": "id"})

	start := f.now(t)
	f.say(t, "posts", stranger, "", map[string]string{"text": "an answer to an untrusted thread"})
	if res := f.pass(t, start); len(res.Ran) != 0 {
		t.Fatalf("a thread no trusted key verifies wakes nobody: %+v", res)
	}
	unknown := "sha256:" + core.HashBytes([]byte("no such claim"))[len("sha256:"):]
	start = f.now(t)
	if _, err := f.c.Say(context.Background(), cockpit.SayRequest{Subject: unknown, Template: "posts",
		Fields: map[string]string{"text": "an answer to nothing held"}}); err != nil {
		t.Fatalf("say takes a post about a claim not held here: %v", err)
	}
	if res := f.pass(t, start); len(res.Ran) != 0 {
		t.Fatalf("a thread not held here wakes nobody: %+v", res)
	}
}

// on-about-signer names the key by keyid as well as by name, and with on-signer both must hold: a rule for agent's
// posts on agent's threads never matches, since an answer by agent on its own thread is not one.
func TestListen_OnAboutSignerByKeyIDAndWithOnSigner(t *testing.T) {
	f := newFixture(t)
	kid := agentKey(t, f, "")
	installThreadWords(t, f.c)
	byID := f.rule(t, map[string]string{"on": "posts", "on-about-signer": kid, "workflow": "greet", "hole": "name", "value": "id"})
	both := f.rule(t, map[string]string{"on": "posts", "on-signer": "agent-claims", "on-about-signer": kid, "workflow": "greet", "hole": "name", "value": "id"})
	theirs := f.say(t, "opens", "urn:example:thread:agent", "agent", map[string]string{"title": "a question"})

	start := f.now(t)
	answer := f.say(t, "posts", theirs, "", map[string]string{"text": "an answer"})
	if res := f.pass(t, start); len(res.Ran) != 1 || res.Ran[0].Claim != answer || res.Ran[0].Rule != byID {
		t.Fatalf("another key's post on the thread agent opened matches the rule naming agent by keyid, only it: %+v", res)
	}
	start = f.now(t)
	f.say(t, "posts", theirs, "agent", map[string]string{"text": "agent's own post"})
	if res := f.pass(t, start); len(res.Ran) != 0 {
		t.Fatalf("agent's own post on its own thread matches neither rule (%s with on-signer too): %+v", both, res)
	}
}

// A post about the thread's node in the projection, https://kton.dev/o/<hex>, is a post about the thread: the
// thread column of the threads and lane queries (lane@1's new-for) prints the thread so, and a lane answers with
// what it read there (kton-coordination #960, run bb6: lane-b's answer on lane-a's thread did not wake lane-a).
func TestListen_OnAboutSignerTakesTheThreadAsTheProjectionNamesIt(t *testing.T) {
	f := newFixture(t)
	agentKey(t, f, "")
	installThreadWords(t, f.c)
	f.rule(t, map[string]string{"on": "posts", "on-about-signer": "agent-claims", "workflow": "greet", "hole": "name", "value": "id"})
	theirs := f.say(t, "opens", "urn:example:thread:agent", "agent", map[string]string{"title": "a question"})

	start := f.now(t)
	answer := f.say(t, "posts", "https://kton.dev/o/"+theirs[len("sha256:"):], "", map[string]string{"text": "an answer"})
	if res := f.pass(t, start); len(res.Ran) != 1 || res.Ran[0].Claim != answer {
		t.Fatalf("another key's post on the thread agent opened, named by its node, matches: %+v", res)
	}
}
