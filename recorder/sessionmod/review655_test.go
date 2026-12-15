package sessionmod

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// kton-review #655: a home whose env sets HOME runs claude under that HOME, so claude keeps its transcripts
// there; the host must look for them there too (Transcript, Conversations, Trusted).
func TestReview655_AHomesHOMEIsWhereTheAdapterLooks(t *testing.T) {
	home := t.TempDir()
	if err := os.WriteFile(filepath.Join(home, "config.json"), []byte(`{"sessions":{},"env":{"HOME":"/lane/home"}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	h, err := Open(home, ClaudeAdapter{})
	if err != nil {
		t.Fatal(err)
	}
	got := h.Adapter.Transcript(Session{Dir: "/work/a", ID: "c0ffee"})
	if !strings.HasPrefix(got, "/lane/home/.claude/") {
		t.Errorf("transcript looked for at %s, but claude runs with HOME=/lane/home", got)
	}
}
