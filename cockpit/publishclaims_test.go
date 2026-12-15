package cockpit

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/kton-protocol/kton-cockpit/cockpit/testrepo"
	"github.com/kton-protocol/kton-cockpit/internal/binaries"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// stepFiles writes a step's input and output, as publishOne does.
func stepFiles(t *testing.T, r *testrepo.Repo) {
	t.Helper()
	r.Write(t, "data/in.csv", "id,value\n1,42\n")
	r.Write(t, "data/out.csv", "id,result\n1,84\n")
}

func commitCount(t *testing.T, r *testrepo.Repo) int {
	t.Helper()
	n, err := strconv.Atoi(r.Git(t, "rev-list", "--count", "HEAD"))
	if err != nil {
		t.Fatal(err)
	}
	return n
}

// message is the whole commit message of rev.
func message(t *testing.T, r *testrepo.Repo, rev string) string {
	t.Helper()
	return r.Git(t, "log", "-1", "--format=%B", rev)
}

// A publish's claims about its foton are signed after it and committed in its commit: the step is two
// commits, its files and then its foton with its words, and the foton commit's body is the words, one block
// per claim (SPEC §7.9, SPEC §12.1).
func TestPublish_ClaimsAboutTheFotonGoInItsCommit(t *testing.T) {
	r := describesRepo(t)
	stepFiles(t, r)
	before := commitCount(t, r)
	const cmd = "python analyse.py"
	out, err := New(Start{}).Publish(context.Background(), PublishRequest{
		Inputs: []string{"data/in.csv"}, Outputs: []string{"data/out.csv"}, Cmd: cmd,
		Claims: []PublishClaim{
			{Template: "describes", Fields: map[string]string{"value": "dropped rows without a visit date"}},
			{Template: "rationale", Fields: map[string]string{"value": "the protocol counts visits,\nnot patients"}},
		},
	})
	if err != nil {
		t.Fatalf("publish: %v", err)
	}
	if got := commitCount(t, r) - before; got != 2 {
		t.Errorf("the step made %d commits, want 2: its files, then its foton with its words", got)
	}
	if len(out.Claims) != 2 || out.Claims[0].ClaimID == "" || out.Claims[1].ClaimID == "" {
		t.Fatalf("claims answered: %+v", out.Claims)
	}
	for _, c := range out.Claims {
		if c.Subject != out.FotonID {
			t.Errorf("claim %s is about %s, want the new foton %s", c.ClaimID, c.Subject, out.FotonID)
		}
	}
	words := "dropped rows without a visit date\n\nrationale of this step:\n  the protocol counts visits,\n  not patients"
	if got, want := message(t, r, "HEAD"), "kton: "+words; got != want {
		t.Errorf("the record commit's message:\n%s\nwant:\n%s", got, want)
	}
	if got, want := message(t, r, "HEAD~1"), "files: "+words; got != want {
		t.Errorf("the files commit's message:\n%s\nwant:\n%s", got, want)
	}
	if head := r.HeadSHA(t); out.Revision != head {
		t.Errorf("revision %s, HEAD %s", out.Revision, head)
	}
	changed := r.Git(t, "show", "--name-only", "--format=", "HEAD")
	if !strings.Contains(changed, ".kton/plankton/") || !strings.Contains(changed, ".kton/nekton/") {
		t.Errorf("the foton commit holds the record and the claims; it changed:\n%s", changed)
	}
	if strings.Contains(changed, "data/") {
		t.Errorf("the foton commit holds no step files:\n%s", changed)
	}
	claims, aerr := binaries.New(r.Config(t)).OwnAbout(out.FotonID)
	if aerr != nil || len(claims) != 2 {
		t.Fatalf("the registry holds the two claims about the foton: %v %v", claims, aerr)
	}
	for _, c := range claims {
		if !slices.ContainsFunc(out.Claims, func(s SayResult) bool { return s.ClaimID == c.ID }) {
			t.Errorf("the registry holds %s, not answered", c.ID)
		}
	}
}

