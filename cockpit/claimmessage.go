package cockpit

import (
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/kton-protocol/kton-cockpit/internal/binaries"
	"github.com/kton-protocol/kton-cockpit/internal/termsafe"
)

// The commit that carries a claim says what it says (MH 15.12.): its subject line stays the one it always was
// ("claim: <template> on <subject>", "claims: N said in one batch"; a step's are stepMessage's), and the body holds the
// claims' text, one block per claim, so `git log` reads as the words a person wrote. The text is the claim's
// fields of type string (or untyped) in its template, as the caller gave them: never a field the cockpit fills
// (the identity field), never a ref, file, IRI, enum, date or number. The cockpit knows no template by name
// (PRINCIPLES 4): whatever string fields a template declares are its text (SPEC §12.1).

// claimText is the text of a claim of template with the caller's fields: one text field is its value, several
// are "name: value" lines in field-name order. Empty when the template has no text field the caller filled, or
// the template set cannot be read.
func claimText(r *binaries.Runner, template string, fields map[string]string) string {
	if len(fields) == 0 {
		return ""
	}
	set, err := r.Templates()
	if err != nil {
		return ""
	}
	t, ok := set.Get(template)
	if !ok {
		return ""
	}
	var names []string
	for _, name := range slices.Sorted(maps.Keys(fields)) {
		f, declared := t.Fields[name]
		if !declared || (f.Type != "" && f.Type != "string") || name == IdentityField {
			continue
		}
		if strings.TrimSpace(fields[name]) == "" {
			continue
		}
		names = append(names, name)
	}
	switch len(names) {
	case 0:
		return ""
	case 1:
		return strings.TrimSpace(fields[names[0]])
	}
	lines := make([]string, len(names))
	for i, name := range names {
		lines[i] = name + ": " + strings.TrimSpace(fields[name])
	}
	return strings.Join(lines, "\n")
}

// saidText is one claim's block in a commit body: its template, its subject and its text.
type saidText struct {
	Template, Subject, Text string
}

// A claim's text is someone else's words, and a commit message is read by people (git log prints the body
// raw) and by programs (git interpret-trailers, a host's co-author attribution read the last paragraph). So
// every line of it goes into the body escaped and indented (kton-review F1, F2 on #671):
//
//   - termsafe.Graphic writes every control, format and bidi character as an escape, so a value cannot
//     recolour, retitle or rewrite the terminal of whoever reads the log;
//   - two spaces before every line, so no line of a claim's text is a trailer ("Co-authored-by: …",
//     "Signed-off-by: …"): git reads an indented line only as the continuation of a trailer before it, and
//     every line before the text is the cockpit's own and none is a trailer (each block's head has a space
//     before its colon).
//
// The subject line's parts (a template name, a subject, a command) are escaped too, so none starts a line.

// textLines is text as body lines: each line escaped and indented, a blank line left blank.
func textLines(text string) string {
	lines := strings.Split(text, "\n")
	for i, l := range lines {
		if strings.TrimSpace(l) == "" {
			lines[i] = ""
			continue
		}
		lines[i] = "  " + termsafe.Graphic(l)
	}
	return strings.Join(lines, "\n")
}

// withBody is subject, then a blank line and body when there is one.
func withBody(subject, body string) string {
	if body == "" {
		return subject
	}
	return subject + "\n\n" + body
}

// blocks joins the claims' blocks, a blank line between them; a claim without text has none. head writes a
// block's first line, which MUST NOT read as a trailer.
func blocks(said []saidText, head func(saidText) string) string {
	var out []string
	for _, s := range said {
		if s.Text != "" {
			out = append(out, head(s)+"\n"+textLines(s.Text))
		}
	}
	return strings.Join(out, "\n\n")
}

// ClaimMessage is the commit message of one claim: "claim: <template> on <subject>", and the claim's text as the
// body, escaped and indented (SPEC §12.1). fields are the fields as the caller gave them. A module that commits a
// claim of its own (a ray's provenance claim) writes its message with it.
func ClaimMessage(r *binaries.Runner, template, subject string, fields map[string]string) string {
	body := ""
	if text := claimText(r, template, fields); text != "" {
		body = textLines(text)
	}
	return withBody("claim: "+termsafe.Graphic(template)+" on "+termsafe.Graphic(subject), body)
}

// batchMessage is the commit message of a batch: "claims: N said in one batch", and one block per claim with
// text, "<template> on <subject>:" over the text.
func batchMessage(n int, said []saidText) string {
	return withBody(
		fmt.Sprintf("claims: %d said in one batch", n),
		blocks(said, func(s saidText) string {
			return termsafe.Graphic(s.Template) + " on " + termsafe.Graphic(s.Subject) + ":"
		}))
}

// subjectRunes bounds the words a step's commits are headed with: git's and the hosts' one-line views cut there.
const subjectRunes = 72

// stepMessage is the message of both commits of a published step (MH 15.12., SPEC §7.4): prefix ("files" for its
// files, "kton" for its record and the claims about it), then the step's words, the same message in both.
//
// The subject is the heading the caller gave (PublishRequest.Heading), else the first of the publish's claims with
// text, else the command: its first line, escaped and cut at 72 characters. The cockpit names no template
// (PRINCIPLES 4): which words head the step is the caller's to say, by the heading or by the claims' order.
//
// The body is the claims with text, each a block, "<template> of this step:" over its text, escaped and indented.
// Without a heading the first claim heads the step and is not a block; its whole text is in the body, before the
// blocks, when the subject was cut or it has more than one line.
func stepMessage(prefix, heading, cmd string, words []saidText) string {
	var said []saidText
	for _, w := range words {
		if w.Text != "" {
			said = append(said, w)
		}
	}
	var body []string
	headText := heading
	if strings.TrimSpace(heading) == "" {
		if len(said) == 0 {
			return prefix + ": " + subjectLine(cmd)
		}
		headText, said = said[0].Text, said[1:]
		first, _, more := strings.Cut(headText, "\n")
		if cut := len([]rune(strings.TrimSpace(termsafe.Graphic(first)))) > subjectRunes; cut || more {
			body = append(body, textLines(headText))
		}
	}
	if b := blocks(said, func(s saidText) string { return termsafe.Graphic(s.Template) + " of this step:" }); b != "" {
		body = append(body, b)
	}
	return withBody(prefix+": "+subjectLine(headText), strings.Join(body, "\n\n"))
}

// subjectLine is text's first line that is not blank, escaped, trimmed and cut at subjectRunes characters ("…"
// where cut).
func subjectLine(text string) string {
	var first string
	for _, l := range strings.Split(text, "\n") {
		if strings.TrimSpace(l) != "" {
			first = l
			break
		}
	}
	line := []rune(strings.TrimSpace(termsafe.Graphic(first)))
	if len(line) > subjectRunes {
		line = append([]rune(strings.TrimSpace(string(line[:subjectRunes-1]))), '…')
	}
	return string(line)
}
