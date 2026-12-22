package sessionmod

import (
	"os"
	"strings"
	"testing"
)

// bb4 on v0.5.44 (MH): a wake into a lane attached at an idle prompt showing a suggestion was kept ("a wake-up waits
// for your next turn") and typed once the terminal detached. Claude Code cuts a ghost text that does not fit its
// line with "…" at the last column, and tmux's capture then ends that line without the reset: the dim run goes on
// into the next line ("\x1b[0m" opens it). The old check removed only "\x1b[2m…\x1b[0m" within a line, so the ghost
// read as typed. An attached terminal narrower than the window the session was started in (200 columns) cut the
// suggestion; detached, the window was wide again, the suggestion fitted, and the wake was typed.

// Real captures (`tmux capture-pane -e -p`, claude-code 2.1.354), whole bottom of the pane.
var (
	rule154 = "\x1b[38;5;244m" + strings.Repeat("─", 154)
	// bb4, lane-a: idle, a terminal attached (154 columns), a suggestion showing; a status and an update note above
	bb4SuggestionAttached = "\x1b[38;5;248m✻ Sautéed for 16s · done 6:52 AM\x1b[39m\n" +
		strings.Repeat(" ", 114) + "\x1b[38;5;114m✔ Update installed · Restart to update\x1b[39m\n" +
		rule154 + "\n" +
		"\x1b[39m❯\u00a0\x1b[2myes, propose the rule to lane-b\x1b[0m\n" +
		rule154 + "\n" +
		"  \x1b[38;5;220m⏵⏵ auto mode on \x1b[38;5;248m(shift+tab to cycle)\x1b[39m\n"
	// bb4, lane-b: idle, nothing attached, an empty prompt
	bb4EmptyPrompt = "  addressed.\n\n" +
		rule154 + "\n" +
		"\x1b[39m❯\u00a0\n" +
		rule154 + "\n" +
		"  \x1b[38;5;220m⏵⏵ auto mode on\x1b[39m \x1b[38;5;248m(shift+tab to cycle)\x1b[39m\n"
	// the placeholder of an idle prompt in a 24-column window: cut with "…" at the last column, and the line has no
	// reset (the next one opens with it)
	cutAtTheEdge = "  \x1b[4m/letter\x1b[0m\x1b[38;5;248m to open\x1b[39m\n" +
		"\x1b[38;5;244m" + strings.Repeat("─", 24) + "\n" +
		"\x1b[39m❯\u00a0\x1b[2mTry \"fix typechec…\n" +
		"\x1b[0m\x1b[38;5;244m" + strings.Repeat("─", 24) + "\n" +
		"\x1b[39m  \x1b[38;5;220m⏵⏵ auto mode on\x1b[39m\n"
)

func TestTheRealCapturesReadAsAnEmptyInputLine(t *testing.T) {
	a := ClaudeAdapter{}
	for name, screen := range map[string]string{
		"bb4 lane-a, a suggestion, attached": bb4SuggestionAttached, "bb4 lane-b, an empty prompt": bb4EmptyPrompt,
		"a ghost cut at the last column": cutAtTheEdge,
	} {
		if !a.InputEmpty(screen) || !a.Idle(screen) || a.Working(screen) || a.Dialog(screen) {
			t.Errorf("%s: InputEmpty %v Idle %v Working %v Dialog %v", name, a.InputEmpty(screen), a.Idle(screen),
				a.Working(screen), a.Dialog(screen))
		}
	}
	// typed text cut at the last column is still typed
	if typed := strings.Replace(cutAtTheEdge, "\x1b[2mTry", "Try", 1); a.InputEmpty(typed) {
		t.Errorf("typed text at the last column reads as empty: %q", typed)
	}
}

