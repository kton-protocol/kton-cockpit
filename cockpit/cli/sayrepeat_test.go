package cli

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/kton-protocol/kton-cockpit/cockpit/testrepo"
)

// Without --unless-said the shell signs a claim said again and says nothing of repeats; with it, a repeat
// is not signed and stderr says so in one line with the count, for one say and for a batch (SPEC §8.10).
func TestShellSay_UnlessSaidSkipsARepeatAndSaysSoInOneLine(t *testing.T) {
	r := testrepo.New(t)
	r.Use(t)
	say := func(args ...string) (map[string]any, string) {
		t.Helper()
		stdout, stderr, code := r.CockpitSplit(t, append([]string{"say", "working-on", "sha256:" + strings.Repeat("a", 64), "step=cleaning", "by-session=s", "--json"}, args...)...)
		var out map[string]any
		if code != 0 || json.Unmarshal([]byte(stdout), &out) != nil {
			t.Fatalf("say %v (exit %d): %s\n%s", args, code, stdout, stderr)
		}
		return out, stderr
	}
	first, stderr := say()
	if strings.Contains(stderr, "repeated") {
		t.Fatalf("a first claim is no repeat: %s", stderr)
	}
	for signed := time.Now().Unix(); time.Now().Unix() <= signed; {
		time.Sleep(50 * time.Millisecond)
	}
	again, stderr := say()
	if _, has := again["repeatOf"]; has || again["claimId"] == first["claimId"] || strings.Contains(stderr, "repeated") {
		t.Fatalf("without --unless-said: want signed anew, no repeat looked for, got %v\n%s", again, stderr)
	}
	skipped, stderr := say("--unless-said")
	if skipped["skipped"] != true || skipped["claimId"] != again["claimId"] || !strings.Contains(stderr, "repeated: 1 claim(s)") || !strings.Contains(stderr, "not said again") {
		t.Fatalf("--unless-said: want skipped as %v, got %v\n%s", again["claimId"], skipped, stderr)
	}

	file := filepath.Join(t.TempDir(), "claims.jsonl")
	line := `{"template": "working-on", "subject": "sha256:` + strings.Repeat("a", 64) + `", "fields": {"step": "cleaning", "by-session": "s"}}`
	os.WriteFile(file, []byte(line+"\n"+line+"\n"), 0o644)
	stdout, stderr, code := r.CockpitSplit(t, "say", "--batch", file, "--unless-said")
	var out struct {
		Repeated, Skipped int
	}
	if code != 0 || json.Unmarshal([]byte(stdout), &out) != nil || out.Repeated != 2 || out.Skipped != 2 || !strings.Contains(stderr, "repeated: 2 claim(s)") {
		t.Fatalf("say --batch --unless-said (exit %d): %s\n%s", code, stdout, stderr)
	}
}
