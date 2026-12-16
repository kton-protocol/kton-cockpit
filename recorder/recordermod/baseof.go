package recordermod

import "path/filepath"

// BaseOf answers, for the files a call read, which step a base-on brought them from: the foton the base-on
// asked for, when at least one of these inputs is a line base-on wrote and is still unchanged here (its bytes
// are the line's hash). Inputs are paths relative to root, or absolute paths under it; inputs no base-on
// brought are ignored. When the inputs came from two different base-ons, ok is false: the call is based on
// neither by this rule. A backend parents its step on that foton's step for any call (cockpit-improve: after
// the version rule and before NONMEM's own based-on).
func BaseOf(root string, inputs []string) (foton string, ok bool) {
	es, err := readManifest(root)
	if err != nil {
		return "", false
	}
	byPath := map[string]entry{}
	for _, e := range es {
		if e.Base != "" {
			byPath[filepath.ToSlash(e.Path)] = e
		}
	}
	found := map[string]bool{}
	for _, in := range inputs {
		rel := in
		if filepath.IsAbs(in) {
			r, err := filepath.Rel(root, in)
			if err != nil {
				continue
			}
			rel = r
		}
		e, has := byPath[filepath.ToSlash(filepath.Clean(rel))]
		if !has {
			continue
		}
		if h, err := fileHash(filepath.Join(root, e.Path)); err != nil || !sameHash(h, e.Hash) {
			continue
		}
		found[e.Base] = true
	}
	if len(found) != 1 {
		return "", false
	}
	for b := range found {
		return b, true
	}
	return "", false
}
