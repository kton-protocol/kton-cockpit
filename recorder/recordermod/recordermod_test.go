package recordermod

import (
	"encoding/json"

	"github.com/kton-protocol/kton-cockpit/cockpit"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestManifestKeepsOneLinePerPathSorted(t *testing.T) {
	root := t.TempDir()
	es := []entry{
		{Path: "models/run2.lst", Step: "sha256:aa", Version: "sha256:aa", Hash: "sha256:01", When: "2026-12-09T00:00:00Z", Call: "nmfe75 models/run2.mod models/run2.lst", By: []string{"sha256:aa"}},
		{Path: "data/derived/pk_obs.csv", Step: "ST-2", Version: "sha256:bb", Hash: "sha256:02", When: "2026-12-09T00:00:00Z", Tree: "pk-eda", Call: "sh R/03_eda.R", By: []string{"sha256:aa"}},
	}
	if err := writeManifest(root, es); err != nil {
		t.Fatal(err)
	}
	// A later check-out of the same path replaces its line.
	newer := entry{Path: "models/run2.lst", Step: "sha256:cc", Version: "sha256:cc", Hash: "sha256:03", When: "2026-12-10T00:00:00Z", Call: "nmfe75 models/run2.mod models/run2.lst", By: []string{"sha256:cc"}}
	if err := writeManifest(root, append(es, newer)); err != nil {
		t.Fatal(err)
	}
	got, err := readManifest(root)
	if err != nil {
		t.Fatal(err)
	}
	want := []entry{es[1], newer}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("manifest:\n got %+v\nwant %+v", got, want)
	}
	raw, _ := os.ReadFile(manifestPath(root))
	for _, k := range []string{`"path"`, `"step"`, `"version"`, `"hash"`, `"when"`, `"tree"`, `"call"`} {
		if !strings.Contains(string(raw), k) {
			t.Errorf("a manifest line lacks %s:\n%s", k, raw)
		}
	}
	if left, _ := filepath.Glob(filepath.Join(root, ".kton", "local", ".checkouts.*")); len(left) > 0 {
		t.Errorf("temporary files left: %v", left)
	}
}

// A line written before 10.12. held the command in step, the latest check-out in call and every check-out
// in calls; it is read as today's line.
func TestAnOldManifestLineIsReadAsToday(t *testing.T) {
	root := t.TempDir()
	os.MkdirAll(filepath.Join(root, ".kton", "local"), 0o755)
	old := `{"path":"models/run2.lst","step":"nmfe75 models/run2.mod models/run2.lst","version":"sha256:aa","hash":"sha256:01","when":"2026-12-09T00:00:00Z","tree":"","call":"sha256:cc","calls":["sha256:aa"]}` + "\n"
	if err := os.WriteFile(manifestPath(root), []byte(old), 0o644); err != nil {
		t.Fatal(err)
	}
	got, err := readManifest(root)
	if err != nil {
		t.Fatal(err)
	}
	want := []entry{{Path: "models/run2.lst", Step: "sha256:aa", Version: "sha256:aa", Hash: "sha256:01", When: "2026-12-09T00:00:00Z",
		Call: "nmfe75 models/run2.mod models/run2.lst", By: []string{"sha256:aa", "sha256:cc"}}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("upgraded:\n got %+v\nwant %+v", got, want)
	}
	if err := writeManifest(root, got); err != nil {
		t.Fatal(err)
	}
	if again, _ := readManifest(root); !reflect.DeepEqual(again, want) {
		t.Fatalf("written and read again:\n got %+v\nwant %+v", again, want)
	}
}

func TestNoManifestIsAnEmptyList(t *testing.T) {
	got, err := readManifest(t.TempDir())
	if err != nil || len(got) != 0 {
		t.Fatalf("got %v, %v", got, err)
	}
}

func TestFlagsStandAnywhere(t *testing.T) {
	o, pos, err := parse("checkout", []string{"--keep", "R/03_eda.R", "sha256:aa", "--take", "x", "--keep", "y", "--inputs-only"})
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(pos, []string{"sha256:aa"}) || !reflect.DeepEqual(o.keep, []string{"R/03_eda.R", "y"}) ||
		!reflect.DeepEqual(o.take, []string{"x"}) || !o.inputsOnly {
		t.Fatalf("parsed %+v %v", o, pos)
	}
}

func TestSameHashIgnoresThePrefix(t *testing.T) {
	if !sameHash("sha256:ab", "ab") || sameHash("sha256:ab", "sha256:ac") {
		t.Fatal("sameHash")
	}
}

func TestUnreadSourcesAreCollectedOncePerName(t *testing.T) {
	unread.by = nil
	noteUnread(nil)
	noteUnread(&cockpit.AskResult{})
	if got := notRead(); len(got) != 0 {
		t.Fatalf("whole answers noted %v", got)
	}
	r := &cockpit.AskResult{}
	if err := json.Unmarshal([]byte(`{"unreadSources":[{"name":"user-b","code":"source.unreadable","reason":"git fetch failed"},{"name":"user-a","code":"source.unreadable"}]}`), r); err != nil {
		t.Fatal(err)
	}
	noteUnread(r)
	noteUnread(r)
	got := notRead()
	if len(got) != 2 || got[0].Name != "user-a" || got[1].Name != "user-b" || got[1].Reason != "git fetch failed" {
		t.Fatalf("notRead: %+v", got)
	}
	if l := notReadLine(got[1]); !strings.Contains(l, "not read") || !strings.Contains(l, "user-b") || !strings.Contains(l, "git fetch failed") {
		t.Errorf("line: %q", l)
	}
	unread.by = nil
}
