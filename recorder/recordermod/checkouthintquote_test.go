package recordermod

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	"github.com/kton-protocol/kton-cockpit/cockpit/testrepo"
)

// A fetched branch's name is the colleague's text, and git allows $( ) ; | & ` in it: the command the refusal
// hands the person to paste quotes it, or pasting it would run the colleague's text.
func TestCheckoutQuotesTheBranchInTheCommandToPaste(t *testing.T) {
	r := testrepo.New(t)
	r.Use(t)
	t.Chdir(r.Root)
	r.Git(t, "add", "-A")
	r.Git(t, "-c", "user.name=user-a", "-c", "user.email=user-a@example.invalid", "commit", "-q", "--allow-empty", "-m", "the project")
	before := r.HeadSHA(t)
	r.Write(t, "out.txt", "out\n")
	id := author(t, r, nil, []string{"out.txt"}, "sh make.sh")
	r.Git(t, "add", "-A")
	r.Git(t, "-c", "user.name=user-a", "-c", "user.email=user-a@example.invalid", "commit", "-q", "-m", "published")
	origin := filepath.Join(t.TempDir(), "origin.git")
	r.Git(t, "init", "-q", "--bare", origin)
	r.Git(t, "remote", "add", "colleague", origin)
	r.Git(t, "push", "-q", "colleague", "HEAD:refs/heads/x$(touch${IFS}pwned)")
	r.Git(t, "fetch", "-q", "colleague")
	r.Git(t, "checkout", "-q", "-b", "user-b", before)
	err := cmdCheckout(context.Background(), []string{id})
	if err == nil {
		t.Fatal("checked out")
	}
	msg := err.Error()
	i := strings.Index(msg, "`cockpit federation add")
	if i < 0 {
		t.Fatalf("no hint: %v", msg)
	}
	cmd := msg[i:]
	if strings.Contains(cmd, " x$(touch${IFS}pwned)") || strings.Contains(cmd, "--branch x$(") {
		t.Errorf("the branch goes unquoted into the command to paste: %s", cmd)
	}
	if !strings.Contains(cmd, "'x$(touch${IFS}pwned)'") {
		t.Errorf("the branch is not single-quoted: %s", cmd)
	}
}