// A claim the publish would refuse refuses it before anything runs, is written or committed: an unknown
// template, a named scope this repository does not know, a required field left out, the expected template
// another one, reproduces, and say turned off (SPEC §7.9).
func TestPublish_ABadClaimRefusesBeforeAnythingIsWritten(t *testing.T) {
	r := describesRepo(t)
	stepFiles(t, r)
	head := r.HeadSHA(t)
	good := PublishClaim{Template: "describes", Fields: map[string]string{"value": "fine"}}
	for name, tc := range map[string]struct {
		claim PublishClaim
		code  string
	}{
		"template":    {PublishClaim{Template: "nosuch", Fields: map[string]string{"value": "x"}}, "template.not-allowed"},
		"scope":       {PublishClaim{Template: "describes", Scope: "nosuch", Fields: map[string]string{"value": "x"}}, "scope.unknown"},
		"required":    {PublishClaim{Template: "rationale"}, "kernel"},
		"expected":    {PublishClaim{Template: "describes", Fields: map[string]string{"value": "x"}, ExpectTemplate: "sha256:" + strings.Repeat("ab", 32)}, "template.changed"},
		"reproduces":  {PublishClaim{Template: "reproduces"}, "argument"},
		"partial id":  {PublishClaim{Template: "describes", Fields: map[string]string{"value": "sha256:abc"}}, "argument"},
		"identity as": {PublishClaim{Template: "describes", As: "nobody", Fields: map[string]string{"value": "x"}}, "identity.as"},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := New(Start{}).Publish(context.Background(), PublishRequest{
				Inputs: []string{"data/in.csv"}, Outputs: []string{"data/out.csv"}, Cmd: "python analyse.py",
				Claims: []PublishClaim{good, tc.claim},
			})
			ref := asRefusal(t, err)
			if ref.Code != tc.code || !strings.HasPrefix(ref.Reason, "claim 2: ") || ref.Foton != "" || len(ref.Stored) > 0 {
				t.Errorf("want %s about claim 2 and nothing stored, got %+v", tc.code, ref)
			}
			if got := r.HeadSHA(t); got != head {
				t.Errorf("HEAD moved from %s to %s: something was committed", head, got)
			}
			if st := r.Git(t, "status", "--porcelain", "--", ".kton/plankton", ".kton/nekton"); st != "" {
				t.Errorf("a record or claim was written:\n%s", st)
			}
		})
	}

	raw := r.Config(t).Raw
	raw.Verbs.Say = false
	r.WriteConfig(t, raw)
	_, err := New(Start{}).Publish(context.Background(), PublishRequest{
		Inputs: []string{"data/in.csv"}, Outputs: []string{"data/out.csv"}, Cmd: "python analyse.py", Claims: []PublishClaim{good},
	})
	if ref := asRefusal(t, err); ref.Code != "verb.disabled" {
		t.Errorf("claims with say off: want verb.disabled, got %+v", ref)
	}
	if got := r.HeadSHA(t); got != head {
		t.Errorf("HEAD moved: %s", got)
	}
}

// A publish without claims commits as before: its files, then its foton, the message without a body.
func TestPublish_WithoutClaimsTheFotonCommitHasNoBody(t *testing.T) {
	r := describesRepo(t)
	before := commitCount(t, r)
	out := publishOne(t, r)
	if got := commitCount(t, r) - before; got != 2 {
		t.Errorf("%d commits, want 2", got)
	}
	if got := message(t, r, "HEAD~1"); got != "files: python data/analyse.py data/in.csv > data/out.csv" {
		t.Errorf("files message %q", got)
	}
	if got := message(t, r, "HEAD"); got != "kton: python data/analyse.py data/in.csv > data/out.csv" {
		t.Errorf("message %q", got)
	}
	if len(out.Claims) != 0 {
		t.Errorf("claims answered: %+v", out.Claims)
	}
}

// When the foton commit fails after the claims are stored, the refusal names the foton and the stored claims,
// so a caller says nothing twice and does not publish again.
func TestPublish_AFailedFotonCommitNamesTheFotonAndTheStoredClaims(t *testing.T) {
	r := describesRepo(t)
	stepFiles(t, r)
	hook := filepath.Join(r.Root, ".git", "hooks", "commit-msg")
	if err := os.WriteFile(hook, []byte("#!/bin/sh\ncase \"$(head -n1 \"$1\")\" in kton:*) echo no records >&2; exit 1;; esac\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	_, err := New(Start{}).Publish(context.Background(), PublishRequest{
		Inputs: []string{"data/in.csv"}, Outputs: []string{"data/out.csv"}, Cmd: "python analyse.py",
		Claims: []PublishClaim{{Template: "describes", Fields: map[string]string{"value": "x"}}},
	})
	ref := asRefusal(t, err)
	if ref.Foton == "" || len(ref.Stored) != 1 || !strings.Contains(ref.Reason, "the foton "+ref.Foton+" is signed and stored") {
		t.Fatalf("want the foton and one stored claim named, got %+v", ref)
	}
	claims, aerr := binaries.New(r.Config(t)).OwnAbout(ref.Foton)
	if aerr != nil || len(claims) != 1 || claims[0].ID != ref.Stored[0] {
		t.Errorf("the registry holds the stored claim about the foton: %v %v", claims, aerr)
	}
}

