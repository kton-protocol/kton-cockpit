package sessionmod

import (
	"cmp"
	"fmt"
	"io"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/kton-protocol/kton-cockpit/internal/termsafe"
)

// `session list` without --json is a short table for a person (and for a page that only shows what the
// command prints): a first line with the time and the counts, then one line per session, those that wait for a
// person first. It says only what List's fields say; --json is List's answer as it is.

// Table widths: a line fits 80 columns. A name longer than tableName is cut with "…".
const (
	tableName  = 28
	tableState = 27 // "● running · waiting for you"
	tableAtt   = 8  // "attached"
)

// The order of the table: these kinds of session, then by name.
const (
	rankPrompt = iota // waits at a dialog a person must answer (State "prompt")
	rankBusy
	rankRunning
	rankHeld
	rankStopped
)

// kind is where a session goes in the table and what its state column says, from List's fields: one word per state,
// the same as the pane and the status (ui-design 21.12.). State's word where it tells (stopped, held, prompt), else
// the busy flag. State "attached" is a running session; the attached column says it. A running session a take holds
// (Taken) is held too: its wakes are kept until release. One open in a window's conversation view (Status
// conversation: the panel, or a take marked conversation, also with a terminal attached, also before its view runs,
// MH/bb3 21.12.) says "● conversation", nothing more (nothing may run yet), in running's place in the order. A session
// that does not run says "— stopped": the module cannot tell one that never started from one that ran and stopped
// (List has only configured sessions, and the host's list for a reader keeps no conversation id), so the table does
// not try.
func kind(st State) (int, string) {
	switch {
	case statusOf(st) == "conversation": // before stopped: a marked take whose view is not up yet (MH/bb3 21.12.)
		return rankRunning, "● conversation"
	case !st.Running || st.State == "stopped":
		return rankStopped, "— stopped"
	case st.State == "held" || st.Taken != "":
		return rankHeld, "● running · held"
	case st.State == "prompt":
		return rankPrompt, "● running · waiting for you"
	case st.Busy:
		return rankBusy, "● running · busy"
	default:
		return rankRunning, "● running"
	}
}

// WriteTable writes l as the short table, the first line stamped with at in its own location. l is not changed.
func WriteTable(w io.Writer, l []State, at time.Time) error {
	rows := slices.Clone(l)
	slices.SortStableFunc(rows, func(a, b State) int {
		ra, _ := kind(a)
		rb, _ := kind(b)
		return cmp.Or(cmp.Compare(ra, rb), strings.Compare(a.Name, b.Name))
	})
	prompts := 0
	for _, st := range rows {
		if r, _ := kind(st); r == rankPrompt {
			prompts++
		}
	}
	var b strings.Builder
	fmt.Fprintf(&b, "%s · %s · %d waiting for you\n", at.Format("2006-01-02 15:04"), plural(len(rows), "session"), prompts)
	width := 0
	for _, st := range rows {
		width = max(width, utf8.RuneCountInString(cut(termsafe.Graphic(st.Name), tableName)))
	}
	for _, st := range rows {
		_, state := kind(st)
		att, open := "", ""
		if st.Attached > 0 {
			att = "attached"
		}
		if st.Pending > 0 {
			open = fmt.Sprintf("%d open", st.Pending)
		}
		line := pad(cut(termsafe.Graphic(st.Name), tableName), width) + "  " + pad(state, tableState) + "  " + pad(att, tableAtt) + "  " + open
		if st.KeyMismatch != "" {
			line = pad(line, width+2+tableState+2+tableAtt+2+len("99 open")) + "  ⚠ key"
		}
		b.WriteString(strings.TrimRight(line, " ") + "\n")
	}
	// what a ⚠ key marks, one line per session below the table
	for _, st := range rows {
		if st.KeyMismatch != "" {
			fmt.Fprintf(&b, "⚠ key %s: %s\n", termsafe.Graphic(st.Name), termsafe.Graphic(st.KeyMismatch))
		}
	}
	_, err := io.WriteString(w, b.String())
	return err
}

func plural(n int, word string) string {
	if n == 1 {
		return "1 " + word
	}
	return fmt.Sprintf("%d %ss", n, word)
}

// cut shortens s to n runes, its last one "…" when it was longer.
func cut(s string, n int) string {
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	return string([]rune(s)[:n-1]) + "…"
}

// pad fills s with spaces to n runes (a rune here is one column: names are escaped to graphic runes, and the
// table's own marks are one column wide).
func pad(s string, n int) string {
	return s + strings.Repeat(" ", max(0, n-utf8.RuneCountInString(s)))
}
