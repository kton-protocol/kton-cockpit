// Package termsafe makes text that came from data fit for a terminal.
//
// A claim's string field, a template's label, a package name or a registry path is written by
// someone else. Printed raw, an ESC byte in it recolours or erases the operator's screen, a newline
// starts a line the cockpit never wrote, a bidi override reorders what is read (kton-review round 11
// G2). Every text (not --json) rendering of such a value goes through Graphic.
package termsafe

import (
	"strconv"
	"strings"
	"unicode"
)

// Graphic writes each rune of s that is not graphic (C0 and C1 controls, DEL, newline, tab, line and
// paragraph separators, bidi controls and every other format character) as a Go escape, so the value
// cannot move the cursor, recolour, forge a line or reorder the output it is printed into.
func Graphic(s string) string {
	var b strings.Builder
	for _, r := range s {
		if unicode.IsGraphic(r) {
			b.WriteRune(r)
			continue
		}
		q := strconv.QuoteRuneToASCII(r) // 'x' with x escaped
		b.WriteString(q[1 : len(q)-1])
	}
	return b.String()
}

// GraphicList is Graphic over each element, joined by sep (the sep is the renderer's own).
func GraphicList(ss []string, sep string) string {
	out := make([]string, len(ss))
	for i, s := range ss {
		out[i] = Graphic(s)
	}
	return strings.Join(out, sep)
}
