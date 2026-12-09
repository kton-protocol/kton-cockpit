// Package gitrange reads the two `range:` forms (ADR-029 item 3, ADR-030 item 1): a listen rule's value
// `range:FROM..TO`, which names two fields of the triggering claim, and a range `<since>..<C>` of two full
// commit hashes, which a workflow hole is bound to as `range:<since>..<C>` and an action receives as
// `<since>..<C>`. It parses only; whether the commits exist and how they relate is the backend's to say.
package gitrange

import (
	"fmt"
	"strings"
)

// Prefix starts both forms.
const Prefix = "range:"

// Sep joins the two sides.
const Sep = ".."

// Remote and Head are the two names of the checkout form (ADR-030, amended on qualification f4adf43f): the
// checkout branch's remote-tracking head as last fetched, and the checkout's HEAD. They are not fields: a name
// starting with "@" is never a field name of a range.
const (
	Remote = "@remote"
	Head   = "@head"
)

// Checkout is the one checkout form, `range:@remote..@head`: since is the remote-tracking head of the
// checkout's branch as last fetched, C the checkout's HEAD, both resolved to full hashes by the backend when
// the form is read (a listen rule's match, a run's start), then bound as `range:<since>..<C>`.
const Checkout = Prefix + Remote + Sep + Head

// IsCheckout says whether value is the checkout form `range:@remote..@head`, exactly.
func IsCheckout(value string) bool { return value == Checkout }

// Fields reads a listen rule's value `range:FROM..TO`: it parses at the first "..", and FROM and TO must be
// non-empty field names that contain no "..". ok is false for any other value, `range:..x`, `range:a..` and
// `range:a..b..c` among them. A name starting with "@" is no field: the one value with such names is the
// checkout form (Checkout), for which ok is true with from Remote and to Head; any other (`range:@remote..x`,
// `range:a..@head`, `range:@x..@head`) is not ok.
func Fields(value string) (from, to string, ok bool) {
	rest, isRange := strings.CutPrefix(value, Prefix)
	if !isRange {
		return "", "", false
	}
	from, to, found := strings.Cut(rest, Sep)
	if !found || from == "" || to == "" || strings.Contains(to, Sep) {
		return "", "", false
	}
	if (strings.HasPrefix(from, "@") || strings.HasPrefix(to, "@")) && !IsCheckout(value) {
		return "", "", false
	}
	return from, to, true
}

// Join is the range two field values name, `<from>..<to>`, as a rule's action receives it.
func Join(from, to string) string { return from + Sep + to }

// Binding reads a hole's binding: isRange says whether it is the range form at all (starts with `range:`);
// when it is, err says why it is not a range of two full commit hashes.
func Binding(value string) (since, commit string, isRange bool, err error) {
	rest, isRange := strings.CutPrefix(value, Prefix)
	if !isRange {
		return "", "", false, nil
	}
	since, commit, err = Hashes(rest)
	return since, commit, true, err
}

// Hashes reads `<since>..<C>`: both full commit hashes (40 hex digits for SHA-1, 64 for SHA-256) of one
// length, returned in lower case. A ref name or a short hash is refused: it would name something that moves.
func Hashes(s string) (since, commit string, err error) {
	since, commit, found := strings.Cut(s, Sep)
	switch {
	case !found:
		return "", "", fmt.Errorf("%q is not <since>..<commit>", s)
	case !FullHash(since):
		return "", "", fmt.Errorf("since %q is not a full commit hash (40 or 64 hex digits); a ref or a short hash names something that moves", since)
	case !FullHash(commit):
		return "", "", fmt.Errorf("commit %q is not a full commit hash (40 or 64 hex digits); a ref or a short hash names something that moves", commit)
	case len(since) != len(commit):
		return "", "", fmt.Errorf("%q and %q are hashes of two object formats", since, commit)
	}
	return strings.ToLower(since), strings.ToLower(commit), nil
}

// FullHash says whether s is a full object name: 40 or 64 hex digits.
func FullHash(s string) bool {
	if len(s) != 40 && len(s) != 64 {
		return false
	}
	for _, c := range s {
		if !(c >= '0' && c <= '9' || c >= 'a' && c <= 'f' || c >= 'A' && c <= 'F') {
			return false
		}
	}
	return true
}
