package recordermod

import (
	"encoding/json"
	"sort"
	"strings"
	"time"

	"github.com/kton-protocol/kton-cockpit/cockpit"
)

// The predicates of the reproductions signed about a step (git): the core's reproduces template, and steps@1's
// differs, which say signs from its own comparison when a reproduction's outputs do not match (ADR-037 section 4).
const (
	reproducesIRI = "https://kton.dev/v/reproduces"
	differsIRI    = "https://kton.dev/v/pmx/differs"
)

// signedReproductions are the reproductions claimed about a step, oldest first: a reproduces claim is "same" (at
// its level), a differs claim "differs" with the paths it names; each with who signed it (the key's trust file
// name) and when, the reproducing record and the claim (T37: the story shows a rerun that differs).
func signedReproductions(res *cockpit.AskResult) []Reproduction {
	if res == nil {
		return nil
	}
	signedBy := map[string]string{}
	for _, r := range res.Records {
		if r.Verified {
			signedBy[r.ID] = r.Key
		}
	}
	var out []Reproduction
	for _, cl := range res.Claims {
		if cl.Predicate != reproducesIRI && cl.Predicate != differsIRI {
			continue
		}
		m, _ := cl.Object.(map[string]any)
		r := Reproduction{By: keyFileName(signedBy[cl.ID]), Record: clean(fieldRef(m["reproducedBy"])), Claim: cl.ID, Result: "same"}
		if t, err := time.Parse(time.RFC3339, cl.When); err == nil {
			r.When = t
		}
		if cl.Predicate == differsIRI {
			r.Result = "differs"
			for _, d := range differsPaths(m["differs"]) {
				r.Differs = append(r.Differs, clean(d))
			}
		} else if l := fieldRef(m["level"]); l != "" {
			r.Level = clean(l)
		}
		out = append(out, r)
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].When.Before(out[j].When) })
	return out
}

// fieldRef is a claim field's text: a string, or the id or value of an object.
func fieldRef(v any) string {
	switch x := v.(type) {
	case string:
		return x
	case map[string]any:
		for _, k := range []string{"@id", "id", "@value", "value"} {
			if s, ok := x[k].(string); ok {
				return s
			}
		}
	}
	return ""
}

// differsPaths are the paths a differs claim names: its differs field is a JSON array as a string (as say fills
// it), or an array.
func differsPaths(v any) []string {
	var out []string
	switch x := v.(type) {
	case []any:
		for _, e := range x {
			if s := fieldRef(e); s != "" {
				out = append(out, s)
			}
		}
	default:
		s := fieldRef(v)
		if s == "" {
			return nil
		}
		if err := json.Unmarshal([]byte(s), &out); err != nil {
			out = []string{strings.TrimSpace(s)}
		}
	}
	return out
}