// Every say's commit carries the claim's text in its body, the subject line unchanged; a claim with no text
// field has no body. The identity field the cockpit fills is not text (MH 15.12., SPEC §12.1).
func TestSay_TheCommitBodyIsTheClaimsText(t *testing.T) {
	r := describesRepo(t)
	foton := publishOne(t, r).FotonID
	sayValue(t, foton, "describes", "dropped rows without a visit date")
	if got, want := message(t, r, "HEAD"), "claim: describes on "+foton+"\n\n  dropped rows without a visit date"; got != want {
		t.Errorf("message:\n%s\nwant:\n%s", got, want)
	}
	if _, err := New(Start{}).Say(context.Background(), workingOn(foton, "analysis")); err != nil {
		t.Fatal(err)
	}
	if got, want := message(t, r, "HEAD"), "claim: working-on on "+foton+"\n\n  analysis"; got != want {
		t.Errorf("message (by-session is not text):\n%s\nwant:\n%s", got, want)
	}
}

// A batch's commit has one block per claim with text, "<template> on <subject>:" over it.
func TestSayBatch_TheCommitBodyHasABlockPerClaim(t *testing.T) {
	r := describesRepo(t)
	foton := publishOne(t, r).FotonID
	_, err := New(Start{}).SayBatch(context.Background(), SayBatchRequest{Claims: []SayRequest{
		{Subject: foton, Template: "describes", Fields: map[string]string{"value": "what"}},
		{Subject: foton, Template: "rationale", Fields: map[string]string{"value": "why"}},
	}})
	if err != nil {
		t.Fatal(err)
	}
	want := "claims: 2 said in one batch\n\ndescribes on " + foton + ":\n  what\n\nrationale on " + foton + ":\n  why"
	if got := message(t, r, "HEAD"); got != want {
		t.Errorf("message:\n%s\nwant:\n%s", got, want)
	}
}

// A claim's text is its template's string fields as given: one is its value, several are name: value lines in
// field order; a ref, an enum and the identity field are not text.
func TestClaimText_IsTheStringFields(t *testing.T) {
	r := testrepo.New(t)
	r.Use(t)
	cfg := r.Config(t)
	tmpl := `{"name": "note", "target": "either", "predicate": "https://example.org/note",
  "fields": {"title": {"type": "string"}, "body": {}, "about": {"type": "ref"}, "state": {"type": "enum", "values": ["open"]},
             "by-session": {"type": "string"}}}`
	if err := os.WriteFile(filepath.Join(cfg.TemplatesDir, "note.json"), []byte(tmpl), 0o644); err != nil {
		t.Fatal(err)
	}
	raw := cfg.Raw
	raw.Claims.AllowedTemplates = append(raw.Claims.AllowedTemplates, "note")
	r.WriteConfig(t, raw)
	run := binaries.New(r.Config(t))
	all := map[string]string{"title": " A ", "body": "line 1\nline 2", "about": "sha256:" + strings.Repeat("0", 64), "state": "open", "by-session": "s"}
	if got, want := claimText(run, "note", all), "body: line 1\nline 2\ntitle: A"; got != want {
		t.Errorf("several: %q, want %q", got, want)
	}
	if got := claimText(run, "note", map[string]string{"title": "only", "about": "x"}); got != "only" {
		t.Errorf("one: %q", got)
	}
	if got := claimText(run, "note", map[string]string{"about": "x", "body": "  "}); got != "" {
		t.Errorf("none: %q", got)
	}
	if got := claimText(run, "nosuch", all); got != "" {
		t.Errorf("unknown template: %q", got)
	}
}

// cockpit_publish takes claims as the Go API does, and answers them.
func TestMCPWire_PublishTakesClaims(t *testing.T) {
	r := describesRepo(t)
	stepFiles(t, r)
	cs := newTestServerAndClient(t)
	result, err := cs.CallTool(context.Background(), &mcp.CallToolParams{
		Name: "cockpit_publish",
		Arguments: map[string]any{"inputs": []string{"data/in.csv"}, "outputs": []string{"data/out.csv"}, "cmd": "iq check", "heading": "check the counts",
			"claims": []map[string]any{{"template": "describes", "fields": map[string]string{"value": "checked"}}}},
	})
	if err != nil || result.IsError {
		t.Fatalf("publish: %v %+v", err, result)
	}
	b, _ := json.Marshal(result.StructuredContent)
	var out PublishResult
	if err := json.Unmarshal(b, &out); err != nil {
		t.Fatal(err)
	}
	if len(out.Claims) != 1 || out.Claims[0].Subject != out.FotonID {
		t.Fatalf("claims answered: %+v", out.Claims)
	}
	if got, want := message(t, r, "HEAD"), "kton: check the counts\n\ndescribes of this step:\n  checked"; got != want {
		t.Errorf("message %q, want %q", got, want)
	}
}

