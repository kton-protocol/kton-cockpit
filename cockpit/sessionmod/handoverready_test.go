package sessionmod

import (
	"bytes"
	"strings"
	"testing"
)

// placeholder is Claude Code's input line as `tmux capture-pane -e` showed it right after the program drew its
// prompt (2.1.x): the ❯, a no-break space and the dimmed suggestion, which is not typed input.
const placeholder = "\x1b[39m❯ \x1b[2mTry \"create a util logging.py that…\"\x1b[0m"

// drawing reads its pane as Claude Code does (the real adapter's checks) over the fake's shell program, which
// draws nothing for its first `delay` seconds (as the resumed program did for half a second) and then, unless
// delay is empty, the real capture of the prompt with its suggestion.
type drawing struct {
	fake
	delay string
}

func (d drawing) Command(s Session, resume bool) []string {
	if d.delay == "" { // never draws its prompt
		return []string{"sh", "-c", `while IFS= read -r l; do :; done`}
	}
	return []string{"sh", "-c", `sleep "$1"; printf '\n%s' "$2"; while IFS= read -r l; do :; done`, "sh",
		d.delay, placeholder}
}
func (d drawing) InputEmpty(screen string) bool { return ClaudeAdapter{}.InputEmpty(screen) }
func (d drawing) Working(screen string) bool    { return ClaudeAdapter{}.Working(screen) }
func (d drawing) Idle(screen string) bool       { return ClaudeAdapter{}.Idle(screen) }
func (d drawing) Dialog(screen string) bool     { return ClaudeAdapter{}.Dialog(screen) }

func drawingHost(t *testing.T, delay string) *Host {
	t.Helper()
	h := host(t, fake{})
	h.Adapter = drawing{fake: h.Adapter.(fake), delay: delay}
	if err := h.Adopt("a", t.TempDir(), "11111111-2222-3333-4444-555555555555"); err != nil {
		t.Fatal(err)
	}
	return h
}

// The pane of a program that has not drawn its prompt yet reads as typed input; its dimmed suggestion does not.
func TestInputEmptyReadsTheDrawnPromptsSuggestionAsEmpty(t *testing.T) {
	a := ClaudeAdapter{}
	if a.InputEmpty("") || a.InputEmpty("\n\n") {
		t.Error("a pane with no prompt drawn yet reads as empty input")
	}
	if !a.InputEmpty("text\n" + placeholder + "\n") {
		t.Error("the prompt's dimmed suggestion reads as typed input")
	}
	if a.InputEmpty("\x1b[39m❯ half typed\x1b[0m") {
		t.Error("typed text reads as empty input")
	}
}

// ui-shell 17.12.: open asked 0.07 s after handover and was refused with session.input, the resumed program
// still drawing. handover returns once the program shows its empty prompt, and open then goes through.
func TestHandoverReturnsOnceThePromptIsDrawn(t *testing.T) {
	h := drawingHost(t, "0.8")
	if err := h.Handover("a", 0); err != nil {
		t.Fatalf("handover: %v", err)
	}
	if len(h.Warnings) != 0 {
		t.Fatalf("warnings %q", h.Warnings)
	}
	if !strings.Contains(h.screen("a"), "❯") {
		t.Fatalf("handover returned before the prompt was drawn: %q", h.screen("a"))
	}
	if _, err := h.Open("a"); err != nil {
		t.Fatalf("open right after handover: %v", err)
	}
}

// A program that never shows an empty prompt: handover still hands it over, after handoverReady seconds, and
// says so.
func TestHandoverWaitsBoundedForAProgramThatNeverSettles(t *testing.T) {
	h := drawingHost(t, "")
	waited := 0.0
	h.sleep = func(s float64) {
		waited += s
		if waited > 3*handoverReady {
			t.Fatalf("still waiting after %gs: the bound is gone", waited)
		}
	}
	if err := h.Handover("a", 0); err != nil {
		t.Fatalf("handover: %v", err)
	}
	if waited < handoverReady-0.5 || waited > handoverReady+0.5 {
		t.Fatalf("waited %gs, want about %gs", waited, handoverReady)
	}
	if len(h.Warnings) != 1 || !strings.HasPrefix(h.Warnings[0], "session.notready: a shows no empty prompt after 10s") ||
		!strings.HasSuffix(h.Warnings[0], "; handed over anyway") {
		t.Fatalf("warnings %q", h.Warnings)
	}
	if _, _, up := h.pane("a"); !up {
		t.Fatal("not running in tmux after the handover")
	}
}

// busy draws its empty prompt under a turn that runs ("esc to interrupt"): the input line is empty, but open refuses
// a session in a turn, so handover must not count it ready (kton-review on #855).
type busy struct{ drawing }

func (b busy) Command(s Session, resume bool) []string {
	return []string{"sh", "-c", `printf '✻ Working… (esc to interrupt)\n%s' "$1"; while IFS= read -r l; do :; done`, "sh", placeholder}
}

func TestHandoverDoesNotCountAnEmptyPromptUnderARunningTurnAsReady(t *testing.T) {
	h := drawingHost(t, "")
	h.Adapter = busy{h.Adapter.(drawing)}
	h.sleep = func(float64) {}
	if err := h.Handover("a", 0); err != nil {
		t.Fatalf("handover: %v", err)
	}
	if len(h.Warnings) != 1 || !strings.HasPrefix(h.Warnings[0], "session.notready: a shows no empty prompt") {
		t.Fatalf("a program in a turn counted as ready: warnings %q", h.Warnings)
	}
}

// quits ends as soon as it is resumed.
type quits struct{ drawing }

func (q quits) Command(s Session, resume bool) []string { return []string{"sh", "-c", "exit 0"} }

func TestHandoverSaysWhenTheProgramEndsAsItResumes(t *testing.T) {
	h := drawingHost(t, "")
	h.Adapter = quits{h.Adapter.(drawing)}
	waited := 0.0
	h.sleep = func(s float64) { waited += s }
	if err := h.Handover("a", 0); err != nil {
		t.Fatalf("handover: %v", err)
	}
	if len(h.Warnings) != 1 || !strings.Contains(h.Warnings[0], "ended as it resumed") {
		t.Fatalf("warnings %q", h.Warnings)
	}
	if waited >= handoverReady-0.5 {
		t.Fatalf("waited the full %gs for a program that had ended", waited)
	}
}

// The command prints the host's notready warning (SPEC §12.9: on stderr).
func TestHandoverCommandPrintsTheNotReadyWarning(t *testing.T) {
	h := drawingHost(t, "")
	h.sleep = func(float64) {}
	var out bytes.Buffer
	if err := handover(h, "a", 0, &out); err != nil {
		t.Fatalf("handover: %v", err)
	}
	if !strings.HasPrefix(out.String(), "session.notready: a shows no empty prompt") {
		t.Fatalf("the command printed %q", out.String())
	}
}