// Golden input lines in the forms tmux writes. tmux writes one SGR sequence per change and merges the attributes of
// a cell into it, so a dim character under a drawn cursor reads "\x1b[2;7m" and the dim text after it "\x1b[0;2m".
const (
	// the box Claude Code draws around its input line (2.1.x)
	boxTop = "\x1b[38;5;244m────────────────────────────────────────\n"
	boxEnd = "\n\x1b[38;5;244m────────────────────────────────────────\n" +
		"\x1b[39m  \x1b[38;5;220m⏵⏵ auto mode on\x1b[38;5;248m (shift+tab to cycle)\x1b[39m\n"

	// the empty prompt
	ghostEmpty = "\x1b[39m❯\u00a0"
	// the placeholder on an empty prompt, captured from a real claude 2.1.354 at its idle prompt, unattached and
	// attached and focused alike
	ghostPlaceholder = "\x1b[39m❯\u00a0\x1b[2mTry \"write a test for <filepath>\"\x1b[0m"
	// a suggested next prompt with a cursor drawn on its first character: dim and inverse merged into one sequence
	ghostSuggestion = "\x1b[39m❯\u00a0\x1b[2;7mF\x1b[0;2mix the failing test in the parser\x1b[0m"
	// a suggestion drawn dim and italic
	ghostItalic = "\x1b[39m❯\u00a0\x1b[2;3mrun the tests again\x1b[0m"
	// a suggestion drawn grey instead of dim: 256-colour, bright black and true colour
	ghostGrey256  = "\x1b[39m❯\u00a0\x1b[38;5;246mcommit the change\x1b[39m"
	ghostGrey90   = "\x1b[39m❯\u00a0\x1b[90mcommit the change\x1b[39m"
	ghostGreyTrue = "\x1b[39m❯\u00a0\x1b[38;2;153;153;153mcommit the change\x1b[39m"

	// text a person typed, in normal intensity
	typedPlain = "\x1b[39m❯\u00a0half typed"
	// typed text and a ghost completion after it: the typed part counts
	typedThenGhost = "\x1b[39m❯\u00a0/mo\x1b[2mdel\x1b[0m"
	// typed text with the drawn cursor (inverse, not dim) on the character after it
	typedThenCursor = "\x1b[39m❯\u00a0fix it\x1b[7m \x1b[0m"
	// typed text after a dim run, as tmux writes it (it ends the run with a reset), and as the program wrote it
	// (normal intensity, 22)
	typedAfterGhost   = "\x1b[39m❯\u00a0\x1b[2mghost\x1b[0mX"
	typedAfterGhost22 = "\x1b[39m❯\u00a0\x1b[2mghost\x1b[22mX"
	// typed text in colour (bash mode draws its input pink)
	typedColoured = "\x1b[39m❯\u00a0\x1b[38;5;211mls -l\x1b[39m"
)

func TestGhostTextIsNotTypedInput(t *testing.T) {
	a := ClaudeAdapter{}
	for name, line := range map[string]string{
		"empty prompt": ghostEmpty, "placeholder": ghostPlaceholder, "suggestion under a drawn cursor": ghostSuggestion,
		"dim italic suggestion": ghostItalic, "grey 256": ghostGrey256, "bright black": ghostGrey90,
		"true-colour grey": ghostGreyTrue,
	} {
		if !a.InputEmpty("text\n" + boxTop + line + boxEnd) {
			t.Errorf("%s reads as typed input: %q", name, line)
		}
		if !a.Idle("text\n" + boxTop + line + boxEnd) {
			t.Errorf("%s: the program does not read as idle", name)
		}
	}
	for name, line := range map[string]string{
		"typed": typedPlain, "typed then a ghost completion": typedThenGhost, "typed then the cursor": typedThenCursor,
		"typed after a dim run": typedAfterGhost, "typed after normal intensity": typedAfterGhost22,
		"typed in colour": typedColoured,
	} {
		if a.InputEmpty("text\n" + boxTop + line + boxEnd) {
			t.Errorf("%s reads as an empty input line: %q", name, line)
		}
	}
	// no prompt drawn, and a queued message behind an empty prompt, are not an empty input line
	if a.InputEmpty("") || a.InputEmpty(boxTop+boxEnd) {
		t.Error("a pane with no prompt reads as an empty input line")
	}
	if a.InputEmpty(boxTop + ghostSuggestion + boxEnd + "\x1b[38;5;248mPress up to edit queued messages\x1b[39m\n") {
		t.Error("a queued message reads as an empty input line")
	}
}

// suggests draws Claude Code's prompt with a suggested next prompt under a drawn cursor (ghostSuggestion), and
// draws it again after every line it reads, which it appends to its transcript as the fake does.
type suggests struct {
	drawing
	line string
}

func (s suggests) Command(ses Session, resume bool) []string {
	return []string{"sh", "-c", `printf '\n%s' "$1"; while IFS= read -r l; do printf '%s\n' "$l" >> "$0"; ` +
		`printf '\n%s' "$1"; done`, s.fake.real(ses), s.line}
}

func suggestsHost(t *testing.T, line string) *Host {
	t.Helper()
	h := host(t, fake{})
	h.Adapter = suggests{drawing{fake: h.Adapter.(fake)}, line}
	started(t, h)
	h.watched = func(string) int { return 1 }
	return h
}

// bb4 (MH): a wake into an attached terminal at an idle prompt is typed even when the prompt shows a suggestion.
func TestWakeTypesIntoAnAttachedSessionShowingASuggestion(t *testing.T) {
	h := suggestsHost(t, ghostSuggestion)
	if r, err := h.Wake("a", "hello"); err != nil || r != "arrived" {
		t.Fatalf("wake while attached at a prompt showing a suggestion = %q, %v (screen %q)", r, err, h.screen("a"))
	}
	if b, _ := os.ReadFile(h.Adapter.Transcript(*h.Config.Sessions["a"])); !strings.Contains(string(b), "hello") {
		t.Fatalf("transcript %q", b)
	}
}