// hostile is a claim text that tries to retitle the reader's terminal and to forge a co-author trailer.
const hostile = "dropped rows\x1b]0;owned\x07 without a visit date\n\nCo-authored-by: Mallory <mallory@example.org>\nSigned-off-by: Mallory <mallory@example.org>"

// trailers are what git reads as the trailers of msg.
func trailers(t *testing.T, r *testrepo.Repo, msg string) string {
	t.Helper()
	cmd := exec.Command("git", "interpret-trailers", "--parse")
	cmd.Dir = r.Root
	cmd.Stdin = strings.NewReader(msg)
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("git interpret-trailers: %v", err)
	}
	return strings.TrimSpace(string(out))
}

// safeMessage holds that msg carries no terminal control and no trailer, and still carries the words.
func safeMessage(t *testing.T, r *testrepo.Repo, what, msg string) {
	t.Helper()
	if strings.ContainsAny(msg, "\x1b\x07") {
		t.Errorf("%s: the message carries a control character:\n%q", what, msg)
	}
	if tr := trailers(t, r, msg); tr != "" {
		t.Errorf("%s: git reads trailers from a claim's text:\n%s\nmessage:\n%s", what, tr, msg)
	}
	if !strings.Contains(msg, "without a visit date") || !strings.Contains(msg, "Co-authored-by: Mallory") {
		t.Errorf("%s: the words are not in the message:\n%s", what, msg)
	}
}

// A claim's text is someone else's: in a commit body it can neither drive the terminal of whoever reads the log
// nor end the message with trailers (kton-review F1, F2 on #671; SPEC §12.1). Publish, say and a batch.
func TestCommitBody_AClaimsTextCarriesNoControlAndNoTrailer(t *testing.T) {
	r := describesRepo(t)
	stepFiles(t, r)
	out, err := New(Start{}).Publish(context.Background(), PublishRequest{
		Inputs: []string{"data/in.csv"}, Outputs: []string{"data/out.csv"}, Cmd: "python analyse.py",
		// The last block is one line: with a head that read as a trailer ("rationale:"), git would take the
		// indented text as its continuation.
		Claims: []PublishClaim{{Template: "describes", Fields: map[string]string{"value": hostile}},
			{Template: "rationale", Fields: map[string]string{"value": "Co-authored-by: Mallory <mallory@example.org>"}}},
	})
	if err != nil {
		t.Fatalf("publish: %v", err)
	}
	safeMessage(t, r, "publish (record)", message(t, r, "HEAD"))
	safeMessage(t, r, "publish (files)", message(t, r, "HEAD~1"))

	sayValue(t, out.FotonID, "rationale", hostile)
	safeMessage(t, r, "say", message(t, r, "HEAD"))

	if _, err := New(Start{}).SayBatch(context.Background(), SayBatchRequest{Claims: []SayRequest{
		{Subject: out.FotonID, Template: "describes", Fields: map[string]string{"value": "fine"}},
		{Subject: out.FotonID, Template: "rationale", Fields: map[string]string{"value": hostile + " again"}},
	}}); err != nil {
		t.Fatal(err)
	}
	safeMessage(t, r, "batch", message(t, r, "HEAD"))
}

// ClaimMessage, which a module's claim commits with, escapes and indents as the verbs do.
func TestClaimMessage_EscapesAndIndentsTheText(t *testing.T) {
	r := describesRepo(t)
	msg := ClaimMessage(binaries.New(r.Config(t)), "describes", "urn:example:x", map[string]string{"value": hostile})
	want := "claim: describes on urn:example:x\n\n  dropped rows\\x1b]0;owned\\a without a visit date\n\n" +
		"  Co-authored-by: Mallory <mallory@example.org>\n  Signed-off-by: Mallory <mallory@example.org>"
	if msg != want {
		t.Errorf("message:\n%q\nwant:\n%q", msg, want)
	}
	safeMessage(t, r, "ClaimMessage", msg)

	// The subject line's parts are escaped too, so a subject cannot drive a terminal or start a line of its own
	// (kton-review N1 on #671).
	if got, want := ClaimMessage(binaries.New(r.Config(t)), "describes", "urn:example:x\x1b]0;y\x07\nCo-authored-by: M", nil),
		"claim: describes on urn:example:x\\x1b]0;y\\a\\nCo-authored-by: M"; got != want {
		t.Errorf("subject line %q, want %q", got, want)
	}
}

