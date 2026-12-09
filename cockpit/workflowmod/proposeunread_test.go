package workflowmod

import (
	"context"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/kton-protocol/kton-cockpit/cockpit/source"
)

// captured runs fn with stdout and stderr going to pipes and returns what each received.
func captured(t *testing.T, fn func() error) (stdout, stderr string, err error) {
	t.Helper()
	or, ow, _ := os.Pipe()
	er, ew, _ := os.Pipe()
	wasOut, wasErr := os.Stdout, os.Stderr
	os.Stdout, os.Stderr = ow, ew
	read := func(f *os.File, to *string, done chan<- struct{}) {
		b, _ := io.ReadAll(f)
		*to = string(b)
		done <- struct{}{}
	}
	done := make(chan struct{}, 2)
	go read(or, &stdout, done)
	go read(er, &stderr, done)
	err = fn()
	os.Stdout, os.Stderr = wasOut, wasErr
	ow.Close()
	ew.Close()
	<-done
	<-done
	return stdout, stderr, err
}

// workflow propose's text form says a source the ray was read past, as ask's shell form does (SPEC §9.8): the
// proposal lists the runs behind the results, and without the line a lineage missing a source's runs would
// read as whole.
func TestWorkflowPropose_TheTextFormNamesASourceItCouldNotRead(t *testing.T) {
	r, c, ends := rayRepo(t)
	raw := r.Config(t).Raw
	b, _ := json.Marshal(map[string]string{"name": "gone", "kind": "dir", "path": filepath.Join(t.TempDir(), "gone")})
	var spec source.Spec
	if err := json.Unmarshal(b, &spec); err != nil {
		t.Fatal(err)
	}
	raw.Federation.Sources = []source.Spec{spec}
	r.WriteConfig(t, raw)

	out, errOut, err := captured(t, func() error { return workflowPropose(context.Background(), c, ends) })
	if err != nil {
		t.Fatalf("propose past a source it cannot read: %v\n%s", err, errOut)
	}
	if !strings.Contains(out, "2 run(s) behind") {
		t.Fatalf("propose did not answer from the own registry:\n%s", out)
	}
	if strings.Count(errOut, "source gone can't be read: ") != 1 {
		t.Fatalf("the text form does not name the source it could not read, once, on stderr:\n%s", errOut)
	}
}
