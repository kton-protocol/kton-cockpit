package recordermod

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/kton-protocol/kton-cockpit/cockpit/toolcall"
	"github.com/kton-protocol/kton-cockpit/recorder/containerrepro"
	"github.com/kton-protocol/kton-cockpit/recorder/watch"
)

// The container replay of an unpublished recording runs `docker run …` per planned call. Here docker is a
// stand-in on PATH that logs its arguments and runs the call's argv in the host folder mounted at /work, so
// the replay is tested without docker, in CI too. The goldens in testdata/unpublished/ are what kton-repro
// (recorder/cmd/kton-repro, retired by ADR-033 section 10) wrote and ran on these same inputs: the result
// file and the docker command lines, with the temporary paths, the time stamp, the uid and the seconds
// taken out, and the image named on the command line (kton names no image of its own, ADR-024).

const fakeDocker = `#!/bin/sh
printf '%s\037' "$@" >> "$DOCKER_LOG"; printf '\n' >> "$DOCKER_LOG"
if [ "$1" = image ]; then
  case "$*" in *RepoTags*) echo "example/r-image:1" ;; *) echo "sha256:0000feedface" ;; esac
  exit 0
fi
shift
work=; wd=
while [ $# -gt 0 ]; do
  case "$1" in
    -v) case "$2" in *:/work) work=${2%:/work} ;; esac; shift 2 ;;
    -w) wd=$2; shift 2 ;;
    --entrypoint) shift 2; shift 4; break ;;
    *) shift ;;
  esac
done
cd "$work${wd#/work}" && exec "$@"
`

type unpubFixture struct {
	root, project, cas, out string
	plan                    watch.ReproPlan
	calls                   []watch.Call
	requests                []string
	watchURL                string
}

func sumOf(s string) string { h := sha256.Sum256([]byte(s)); return hex.EncodeToString(h[:]) }

