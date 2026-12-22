package sessionmod

import (
	"os"
	"strings"
	"testing"
)

// Golden input lines as `tmux capture-pane -e -p` gives them. tmux writes one SGR sequence per change and merges
// the attributes of a cell into it, so a dim character under a drawn cursor reads "\x1b[2;7m" and the dim text
// after it "\x1b[0;2m" (bb4 on v0.5.44: a suggestion drawn so read as typed, and a wake into an attached idle
// session was kept until the terminal detached).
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