// fills draws the prompt with a dim suggestion that fills its line to the last column of the pane, as Claude Code
// draws one cut with "…" in a terminal narrower than the suggestion, and draws it again after every line it reads.
type fills struct{ drawing }

func (f fills) Command(ses Session, resume bool) []string {
	return []string{"sh", "-c", `draw() { set -- $(stty size); n=$(($2 - 3)); ` +
		`printf '\n\033[39m\342\235\257\302\240\033[2m%s\342\200\246\033[0m\n' "$(printf '%*s' "$n" '' | tr ' ' s)"; }; ` +
		`draw; while IFS= read -r l; do printf '%s\n' "$l" >> "$0"; draw; done`, f.fake.real(ses)}
}

// The bb4 case through tmux: the suggestion reaches the last column of the attached pane, and the wake is typed.
func TestWakeTypesIntoAnAttachedSessionWhoseSuggestionReachesTheEdge(t *testing.T) {
	h := host(t, fake{})
	h.Adapter = fills{drawing{fake: h.Adapter.(fake)}}
	started(t, h)
	h.watched = func(string) int { return 1 }
	h.wait(0.3)
	scr := h.screen("a")
	if i := strings.LastIndex(scr, "❯"); i < 0 || !strings.HasSuffix(strings.SplitN(scr[i:], "\n", 2)[0], "s…") {
		t.Fatalf("the suggestion does not reach the last column with no reset on its line: %q", scr)
	}
	if r, err := h.Wake("a", "hello"); err != nil || r != "arrived" {
		t.Fatalf("wake while attached at a suggestion that reaches the edge = %q, %v (screen %q)", r, err, h.screen("a"))
	}
	if b, _ := os.ReadFile(h.Adapter.Transcript(*h.Config.Sessions["a"])); !strings.Contains(string(b), "hello") {
		t.Fatalf("transcript %q", b)
	}
}

// #918's rule stays for text typed in normal intensity, also with a ghost completion after it: kept, not mixed.
func TestWakeKeptWhileAttachedWithTypedTextAndAGhostCompletion(t *testing.T) {
	h := suggestsHost(t, typedThenGhost)
	if r, _ := h.Wake("a", "hello"); r != "queued: a person is attached" {
		t.Fatalf("wake while attached with typed text and a ghost completion = %q", r)
	}
	if b, _ := os.ReadFile(h.Adapter.Transcript(*h.Config.Sessions["a"])); strings.Contains(string(b), "hello") {
		t.Fatal("typed into a person's input")
	}
	if strings.Contains(h.screen("a"), "hello") {
		t.Fatalf("the person's input changed: %q", h.screen("a"))
	}
}

// a colour's own numbers are not read as attributes, and only a near-grey true colour is ghost
func TestColourNumbersAreNotReadAsGhost(t *testing.T) {
	a := ClaudeAdapter{}
	for name, line := range map[string]string{
		"256-colour 2":  "\x1b[39m❯ \x1b[38;5;2mls -l\x1b[39m",
		"256-colour 90": "\x1b[39m❯ \x1b[38;5;90mls -l\x1b[39m",
		"background 2":  "\x1b[39m❯ \x1b[48;5;2mls -l\x1b[49m",
		"true colour 2": "\x1b[39m❯ \x1b[38;2;2;200;2mls -l\x1b[39m",
		"reddish":       "\x1b[39m❯ \x1b[38;2;200;120;120mls -l\x1b[39m",
	} {
		if a.InputEmpty(line) {
			t.Errorf("%s: typed text reads as an empty input line: %q", name, line)
		}
	}
}

// pastedText is a real capture (claude-code 2.1.354, tmux capture-pane -e -p) of the input line after a bracketed
// paste of five lines, not sent: Claude Code collapses it into a placeholder drawn in normal intensity, and the hint
// below it in grey. A person's pasted input is typed: a wake is not typed into it (#918).
const pastedText = "\x1b[38;5;244m" + "────────────────────────────────────────" + "\n" +
	"\x1b[39m❯\u00a0[Pasted text #1 +5 lines]\n" +
	"\x1b[38;5;244m" + "────────────────────────────────────────" + "\n" +
	"\x1b[39m  \x1b[38;5;248mpaste again to expand\x1b[39m\n"

func TestAPastedTextPlaceholderIsTypedInput(t *testing.T) {
	if (ClaudeAdapter{}).InputEmpty(pastedText) {
		t.Fatalf("a pasted text placeholder reads as an empty input line: %q", pastedText)
	}
}