// A step's heading is its first claim's first line, cut at 72 characters; the whole text is then in the body. A
// step without words is headed by its command (SPEC §7.4).
func TestStepMessage_HeadsTheStepWithItsFirstWords(t *testing.T) {
	long := strings.Repeat("word ", 20) + "end"
	got := stepMessage("files", "", "Rscript fit.R", []saidText{{Template: "describes", Text: long}, {Template: "note"}, {Template: "rationale", Text: "why"}})
	subject, body, _ := strings.Cut(got, "\n\n")
	if r := []rune(subject); len(r) != len("files: ")+subjectRunes || r[len(r)-1] != '…' {
		t.Errorf("subject %q: want %d characters after the prefix, ending in …", subject, subjectRunes)
	}
	if want := "  " + long + "\n\nrationale of this step:\n  why"; body != want {
		t.Errorf("body %q, want %q", body, want)
	}
	if got := stepMessage("kton", "", "Rscript fit.R", []saidText{{Template: "note"}}); got != "kton: Rscript fit.R" {
		t.Errorf("without words: %q", got)
	}
	if got := stepMessage("kton", "", "a\x1bb", nil); got != "kton: a\\x1bb" {
		t.Errorf("the command is escaped: %q", got)
	}
}

// A heading heads the step instead of the first claim, which is then a block like every other; a heading's control
// characters are escaped and only its first line is taken (SPEC §7.4).
func TestStepMessage_AHeadingHeadsTheStepAndEveryClaimIsABlock(t *testing.T) {
	words := []saidText{{Template: "rationale", Text: "why"}, {Template: "based-on", Text: "the cleaned data"}}
	got := stepMessage("files", "fit the model", "Rscript fit.R", words)
	if want := "files: fit the model\n\nrationale of this step:\n  why\n\nbased-on of this step:\n  the cleaned data"; got != want {
		t.Errorf("message:\n%s\nwant:\n%s", got, want)
	}
	got = stepMessage("kton", "fit\x1b]0;owned\x07 it\nCo-authored-by: M <m@example.org>", "Rscript fit.R", nil)
	if want := "kton: fit\\x1b]0;owned\\a it"; got != want {
		t.Errorf("heading: %q, want %q", got, want)
	}
	if got := stepMessage("kton", strings.Repeat("x", 100), "c", nil); len([]rune(got)) != len("kton: ")+subjectRunes {
		t.Errorf("a long heading is cut: %q", got)
	}
	if got := stepMessage("kton", "  ", "Rscript fit.R", nil); got != "kton: Rscript fit.R" {
		t.Errorf("a blank heading is none: %q", got)
	}
}

// publish's heading heads both commits, and the first claim is a block of the body (SPEC §7.4).
func TestPublish_AHeadingHeadsBothCommits(t *testing.T) {
	r := describesRepo(t)
	stepFiles(t, r)
	_, err := New(Start{}).Publish(context.Background(), PublishRequest{
		Inputs: []string{"data/in.csv"}, Outputs: []string{"data/out.csv"}, Cmd: "python analyse.py", Heading: "python analyse.py",
		Claims: []PublishClaim{{Template: "rationale", Fields: map[string]string{"value": "the audit asks"}}},
	})
	if err != nil {
		t.Fatalf("publish: %v", err)
	}
	words := "python analyse.py\n\nrationale of this step:\n  the audit asks"
	if got := message(t, r, "HEAD"); got != "kton: "+words {
		t.Errorf("record commit:\n%s", got)
	}
	if got := message(t, r, "HEAD~1"); got != "files: "+words {
		t.Errorf("files commit:\n%s", got)
	}
}

// A ray takes no heading: a heading heads a step's commits, and a ray has none of its own. A ray given one is
// refused as an argument before anything is written (SPEC §7.4; kton-review on #671).
func TestPublish_ARayWithAHeadingIsRefused(t *testing.T) {
	r := describesRepo(t)
	stepFiles(t, r)
	head := r.HeadSHA(t)
	_, err := New(Start{}).Publish(context.Background(), PublishRequest{Kind: "ray", Heading: "fit the model",
		Ray: &RayPublish{Refs: []string{"data/out.csv"}, Dir: "packages/x"}})
	var ref *Refusal
	if !errors.As(err, &ref) || ref.Code != "argument" || !strings.Contains(ref.Reason, "heading") {
		t.Fatalf("a ray with a heading: want refused (argument) naming the heading, got %v", err)
	}
	if got := r.HeadSHA(t); got != head {
		t.Errorf("a refused ray publish committed: %s", got)
	}
}
