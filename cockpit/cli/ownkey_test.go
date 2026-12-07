package cli

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/kton-protocol/kton-cockpit/cockpit/testrepo"
)

// A checkout whose own keys no trust tier holds (userinterface W3: a clone that trusted only another
// lane's keys got 0 rows and no word why). ask answers and says why on stderr, with the warnings in
// its JSON; doctor names each key as a step the verbs need and exits 3, as SPEC §6.2 says.
func TestOwnKeyInNoTier_AskWarnsAndDoctorNamesIt(t *testing.T) {
	r := testrepo.New(t)
	const hash = "sha256:0000000000000000000000000000000000000000000000000000000000000000"

	stdout, stderr, code := r.CockpitSplit(t, "ask", "about", hash, "--json")
	if code != 0 || strings.Contains(stderr, "warning:") {
		t.Fatalf("own keys trusted: want exit 0 and no warning, got %d\n%s", code, stderr)
	}

	dir := r.Config(t).TierDir("self")
	for _, base := range []string{testrepo.SessionID, testrepo.SessionID + "-claims"} {
		must(t, os.Remove(filepath.Join(dir, base+".pub")))
	}
	pub, _, _ := ed25519.GenerateKey(rand.Reader)
	must(t, os.WriteFile(filepath.Join(dir, "stranger.pub"), []byte(hex.EncodeToString(pub)), 0o644))

	for _, args := range [][]string{{"ask", "about", hash, "--json"}, {"ask", "about", hash}} {
		stdout, stderr, code = r.CockpitSplit(t, args...)
		if code != 0 {
			t.Fatalf("%v: a warning does not refuse, got exit %d\n%s", args, code, stderr)
		}
		if strings.Count(stderr, "warning: this checkout's own ") != 2 {
			t.Errorf("%v: want one stderr line per own key no tier holds, got\n%s", args, stderr)
		}
	}
	var ans struct{ Warnings []string }
	stdout, _, _ = r.CockpitSplit(t, "ask", "about", hash, "--json")
	must(t, json.Unmarshal([]byte(stdout), &ans))
	if len(ans.Warnings) != 2 {
		t.Errorf("ask --json: want the warnings in the answer, got %q", ans.Warnings)
	}

	t.Chdir(r.Root)
	out, err := doctorOut(t, "--json")
	if !errors.Is(err, errNotReady) {
		t.Fatalf("doctor with its own keys in no tier: want errNotReady (exit 3), got %v", err)
	}
	var rep doctorReport
	must(t, json.Unmarshal([]byte(out), &rep))
	named := 0
	for _, s := range rep.Steps {
		if s.Must && strings.Contains(s.Text, "will not verify here: no trust tier holds the public half") {
			named++
		}
	}
	if named != 2 || rep.Ready || rep.Fields.Identity.Tier != "" {
		t.Errorf("doctor --json: want a must step per own key, not ready, identity.tier empty, got %+v", rep)
	}
}
