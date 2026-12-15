package recordermod

import (
	"bufio"
	"encoding/base64"
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

var scopeHex = regexp.MustCompile(`^[0-9a-f]{64}$`)

// scopeShown is how the story names the scope a claim was said in: "branch <b>" for a branch scope (every
// key's branch/<b> is one branch, ADR-031), the scope's own label otherwise, its short id when its seed is not
// in this checkout. The label is the scope's seed, the first record of its file under .kton/nekton.
func scopeShown(root, id string) string {
	l := scopeLabel(root, id)
	switch {
	case strings.HasPrefix(l, "branch/"):
		return "branch " + strings.TrimPrefix(l, "branch/")
	case l != "":
		return "scope " + l
	}
	return "scope " + short(id)
}

func scopeLabel(root, id string) string {
	hex := strings.TrimPrefix(id, "sha256:")
	if !scopeHex.MatchString(hex) {
		return ""
	}
	f, err := os.Open(filepath.Join(root, ".kton", "nekton", "objects", "scope", hex+".nekton.jsonl"))
	if err != nil {
		return ""
	}
	defer f.Close()
	r := bufio.NewReaderSize(f, 1<<16)
	line, err := r.ReadBytes('\n')
	if err != nil && len(line) == 0 {
		return ""
	}
	var rec struct {
		ClaimID  string `json:"claimId"`
		Envelope struct {
			Payload string `json:"payload"`
		} `json:"envelope"`
	}
	if json.Unmarshal(line, &rec) != nil || rec.ClaimID != id {
		return ""
	}
	b, err := base64.StdEncoding.DecodeString(rec.Envelope.Payload)
	if err != nil {
		return ""
	}
	var st struct {
		Predicate struct {
			Genesis bool   `json:"genesis"`
			Scope   string `json:"scope"`
		} `json:"predicate"`
	}
	if json.Unmarshal(b, &st) != nil || !st.Predicate.Genesis {
		return ""
	}
	return st.Predicate.Scope
}
