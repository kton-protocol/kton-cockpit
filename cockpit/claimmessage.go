package cockpit

import (
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/kton-protocol/kton-cockpit/internal/binaries"
)

// The commit that carries a claim says what it says (MH 15.12.): its subject line stays the one it always was
// ("claim: <template> on <subject>", "claims: N said in one batch", "foton: <cmd>"), and the body holds the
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

// withBody is subject, then a blank line and body when there is one.
func withBody(subject, body string) string {
	if body == "" {
		return subject
	}
	return subject + "\n\n" + body
}

// blocks joins the claims' blocks, a blank line between them; a claim without text has none. head writes a
// block's first line.
func blocks(said []saidText, head func(saidText) string) string {
	var out []string
	for _, s := range said {
		if s.Text != "" {
			out = append(out, head(s)+"\n"+s.Text)
		}
	}
	return strings.Join(out, "\n\n")
}

// ClaimMessage is the commit message of one claim: "claim: <template> on <subject>", and the claim's text as the
// body (SPEC §12.1). fields are the fields as the caller gave them. A module that commits a claim of its own
// (a ray's provenance claim) writes its message with it.
func ClaimMessage(r *binaries.Runner, template, subject string, fields map[string]string) string {
	return withBody("claim: "+template+" on "+subject, claimText(r, template, fields))
}

// batchMessage is the commit message of a batch: "claims: N said in one batch", and one block per claim with
// text, "<template> on <subject>:" over the text.
func batchMessage(n int, said []saidText) string {
	return withBody(
		fmt.Sprintf("claims: %d said in one batch", n),
		blocks(said, func(s saidText) string { return s.Template + " on " + s.Subject + ":" }))
}

// fotonMessage is the commit message of a step's foton and the claims about it: "foton: <cmd>", and one block
// per claim with text, "<template>:" over the text (the subject is the foton).
func fotonMessage(cmd string, said []saidText) string {
	return withBody("foton: "+cmd, blocks(said, func(s saidText) string { return s.Template + ":" }))
}
