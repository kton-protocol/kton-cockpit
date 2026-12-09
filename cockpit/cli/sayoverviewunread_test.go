package cli

import (
	"context"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/kton-protocol/kton-cockpit/cockpit"
	"github.com/kton-protocol/kton-cockpit/cockpit/source"
	"github.com/kton-protocol/kton-cockpit/cockpit/testrepo"
	"github.com/kton-protocol/kton-cockpit/internal/config"
)

// The say overview reads past a federation source it cannot read (SPEC §9.8): it still offers the values the
// own registry and the readable source hold, and says the unread source on stderr, once, as ask does.
func TestSayOverview_ReadsPastASourceItCannotReadAndSaysIt(t *testing.T) {
	r := testrepo.NewLocal(t)
	names := manyFieldTemplates(t, r, 1)
	theirs := testrepo.NewLocal(t)
	manyFieldTemplates(t, theirs, 1)
	subject := "sha256:" + strings.Repeat("cd", 32)
	if _, err := cockpit.New(cockpit.Start{Dir: theirs.Root}).SayBatch(context.Background(), cockpit.SayBatchRequest{Claims: []cockpit.SayRequest{
		{Subject: subject, Template: names[0], Fields: map[string]string{"f0": "theirs"}},
	}}); err != nil {
		t.Fatal(err)
	}
	pubs, _ := filepath.Glob(filepath.Join(theirs.Root, config.Dir, "keys", "self", "*.pub"))
	for _, p := range pubs {
		b, err := os.ReadFile(p)
		if err != nil {
			t.Fatal(err)
		}
		r.Write(t, filepath.Join(config.Dir, "keys", "self", "theirs-"+filepath.Base(p)), string(b))
	}
	if _, err := cockpit.New(cockpit.Start{Dir: r.Root}).SayBatch(context.Background(), cockpit.SayBatchRequest{Claims: []cockpit.SayRequest{
		{Subject: subject, Template: names[0], Fields: map[string]string{"f0": "ours"}},
	}}); err != nil {
		t.Fatal(err)
	}
	raw := r.Config(t).Raw
	for name, path := range map[string]string{"theirs": theirs.Root, "gone": filepath.Join(t.TempDir(), "gone")} {
		b, _ := json.Marshal(map[string]string{"name": name, "kind": "dir", "path": path})
		var spec source.Spec
		if err := json.Unmarshal(b, &spec); err != nil {
			t.Fatal(err)
		}
		raw.Federation.Sources = append(raw.Federation.Sources, spec)
	}
	r.WriteConfig(t, raw)
	r.Use(t)

	er, ew, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	got := make(chan string)
	go func() {
		b, _ := io.ReadAll(er)
		got <- string(b)
	}()
	orig := os.Stderr
	os.Stderr = ew
	out := overviewOut(t, r.Config(t))
	os.Stderr = orig
	ew.Close()
	errOut := <-got

	if !strings.Contains(out, "                 f0=<string>\n                   used so far: ours · theirs\n") {
		t.Errorf("the overview does not offer the values of the own registry and the readable source:\n%s", out)
	}
	if n := strings.Count(errOut, "source gone can't be read: "); n != 1 {
		t.Errorf("the unread source is said %d times on stderr, want once:\n%s", n, errOut)
	}
	if strings.Contains(errOut, "source theirs") {
		t.Errorf("the readable source is said unread:\n%s", errOut)
	}
}