// unpubScenario: the target res/out.txt is made by two sh calls from in.txt; recorded is what was
// recorded for it, twice is the second call's script.
func unpubScenario(t *testing.T, recorded, twice string) *unpubFixture {
	t.Helper()
	root := t.TempDir()
	f := &unpubFixture{root: root, project: filepath.Join(root, "proj"), cas: filepath.Join(root, "cas"), out: filepath.Join(root, "out")}
	bin := filepath.Join(root, "bin")
	os.MkdirAll(bin, 0o755)
	os.WriteFile(filepath.Join(bin, "docker"), []byte(fakeDocker), 0o755)
	os.WriteFile(filepath.Join(bin, "kton-call"), []byte("#!/bin/sh\nexit 0\n"), 0o755)
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("HOME", filepath.Join(root, "home"))
	t.Setenv("DOCKER_LOG", filepath.Join(root, "docker.log"))
	cas := &toolcall.CAS{Dir: f.cas}
	keep := func(s string) string {
		p := cas.Path(sumOf(s))
		os.MkdirAll(filepath.Dir(p), 0o755)
		os.WriteFile(p, []byte(s), 0o644)
		return "sha256:" + sumOf(s)
	}
	in, mid := keep("abc 1.0\n"), "sha256:"+sumOf("ABC 1.0\n")
	target := keep(recorded)
	up := []string{"sh", "-c", "tr a-z A-Z < in.txt > mid.txt"}
	tw := []string{"sh", "-c", twice}
	f.plan = watch.ReproPlan{Project: f.project, Target: watch.ReproFile{Rel: "res/out.txt", SHA256: target},
		Put: []watch.ReproFile{{Rel: "in.txt", SHA256: in}},
		Run: []watch.ReproRun{{Tool: "sh up", Argv: up, Task: "t1", Key: "k-up"},
			{Tool: "sh twice", Argv: tw, Task: "t2", Key: "k-twice", Target: true, Dirs: []string{"res"}}}}
	f.calls = []watch.Call{
		{Task: "t1", PID: 11, Tool: "sh up", Argv: up, Cwd: f.project, Key: "k-up",
			Reads: []watch.CallFile{{Path: filepath.Join(f.project, "in.txt"), SHA256: in}}, Writes: []watch.CallFile{{Path: filepath.Join(f.project, "mid.txt"), SHA256: mid}}},
		{Task: "t2", PID: 12, Tool: "sh twice", Argv: tw, Cwd: f.project, Key: "k-twice",
			Reads: []watch.CallFile{{Path: filepath.Join(f.project, "mid.txt"), SHA256: mid}}, Writes: []watch.CallFile{{Path: filepath.Join(f.project, "res/out.txt"), SHA256: target}}},
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.requests = append(f.requests, r.URL.Path+"?"+r.URL.RawQuery)
		switch r.URL.Path {
		case "/api/reproplan":
			json.NewEncoder(w).Encode(f.plan)
		case "/api/calls":
			json.NewEncoder(w).Encode(f.calls)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	f.watchURL = srv.URL
	return f
}

func (f *unpubFixture) args() []string {
	return []string{"-project", f.project, "-path", filepath.Join(f.project, "res/out.txt"), "-sha", f.plan.Target.SHA256,
		"-watch", f.watchURL, "-cas", f.cas, "-out", f.out, "-image-r", "example.invalid/r:1"}
}

var (
	stampRE   = regexp.MustCompile(`\d{8}-\d{6}-out\.txt`)
	secondsRE = regexp.MustCompile(`"seconds": [0-9.e+-]+`)
	uidRE     = regexp.MustCompile(`\x1f\d+:\d+\x1f`)
)

// normalized: the result file and the docker log without what differs from run to run.
func (f *unpubFixture) normalized(t *testing.T) (result, docker string) {
	t.Helper()
	m, _ := filepath.Glob(filepath.Join(f.out, "*", containerrepro.ResultFile))
	if len(m) != 1 {
		t.Fatalf("result files: %v", m)
	}
	b, _ := os.ReadFile(m[0])
	d, _ := os.ReadFile(filepath.Join(f.root, "docker.log"))
	clean := func(s string) string {
		s = strings.ReplaceAll(s, f.root, "<root>")
		s = stampRE.ReplaceAllString(s, "<stamp>-out.txt")
		s = secondsRE.ReplaceAllString(s, `"seconds": 0`)
		return uidRE.ReplaceAllString(s, "\x1f<uid>\x1f")
	}
	return clean(string(b)), strings.ReplaceAll(clean(string(d)), "\x1f", " | ")
}

var unpubCases = []struct {
	name, recorded, twice string
	same                  bool
}{
	{"same", "ABC 1.0\nABC 1.0\n", "cat mid.txt mid.txt > res/out.txt", true},
	{"differs", "ABC 1.0\nABC 1.0\n", "cat mid.txt mid.txt in.txt > res/out.txt", false},
	{"within", "ABC 1.0\nABC 1.0\n", "cat mid.txt > res/out.txt; sed 's/1.0/1.0000001/' mid.txt >> res/out.txt", true},
	{"not-produced", "ABC 1.0\nABC 1.0\n", "exit 4", false},
}

// The verb gives the same result file, and runs the same containers, as kton-repro did on the same input.
func TestReproduceUnpublished_SameAsKtonRepro(t *testing.T) {
	for _, c := range unpubCases {
		t.Run(c.name, func(t *testing.T) {
			f := unpubScenario(t, c.recorded, c.twice)
			var out bytes.Buffer
			err := cmdReproduceUnpublished(append([]string{"--unpublished"}, f.args()...), &out)
			if c.same != (err == nil) || (err != nil && !errors.Is(err, containerrepro.ErrNotSame)) {
				t.Fatalf("same %v, err %v\n%s", c.same, err, out.String())
			}
			result, docker := f.normalized(t)
			want, _ := os.ReadFile(filepath.Join("testdata", "unpublished", c.name+".json"))
			wantDocker, _ := os.ReadFile(filepath.Join("testdata", "unpublished", c.name+".docker"))
			if result != string(want) {
				t.Errorf("result file differs from kton-repro's:\n--- got\n%s\n--- kton-repro\n%s", result, want)
			}
			if docker != string(wantDocker) {
				t.Errorf("docker runs differ from kton-repro's:\n--- got\n%s\n--- kton-repro\n%s", docker, wantDocker)
			}
			// what the extension reads off the output: the folder, and the verdict line
			s := out.String()
			if !strings.Contains(s, "recorder reproduce: res/out.txt (sha256 ") || !strings.Contains(s, " in "+f.out+string(filepath.Separator)) {
				t.Errorf("no folder line:\n%s", s)
			}
			if !regexp.MustCompile(`(?m)^= res/out.txt: `).MatchString(s) {
				t.Errorf("no verdict line:\n%s", s)
			}
			if f.requests[0] != "/api/reproplan?path="+urlq(filepath.Join(f.project, "res/out.txt"))+"&project="+urlq(f.project)+"&sha="+urlq(f.plan.Target.SHA256) {
				t.Errorf("plan asked as %q", f.requests[0])
			}
		})
	}
}

func urlq(s string) string {
	return strings.NewReplacer("/", "%2F", ":", "%3A").Replace(s)
}

// reproduce --unpublished goes to the container replay; the published form keeps its foton argument, and
// --unpublished takes no foton.
func TestReproduceUnpublished_TheVerbDispatches(t *testing.T) {
	f := unpubScenario(t, "ABC 1.0\nABC 1.0\n", "cat mid.txt mid.txt > res/out.txt")
	capture(t, func() error {
		return cmdReproduce(context.Background(), append([]string{"--unpublished"}, f.args()...))
	})
	if m, _ := filepath.Glob(filepath.Join(f.out, "*", containerrepro.ResultFile)); len(m) != 1 {
		t.Fatalf("reproduce --unpublished wrote no result: %v", m)
	}
	if err := cmdReproduceUnpublished([]string{"--unpublished", "sha256:abc", "-project", "p", "-path", "f"}, &bytes.Buffer{}); err == nil || !strings.Contains(err.Error(), "usage") {
		t.Fatalf("a foton with --unpublished: %v", err)
	}
	if err := cmdReproduceUnpublished([]string{"--unpublished", "-path", "f"}, &bytes.Buffer{}); err == nil || !strings.Contains(err.Error(), "usage") {
		t.Fatalf("no project: %v", err)
	}
	if unpublishedAsked([]string{"sha256:abc", "--json"}) {
		t.Fatal("the published form taken for --unpublished")
	}
}

// A plan with lost inputs runs nothing and says what is missing.
func TestReproduceUnpublished_LostRunsNothing(t *testing.T) {
	f := unpubScenario(t, "ABC 1.0\nABC 1.0\n", "cat mid.txt mid.txt > res/out.txt")
	f.plan.Lost = []string{"in.txt"}
	err := cmdReproduceUnpublished(append([]string{"--unpublished"}, f.args()...), &bytes.Buffer{})
	if !errors.Is(err, containerrepro.ErrNotSame) || !strings.Contains(err.Error(), "missing: in.txt") {
		t.Fatalf("%v", err)
	}
	if _, err := os.Stat(filepath.Join(f.root, "docker.log")); err == nil {
		t.Fatal("docker ran for a plan with lost inputs")
	}
}

// dockerRuns: the images the docker runs used, in order.
func (f *unpubFixture) dockerRuns() []string {
	d, _ := os.ReadFile(filepath.Join(f.root, "docker.log"))
	var imgs []string
	for _, l := range strings.Split(string(d), "\n") {
		a := strings.Split(l, "\x1f")
		if a[0] != "run" {
			continue
		}
		for i := range a {
			if a[i] == "--entrypoint" && i+2 < len(a) {
				imgs = append(imgs, a[i+2])
			}
		}
	}
	return imgs
}

// withoutImageFlag: the fixture's arguments with no -image-r.
func (f *unpubFixture) withoutImageFlag() []string {
	a := f.args()
	return a[:len(a)-2]
}

// No image named, by flag or variable: no call runs, the result says which calls were not run, and the error
// names the flag and the variable. A NONMEM call asks for its own.
func TestReproduceUnpublished_NoImageRunsNothing(t *testing.T) {
	f := unpubScenario(t, "ABC 1.0\nABC 1.0\n", "cat mid.txt mid.txt > res/out.txt")
	t.Setenv(containerrepro.EnvImageR, "")
	t.Setenv(containerrepro.EnvImageNonmem, "")
	f.plan.Run[0].Argv = []string{"nmfe75", "run1.mod", "run1.lst"}
	var out bytes.Buffer
	err := cmdReproduceUnpublished(append([]string{"--unpublished"}, f.withoutImageFlag()...), &out)
	if !errors.Is(err, containerrepro.ErrNotSame) {
		t.Fatalf("err %v\n%s", err, out.String())
	}
	for _, say := range []string{"-image-r or KTON_REPRO_IMAGE_R", "-image-nonmem or KTON_REPRO_IMAGE_NONMEM"} {
		if !strings.Contains(err.Error(), say) || !strings.Contains(out.String(), say) {
			t.Errorf("%q not said:\nerr %v\n%s", say, err, out.String())
		}
	}
	if !regexp.MustCompile(`(?m)^= res/out.txt: not produced, no image named`).MatchString(out.String()) {
		t.Errorf("no verdict line:\n%s", out.String())
	}
	if _, err := os.Stat(filepath.Join(f.root, "docker.log")); err == nil {
		t.Fatal("docker ran without an image")
	}
	m, _ := filepath.Glob(filepath.Join(f.out, "*", containerrepro.ResultFile))
	if len(m) != 1 {
		t.Fatalf("result files: %v", m)
	}
	var rep containerrepro.Report
	b, _ := os.ReadFile(m[0])
	if err := json.Unmarshal(b, &rep); err != nil {
		t.Fatal(err)
	}
	if rep.Same || rep.Reproduced != "" || len(rep.Runs) != 2 || rep.Runs[0].Tool != "sh up" || rep.Runs[0].Exit != -1 || rep.Runs[0].Image != "" || !rep.Runs[1].Target {
		t.Errorf("result: %s", b)
	}
	// with only the R image named, the NONMEM call is still not run, and nothing else either
	f2 := unpubScenario(t, "ABC 1.0\nABC 1.0\n", "cat mid.txt mid.txt > res/out.txt")
	f2.plan.Run[0].Argv = []string{"nmfe75", "run1.mod", "run1.lst"}
	out.Reset()
	err = cmdReproduceUnpublished(append([]string{"--unpublished"}, f2.args()...), &out)
	if !errors.Is(err, containerrepro.ErrNotSame) || !strings.Contains(err.Error(), "-image-nonmem or KTON_REPRO_IMAGE_NONMEM") || strings.Contains(err.Error(), "KTON_REPRO_IMAGE_R") {
		t.Fatalf("err %v\n%s", err, out.String())
	}
	if runs := f2.dockerRuns(); len(runs) != 0 {
		t.Fatalf("ran %v without the NONMEM image", runs)
	}
}

// The variables name the images when no flag does; a flag wins over its variable. The first call is a NONMEM
// one (a stand-in nmfe75 on PATH does its work), so both images are chosen.
func TestReproduceUnpublished_ImageFromVariableFlagWins(t *testing.T) {
	nonmemFirst := func() *unpubFixture {
		f := unpubScenario(t, "ABC 1.0\nABC 1.0\n", "cat mid.txt mid.txt > res/out.txt")
		os.WriteFile(filepath.Join(f.root, "bin", "nmfe75"), []byte("#!/bin/sh\ntr a-z A-Z < in.txt > mid.txt\n"), 0o755)
		f.plan.Run[0].Argv = []string{"nmfe75", "run1.mod", "run1.lst"}
		return f
	}
	f := nonmemFirst()
	t.Setenv(containerrepro.EnvImageR, "example.invalid/r-from-env:2")
	t.Setenv(containerrepro.EnvImageNonmem, "example.invalid/nonmem-from-env:3")
	if err := cmdReproduceUnpublished(append([]string{"--unpublished"}, f.withoutImageFlag()...), &bytes.Buffer{}); err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(f.dockerRuns(), " "); got != "example.invalid/nonmem-from-env:3 example.invalid/r-from-env:2" {
		t.Fatalf("images from the variables: %s", got)
	}
	f2 := nonmemFirst()
	if err := cmdReproduceUnpublished(append([]string{"--unpublished", "-image-nonmem", "example.invalid/nonmem:1"}, f2.args()...), &bytes.Buffer{}); err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(f2.dockerRuns(), " "); got != "example.invalid/nonmem:1 example.invalid/r:1" {
		t.Fatalf("the flags did not win over the variables: %s", got)
	}
}
