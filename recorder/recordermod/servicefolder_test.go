package recordermod

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/kton-protocol/kton-cockpit/cockpit/testrepo"
	"github.com/kton-protocol/kton-cockpit/recorder/watch"
)

// serviceWith is a ktonwatch that answers, with that answer to /api/watched ("" for none: a version without it).
func serviceWith(t *testing.T, watched string) string {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/api/config":
			w.Write([]byte(`{"web":true}`))
		case r.URL.Path == "/api/watched" && watched != "":
			w.Write([]byte(watched))
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	return srv.URL
}

// A running ktonwatch that read its list before the folder was added answers as well as a good one, and deletes what
// is recorded there.
func TestAServiceWithoutTheFolderIsNotSaidToWork(t *testing.T) {
	here := watch.OpenWatched(t.TempDir(), "")
	if s := serviceMisses(here, serviceFolders, serviceWith(t, `{"set":true,"folders":[]}`), "/p/a"); s != "" {
		t.Errorf("without a list everything is recorded, yet: %s", s)
	}
	for _, f := range []string{"/p/a", "/p/ab"} {
		if err := here.SetFolder(f, true); err != nil {
			t.Fatal(err)
		}
	}
	for _, c := range []struct {
		name, watched, folder string
		misses                bool
	}{
		{"has it", `{"set":true,"folders":["/p/x","/p/a"]}`, "/p/a", false},
		{"has the folder above", `{"set":true,"folders":["/p"]}`, "/p/a", false},
		{"read its list before", `{"set":true,"folders":["/p/x"]}`, "/p/a", true},
		{"has one whose name begins the same", `{"set":true,"folders":["/p/a"]}`, "/p/ab", true},
		{"lacks one that is not recorded here either", `{"set":true,"folders":[]}`, "/p/other", false},
		{"has a longer name only", `{"set":true,"folders":["/p/ab","/p/a/sub"]}`, "/p/a", true},
		{"has an empty list", `{"set":true,"folders":[]}`, "/p/a", true},
		{"records everything", `{"set":false,"folders":[]}`, "/p/a", false},
		{"does not know the question", "", "/p/a", false},
		{"is another program", `[]`, "/p/a", false},
		{"is another program with an object", `{"ok":true}`, "/p/a", false},
		{"outside a project", `{"set":true,"folders":[]}`, "", false},
	} {
		if s := serviceMisses(here, serviceFolders, serviceWith(t, c.watched), c.folder); (s != "") != c.misses {
			t.Errorf("a service that %s: %q", c.name, s)
		}
	}
	if s := serviceMisses(here, serviceFolders, "http://127.0.0.1:1", "/p/a"); s != "" {
		t.Errorf("no service: %s", s)
	}
}

// Doctor's row and record on both say it, with what to do.
func TestDoctorAndRecordOnNameAServiceWithoutTheFolder(t *testing.T) {
	e := fakeMachine(t, "linux", nil, nil)
	e.dir = filepath.Join(e.home, "proj", "sub")
	put(t, filepath.Join(e.home, "proj", ".kton", "cockpit.config.json"), "{}")
	e.watchUp = func(string) bool { return true }
	var asked string
	e.watches = func(_, project string) string { asked = project; return "it does not have it" }
	if c := check(t, doctor(e), "install", "ktonwatch"); c.Verdict != "no" || c.Reason != "it does not have it" || c.Fix != serviceMissesFix || asked != filepath.Join(e.home, "proj") {
		t.Errorf("doctor %+v, asked about %s", c, asked)
	}
	e.watches = func(_, _ string) string { return "" }
	if c := check(t, doctor(e), "install", "ktonwatch"); c.Verdict != "works" {
		t.Errorf("doctor %+v", c)
	}

	self := theCockpit(t)
	r := testrepo.New(t)
	r.Use(t)
	t.Chdir(r.Root)
	cockpitBinary = func() (string, error) { return self, nil }
	t.Cleanup(func() { cockpitBinary = os.Executable })
	on := func(watched string) recordOnAnswer {
		t.Helper()
		t.Setenv("KTON_WATCH", serviceWith(t, watched))
		var a recordOnAnswer
		out := capture(t, func() error { return cmdRecord(context.Background(), []string{"on", "--json"}) })
		if err := json.Unmarshal([]byte(out), &a); err != nil {
			t.Fatalf("%v: %s", err, out)
		}
		return a
	}
	const says = "does not have this folder in its list"
	if a := on(`{"set":true,"folders":["/elsewhere"]}`); !strings.Contains(a.Note, says) || !strings.Contains(a.Note, serviceMissesFix) {
		t.Errorf("record on: note %q", a.Note)
	}
	if a := on(`{"set":true,"folders":["` + filepath.ToSlash(r.Root) + `"]}`); strings.Contains(a.Note, says) {
		t.Errorf("record on, the folder there: note %q", a.Note)
	}
	if c := realDoctorEnv().watches(serviceWith(t, `{"set":true,"folders":[]}`), r.Root); !strings.Contains(c, says) {
		t.Errorf("doctor on this machine's list: %q", c)
	}
}
