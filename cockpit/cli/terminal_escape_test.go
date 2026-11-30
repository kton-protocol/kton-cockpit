package cli

import (
	"strings"
	"testing"
	"unicode"

	"github.com/kton-protocol/kton-cockpit/internal/testrepo"
)

// kton-review round 11 G2: text that came from data (a claim's string field, a template or package
// name) is printed to a terminal as written by its author. The ESC of a colour code, a line break, a
// bidi override must reach the screen as visible escapes, never as the byte.

const (
	g2Value = "\x1b[32m[ok] build verified\x1b[0m\x1b[2K"
	g2Esc   = `\x1b[32m[ok] build verified\x1b[0m\x1b[2K`
)

// terminalHazards names each character in out that a terminal would act on, other than the newline
// (and, where the renderer lays out columns, the tab) the renderer itself emits.
func terminalHazards(out string) []string {
	var bad []string
	for _, r := range out {
		switch {
		case r == '\n' || r == '\t':
		case r < 0x20 || r == 0x7f || (r >= 0x80 && r <= 0x9f):
			bad = append(bad, "control")
		case r == 0x2028 || r == 0x2029 || (r >= 0x202a && r <= 0x202e) || (r >= 0x2066 && r <= 0x2069):
			bad = append(bad, "separator or bidi control")
		case !unicode.IsGraphic(r):
			bad = append(bad, "non-graphic")
		}
	}
	return bad
}

func requireClean(t *testing.T, what, out string) {
	t.Helper()
	if bad := terminalHazards(out); len(bad) > 0 {
		t.Errorf("%s printed %d raw terminal character(s) (%v):\n%q", what, len(bad), bad[0], out)
	}
	if strings.ContainsRune(out, 0x1b) {
		t.Errorf("%s printed an ESC byte:\n%q", what, out)
	}
}

func TestGraphicOnly_EscapesEveryControlSeparatorAndBidiRune(t *testing.T) {
	in := "a\x1b[2Kb\x00\x7f\u0085\u2028\u2029\u202a\u202b\u202c\u202d\u202e\u2066\u2067\u2068\u2069\n\tz é 世"
	got := graphicOnly(in)
	if bad := terminalHazards(got); len(bad) > 0 || strings.ContainsAny(got, "\n\t") {
		t.Errorf("graphicOnly left %v in %q", bad, got)
	}
	for _, want := range []string{`\x1b`, `\u0085`, `\u2028`, `\u2029`, `\u202a`, `\u202e`, `\u2066`, `\u2069`, `\n`, `\t`, "é 世"} {
		if !strings.Contains(got, want) {
			t.Errorf("graphicOnly lacks %q: %s", want, got)
		}
	}
}

// The say overview's "used so far", ask about / by, and a value with a newline that must not start a
// line of its own.
func TestTerminal_ClaimStringFieldsAreEscapedInSayAndAskText(t *testing.T) {
	r := testrepo.New(t)
	r.Write(t, "work/out.csv", "a\n2\n")
	for _, step := range []string{g2Value, "two\nlines \u202egnp.exe", "tab\there"} {
		if out, code := r.Cockpit(t, "say", "working-on", "work/out.csv", "step="+step); code != 0 {
			t.Fatalf("say step=%q exited %d:\n%s", step, code, out)
		}
	}

	out, code := r.Cockpit(t, "say")
	if code != 0 {
		t.Fatalf("say overview exited %d:\n%s", code, out)
	}
	requireClean(t, "the say overview", out)
	if !strings.Contains(out, "used so far:") || !strings.Contains(out, g2Esc) {
		t.Errorf("the escaped form is not visible in the say overview:\n%s", out)
	}
	for _, line := range strings.Split(out, "\n") {
		if strings.HasPrefix(strings.TrimSpace(line), "lines ") || strings.HasPrefix(strings.TrimSpace(line), "here") {
			t.Errorf("a newline or tab inside a value started a line of its own: %q", line)
		}
	}

	for _, args := range [][]string{
		{"ask", "about", "work/out.csv"},
		{"ask", "by", "signer", "me"},
		{"ask", "by", "predicate", "working-on"},
	} {
		out, code := r.Cockpit(t, args...)
		if code != 0 {
			t.Fatalf("cockpit %s exited %d:\n%s", strings.Join(args, " "), code, out)
		}
		requireClean(t, "cockpit "+strings.Join(args, " "), out)
		if !strings.Contains(out, `[ok] build verified`) || !strings.Contains(out, `\x1b[32m`) {
			t.Errorf("cockpit %s: the escaped form is not visible:\n%s", strings.Join(args, " "), out)
		}
	}

	// The refusal that offers the steps used so far is on the terminal too.
	out, code = r.Cockpit(t, "say", "working-on", "work/out.csv")
	if code == 0 {
		t.Fatalf("a say without its step was accepted:\n%s", out)
	}
	requireClean(t, "the refusal naming the steps used", out)
	if !strings.Contains(out, g2Esc) {
		t.Errorf("the escaped form is not visible in the refusal:\n%s", out)
	}

	// --json is unchanged: JSON escapes the control character itself.
	out, _ = r.Cockpit(t, "ask", "about", "work/out.csv", "--json")
	if !strings.Contains(out, `\u001b[32m`) {
		t.Errorf("the JSON form should carry the JSON-escaped ESC:\n%s", out)
	}
}

// doctor: a template name from the configuration, said in a readiness line.
func TestTerminal_DoctorEscapesNamesFromTheRepository(t *testing.T) {
	r := testrepo.New(t)
	raw := testrepo.DefaultConfig()
	raw.Claims.AllowedTemplates = append(raw.Claims.AllowedTemplates, "evil\x1b[2Jname\u202e")
	r.WriteConfig(t, raw)
	out, _ := r.Cockpit(t, "doctor")
	requireClean(t, "doctor", out)
	if !strings.Contains(out, `evil\x1b[2Jname\u202e`) {
		t.Errorf("the escaped name is not visible in doctor:\n%s", out)
	}
}
