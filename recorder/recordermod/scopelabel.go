package recordermod

import "strings"

// scopeShown is how the story names the scope a claim was said in, from the label ask gives it (the scope's
// verified seed, kton-cockpit #646): "branch <b>" for a branch scope (every key's branch/<b> is one branch,
// ADR-031), "scope <label>" for another, the short id when ask could not label it.
func scopeShown(label, id string) string {
	switch {
	case strings.HasPrefix(label, "branch/"):
		return "branch " + strings.TrimPrefix(label, "branch/")
	case label != "":
		return "scope " + label
	}
	return "scope " + short(id)
}
