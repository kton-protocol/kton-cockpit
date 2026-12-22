package sessionmod

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/kton-protocol/kton-cockpit/cockpit/module"
)

// Tests for the other machines (machines.go, SPEC §12.9 "Other machines"). No test runs a real ssh: the runners are
// replaced, and TestFakeSSHOnPath puts this test binary on PATH as ssh (TestMain below answers as one).

func TestMain(m *testing.M) {
	if b := filepath.Base(os.Args[0]); b == "ssh" || b == "ssh.exe" {
		os.Exit(fakeSSH(os.Args[1:]))
	}
	if filepath.Base(os.Args[0]) == "kton-test-agent" { // TestStartFindsTheProgramInLocalBin's program: it stays up
		time.Sleep(30 * time.Second)
		os.Exit(0)
	}
	startWatch = 300 * time.Millisecond // a start's watch (host.go lives); TestStartFailsWhenTheProgramEndsAtOnce ends at once
	os.Exit(m.Run())
}

// fakeSSH answers as ssh would for the hosts the tests name; it logs its argv to $FAKE_SSH_LOG.
func fakeSSH(args []string) int {
	if p := os.Getenv("FAKE_SSH_LOG"); p != "" {
		b, _ := json.Marshal(append([]string{"ssh"}, args...))
		f, err := os.OpenFile(p, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
		if err == nil {
			f.Write(append(b, '\n'))
			f.Close()
		}
	}
	host := ""
	for i := 0; i < len(args); i++ {
		if args[i] == "-o" {
			i++
			continue
		}
		if !strings.HasPrefix(args[i], "-") {
			host = args[i]
			break
		}
	}
	switch host {
	case "buildhost":
		if strings.Contains(strings.Join(args, " "), " session stop ") {
			fmt.Println("lane-a: stopped")
			code, _ := strconv.Atoi(os.Getenv("FAKE_SSH_EXIT"))
			return code
		}
		fmt.Println(`[{"name":"lane-a","dir":"/w/lane-a","running":true,"busy":false,"attached":1,"pending":0,"state":"attached","waiting":false,"wakes":"","status":"attached"}]`)
		return 0
	case "slowhost":
		time.Sleep(20 * time.Second)
		return 0
	default:
		fmt.Fprintf(os.Stderr, "ssh: connect to host %s port 22: Connection refused\n", host)
		return 255
	}
}

// machinesHost is a writable instance in a fresh home with the given machines; this machine is called "pc".
func machinesHost(t *testing.T, ms ...Machine) *Host {
	t.Helper()
	h, err := Open(t.TempDir(), ClaudeAdapter{})
	if err != nil {
		t.Fatal(err)
	}
	h.canWrite = func() bool { return true }
	h.Config.Machines = ms
	h.Config.Tree = &TreeConfig{Machine: "pc"}
	return h
}

// fakeOutput replaces sshOutput for one test with answer, which gets the host the argv names.
func fakeOutput(t *testing.T, answer func(ctx context.Context, host string) ([]byte, error)) *[][]string {
	t.Helper()
	var mu sync.Mutex
	var calls [][]string
	old := sshOutput
	sshOutput = func(ctx context.Context, argv []string) ([]byte, error) {
		mu.Lock()
		calls = append(calls, argv)
		mu.Unlock()
		return answer(ctx, argv[3])
	}
	t.Cleanup(func() { sshOutput = old })
	return &calls
}

// listOf is MachineList's answer as JSON reads it.
func listOf(t *testing.T, h *Host, local []State, timeout time.Duration) map[string]any {
	t.Helper()
	ml, err := h.MachineList(t.Context(), local, timeout)
	if err != nil {
		t.Fatal(err)
	}
	var b bytes.Buffer
	if err := encodeJSON(&b, ml); err != nil {
		t.Fatal(err)
	}
	var out map[string]any
	if err := json.Unmarshal(b.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	return out
}

func groupsOf(l map[string]any) []map[string]any {
	var out []map[string]any
	for _, g := range l["machines"].([]any) {
		out = append(out, g.(map[string]any))
	}
	return out
}

func namesOf(g map[string]any) []string {
	out := []string{}
	for _, r := range g["sessions"].([]any) {
		out = append(out, r.(map[string]any)["name"].(string))
	}
	return out
}

func remoteList(names ...string) []byte {
	var l []State
	for _, n := range names {
		l = append(l, State{Name: n, Dir: "/w/" + n, Running: true, State: "idle", Status: "idle"})
	}
	b, _ := json.Marshal(l)
	return b
}

func fixedClock(t *testing.T, at string) {
	t.Helper()
	old := clockUTC
	clockUTC = func() time.Time { tm, _ := time.Parse(time.RFC3339, at); return tm }
	t.Cleanup(func() { clockUTC = old })
}

// session machine add|remove|list: the machines in config.json, in the order added, a second add of a name
// changes it in place, bad entries refused, the other keys kept, the last one removed takes the key away.
func TestMachineConfigAddRemoveList(t *testing.T) {
	home := t.TempDir()
	if _, err := SetConfig(home, "look", "look: x"); err != nil {
		t.Fatal(err)
	}
	if _, err := SetConfig(home, "tree", `{"machine":"pc"}`); err != nil {
		t.Fatal(err)
	}
	run := func(args ...string) (string, error) {
		var b bytes.Buffer
		err := runMachine(&b, home, args)
		return b.String(), err
	}
	if out, err := run("add", "buildhost", "--ssh", "buildhost"); err != nil || out != "buildhost: added (ssh buildhost, cockpit session …)\n" {
		t.Fatalf("add: %q %v", out, err)
	}
	if _, err := run("add", "lab", "--ssh", "lab-alias", "--cockpit", "/opt/kton/cockpit", "--home", "/srv/kton session"); err != nil {
		t.Fatal(err)
	}
	if out, err := run("add", "--ssh=buildhost2", "buildhost"); err != nil || !strings.HasPrefix(out, "buildhost: changed") {
		t.Fatalf("re-add: %q %v", out, err)
	}
	out, err := run("list", "--json")
	if err != nil {
		t.Fatal(err)
	}
	var got []Machine
	if err := json.Unmarshal([]byte(out), &got); err != nil {
		t.Fatal(err)
	}
	want := []Machine{{Name: "buildhost", SSH: "buildhost2"}, {Name: "lab", SSH: "lab-alias", Cockpit: "/opt/kton/cockpit", Home: "/srv/kton session"}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("list: %+v", got)
	}
	if out, _ := run("list"); out != "buildhost: ssh buildhost2, cockpit session …, its own session home\nlab: ssh lab-alias, /opt/kton/cockpit session …, session home /srv/kton session\n" {
		t.Fatalf("list text: %q", out)
	}
	if v, ok, _ := GetConfig(home, "look"); !ok || string(v) != `"look: x"` {
		t.Fatalf("look not kept: %s", v)
	}
	if v, ok, _ := GetConfig(home, "machines"); !ok || !strings.Contains(string(v), `"ssh": "lab-alias"`) {
		t.Fatalf("session config machines: %s", v)
	}
	for _, bad := range [][]string{{"add", "local", "--ssh", "x"}, {"add", "pc", "--ssh", "x"}, {"add", "a b", "--ssh", "x"},
		{"add", "m", "--ssh", "-oProxyCommand=x"}, {"add", "m", "--ssh", "a b"}, {"add", "m"}, {"remove", "nope"},
		{"remove", "lab", "--ssh", "x"}, {"frob"}} {
		if _, err := run(bad...); err == nil {
			t.Errorf("%v: not refused", bad)
		}
	}
	if _, err := run("remove", "buildhost"); err != nil {
		t.Fatal(err)
	}
	if _, err := run("remove", "lab"); err != nil {
		t.Fatal(err)
	}
	if _, ok, _ := GetConfig(home, "machines"); ok {
		t.Fatal("machines still set after the last remove")
	}
	if out, _ := run("list", "--json"); out != "[]\n" {
		t.Fatalf("empty list: %q", out)
	}
}

// list --machines: this machine's group first (its tree name, local, its rows as --json gives them), then each
// machine's in config order whatever order they answer in, with dest, asOf, stale false and the rows as that
// machine gave them (dir is the folder there); the ssh command line exact; problems an empty list.
func TestListMachinesMergesInOrder(t *testing.T) {
	fixedClock(t, "2026-12-22T09:00:00Z")
	h := machinesHost(t, Machine{Name: "buildhost", SSH: "buildhost"},
		Machine{Name: "lab", SSH: "lab-alias", Cockpit: "/opt/kton/cockpit", Home: "/srv/kton session"})
	calls := fakeOutput(t, func(_ context.Context, host string) ([]byte, error) {
		if host == "buildhost" {
			time.Sleep(100 * time.Millisecond) // answers last, listed first
			return []byte(`[{"name":"lane-b","dir":"/w/lane-b","newer":"kept"},{"name":"lane-a","dir":"/w/lane-a"}]`), nil
		}
		return remoteList("lane-a"), nil
	})
	l := listOf(t, h, []State{{Name: "lane-a", Dir: "/x/lane-a", State: "idle"}}, time.Second)
	g := groupsOf(l)
	if len(g) != 3 || g[0]["machine"] != "pc" || g[0]["local"] != true || g[0]["dest"] != nil || g[0]["stale"] != nil ||
		g[0]["asOf"] != "2026-12-22T09:00:00Z" ||
		g[1]["machine"] != "buildhost" || g[1]["dest"] != "buildhost" || g[1]["stale"] != false || g[1]["local"] != nil ||
		g[1]["asOf"] != "2026-12-22T09:00:00Z" ||
		g[2]["machine"] != "lab" || g[2]["dest"] != "lab-alias" {
		t.Fatalf("groups: %v", g)
	}
	if !reflect.DeepEqual(namesOf(g[0]), []string{"lane-a"}) || !reflect.DeepEqual(namesOf(g[1]), []string{"lane-b", "lane-a"}) ||
		!reflect.DeepEqual(namesOf(g[2]), []string{"lane-a"}) {
		t.Fatalf("rows: %v", g)
	}
	r := g[1]["sessions"].([]any)[0].(map[string]any)
	if r["dir"] != "/w/lane-b" || r["newer"] != "kept" || len(r) != 3 {
		t.Fatalf("a row is not as the machine gave it: %v", r)
	}
	if p := l["problems"].([]any); len(p) != 0 {
		t.Fatalf("problems: %v", p)
	}
	local, _ := json.Marshal([]State{{Name: "lane-a", Dir: "/x/lane-a", State: "idle"}})
	var lr, want []any
	json.Unmarshal(local, &want)
	lr = g[0]["sessions"].([]any)
	if !reflect.DeepEqual(lr, want) {
		t.Fatalf("local rows changed: %v", lr)
	}
	wantArgv := map[string][]string{
		"buildhost": {"ssh", "-o", "BatchMode=yes", "buildhost", "cockpit", "session", "list", "--json"},
		"lab-alias": {"ssh", "-o", "BatchMode=yes", "lab-alias", "env", "'KTON_SESSION_HOME=/srv/kton session'", "/opt/kton/cockpit", "session", "list", "--json"},
	}
	if len(*calls) != 2 {
		t.Fatalf("calls: %v", *calls)
	}
	for _, c := range *calls {
		if !reflect.DeepEqual(c, wantArgv[c[3]]) {
			t.Errorf("argv %q, want %q", c, wantArgv[c[3]])
		}
	}
}

// A machine that does not answer is a problem {machine, why} in one line, and its group its last good read marked
// stale with that read's asOf (none and no asOf if never read); the other machines stand; one that takes too long
// is given up after the timeout, the machines asked in parallel.
func TestListMachinesUnreachableStaleAndTimeout(t *testing.T) {
	fixedClock(t, "2026-12-22T09:00:00Z")
	h := machinesHost(t, Machine{Name: "slow", SSH: "slowhost"}, Machine{Name: "buildhost", SSH: "buildhost"}, Machine{Name: "lab", SSH: "lab"})
	down := false
	fakeOutput(t, func(ctx context.Context, host string) ([]byte, error) {
		switch {
		case host == "slowhost":
			<-ctx.Done()
			return nil, ctx.Err()
		case host == "buildhost" && down:
			return nil, fmt.Errorf("exit status 255\nsecond line")
		case host == "buildhost":
			return remoteList("lane-a"), nil
		}
		return []byte(`{"not":"a list"}`), nil
	})
	start := time.Now()
	l := listOf(t, h, nil, 300*time.Millisecond)
	if d := time.Since(start); d > 2*time.Second {
		t.Fatalf("took %s: the machines are not asked in parallel or the timeout is not kept", d)
	}
	g, p := groupsOf(l), l["problems"].([]any)
	if len(g) != 4 || namesOf(g[0]) == nil || len(namesOf(g[0])) != 0 ||
		g[1]["machine"] != "slow" || g[1]["stale"] != true || g[1]["asOf"] != nil || len(namesOf(g[1])) != 0 ||
		g[2]["stale"] != false || !reflect.DeepEqual(namesOf(g[2]), []string{"lane-a"}) ||
		g[3]["machine"] != "lab" || g[3]["stale"] != true {
		t.Fatalf("groups: %v", g)
	}
	if len(p) != 2 || p[0].(map[string]any)["machine"] != "slow" || p[0].(map[string]any)["why"] != "no answer within 300ms" ||
		p[1].(map[string]any)["machine"] != "lab" || !strings.Contains(p[1].(map[string]any)["why"].(string), "not a list of sessions") {
		t.Fatalf("problems: %v", p)
	}
	fixedClock(t, "2026-12-22T10:00:00Z")
	down = true
	l = listOf(t, h, nil, 300*time.Millisecond)
	g, p = groupsOf(l), l["problems"].([]any)
	if g[2]["stale"] != true || g[2]["asOf"] != "2026-12-22T09:00:00Z" || !reflect.DeepEqual(namesOf(g[2]), []string{"lane-a"}) ||
		g[2]["sessions"].([]any)[0].(map[string]any)["dir"] != "/w/lane-a" {
		t.Fatalf("stale group: %v", g[2])
	}
	if len(p) != 3 || p[1].(map[string]any)["why"] != "exit status 255 second line" {
		t.Fatalf("problems: %v", p)
	}
}

// attach --machine runs ssh -t with the other machine's own attach; --print prints that command line.
func TestAttachRemoteArgv(t *testing.T) {
	h := machinesHost(t, Machine{Name: "buildhost", SSH: "bh", Home: "/srv/s"})
	if err := h.save(); err != nil {
		t.Fatal(err)
	}
	want := []string{"ssh", "-o", "BatchMode=yes", "-t", "bh", "env", "KTON_SESSION_HOME=/srv/s", "cockpit", "session", "attach", "'lane a'"}
	var b bytes.Buffer
	if code, err := forward(&b, h, "buildhost", "attach", []string{"lane a", "--print"}); err != nil || code != 0 {
		t.Fatal(code, err)
	}
	var printed []string
	if err := json.Unmarshal(b.Bytes(), &printed); err != nil || !reflect.DeepEqual(printed, want) {
		t.Fatalf("--print: %s %v", b.Bytes(), err)
	}
	var ran []string
	old := sshRun
	sshRun = func(argv []string) (int, error) { ran = argv; return 0, nil }
	t.Cleanup(func() { sshRun = old })
	err := forwardable("attach", func(context.Context, []string) error { t.Fatal("ran here"); return nil })(
		t.Context(), []string{"--home", h.Home, "--machine=buildhost", "lane a"})
	if err != nil || !reflect.DeepEqual(ran, want) {
		t.Fatalf("attach ran %q, want %q (%v)", ran, want, err)
	}
}

// stop --machine runs the other machine's stop in BatchMode, its exit status passed through; --machine local, the
// machine's own name and no --machine run here with --home kept; an unknown machine is refused.
func TestStopRemoteArgvAndExitStatus(t *testing.T) {
	h := machinesHost(t, Machine{Name: "buildhost", SSH: "buildhost"})
	if err := h.save(); err != nil {
		t.Fatal(err)
	}
	var ran []string
	oldRun, oldExit := sshRun, exitProcess
	sshRun = func(argv []string) (int, error) { ran = argv; return 3, nil }
	exited := -1
	exitProcess = func(c int) { exited = c }
	t.Cleanup(func() { sshRun, exitProcess = oldRun, oldExit })
	var here []string
	stop := forwardable("stop", func(_ context.Context, a []string) error { here = a; return nil })
	if err := stop(t.Context(), []string{"lane-a", "--machine", "buildhost", "--home", h.Home}); err != nil {
		t.Fatal(err)
	}
	want := []string{"ssh", "-o", "BatchMode=yes", "buildhost", "cockpit", "session", "stop", "lane-a"}
	if !reflect.DeepEqual(ran, want) || exited != 3 || here != nil {
		t.Fatalf("ran %q exit %d here %v", ran, exited, here)
	}
	for _, m := range []string{"local", "pc"} {
		here = nil
		if err := stop(t.Context(), []string{"--machine", m, "lane-a", "--home", h.Home}); err != nil ||
			!reflect.DeepEqual(here, []string{"lane-a", "--home", h.Home}) {
			t.Fatalf("%s: %v %v", m, here, err)
		}
	}
	here = nil
	if err := stop(t.Context(), []string{"lane-a"}); err != nil || !reflect.DeepEqual(here, []string{"lane-a"}) {
		t.Fatalf("no --machine: %v %v", here, err)
	}
	if err := stop(t.Context(), []string{"--machine", "nope", "lane-a", "--home", h.Home}); err == nil || !strings.Contains(err.Error(), "session.machine") {
		t.Fatalf("unknown machine: %v", err)
	}
}

// With machines configured, list --json without --machines asks no machine and prints what it printed before;
// with --machines it answers the groups and problems.
func TestListJSONWithoutMachinesAsksNoMachine(t *testing.T) {
	calls := fakeOutput(t, func(context.Context, string) ([]byte, error) { return remoteList("x"), nil })
	home := t.TempDir()
	if _, err := SetConfig(home, "machines", `[{"name":"buildhost","ssh":"buildhost"}]`); err != nil {
		t.Fatal(err)
	}
	if out := stdoutOf(t, func() error { return cmdList(t.Context(), []string{"--json", "--home", home}) }); out != "[]\n" {
		t.Fatalf("--json: %q", out)
	}
	if len(*calls) != 0 {
		t.Fatalf("asked %v", *calls)
	}
	out := stdoutOf(t, func() error { return cmdList(t.Context(), []string{"--json", "--machines", "--home", home}) })
	if !strings.HasPrefix(out, "{\n  \"machines\": [\n") || !strings.Contains(out, `"machine": "buildhost"`) ||
		!strings.HasSuffix(out, "\"problems\": []\n}\n") || len(*calls) != 1 {
		t.Fatalf("--machines: %s", out)
	}
	if err := cmdList(t.Context(), []string{"--machines", "--home", home}); err == nil {
		t.Fatal("--machines without --json not refused")
	}
}

// ui-shell guards on the feature words.
func TestMachinesIsAFeature(t *testing.T) {
	for _, w := range []string{"session.machines", "session.open-request"} {
		if !slices.Contains(module.Features(), w) {
			t.Fatalf("%s is not among the session module's features", w)
		}
	}
}

func stdoutOf(t *testing.T, f func() error) string {
	t.Helper()
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	old := os.Stdout
	os.Stdout = w
	err = f()
	w.Close()
	os.Stdout = old
	out, _ := io.ReadAll(r)
	if err != nil {
		t.Fatal(err)
	}
	return string(out)
}

// The default runners against an ssh on PATH (this test binary): list over a real process, a refused connection
// as an error entry, a hanging one killed at the timeout, stop's exit status passed through.
func TestFakeSSHOnPath(t *testing.T) {
	dir := fakeSSHDir(t)
	t.Setenv("PATH", dir)
	log := filepath.Join(t.TempDir(), "ssh.log")
	t.Setenv("FAKE_SSH_LOG", log)
	h := machinesHost(t, Machine{Name: "buildhost", SSH: "buildhost"}, Machine{Name: "down", SSH: "downhost"}, Machine{Name: "slow", SSH: "slowhost"})
	start := time.Now()
	l := listOf(t, h, nil, time.Second)
	if d := time.Since(start); d > 5*time.Second {
		t.Fatalf("took %s", d)
	}
	g, p := groupsOf(l), l["problems"].([]any)
	if len(g) != 4 || !reflect.DeepEqual(namesOf(g[1]), []string{"lane-a"}) || g[1]["sessions"].([]any)[0].(map[string]any)["attached"] != 1.0 ||
		len(p) != 2 || !strings.Contains(fmt.Sprint(p[0]), "Connection refused") || !strings.Contains(fmt.Sprint(p[1]), "no answer within 1s") {
		t.Fatalf("list: %v", l)
	}
	t.Setenv("FAKE_SSH_EXIT", "4")
	if code, err := sshRun(SSHArgv(h.Config.Machines[0], false, "stop", "lane-a")); err != nil || code != 4 {
		t.Fatalf("stop: %d %v", code, err)
	}
	b, _ := os.ReadFile(log)
	if !strings.Contains(string(b), `["ssh","-o","BatchMode=yes","buildhost","cockpit","session","stop","lane-a"]`) {
		t.Fatalf("log:\n%s", b)
	}
}

// The machines are asked at once: each answers only once all have been asked.
func TestListMachinesAskedInParallel(t *testing.T) {
	h := machinesHost(t, Machine{Name: "a", SSH: "a"}, Machine{Name: "b", SSH: "b"}, Machine{Name: "c", SSH: "c"})
	var mu sync.Mutex
	asked, all := 0, make(chan struct{})
	fakeOutput(t, func(ctx context.Context, host string) ([]byte, error) {
		mu.Lock()
		if asked++; asked == 3 {
			close(all)
		}
		mu.Unlock()
		select {
		case <-all:
			return remoteList("lane-" + host), nil
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	})
	if p := listOf(t, h, nil, 2*time.Second)["problems"].([]any); len(p) != 0 {
		t.Fatalf("not asked in parallel: %v", p)
	}
}

// start, stop, attach, open and open-request, as the module registers them, take --machine; the other verbs do not.
func TestTheVerbsThatTakeMachine(t *testing.T) {
	m, ok := module.Lookup("session")
	if !ok {
		t.Fatal("no session module")
	}
	home := t.TempDir()
	for _, c := range m.Commands {
		if c.Name == "machine" || c.Name == "config" || c.Name == "hook" {
			continue // their own flags; hook never fails
		}
		err := c.Run(t.Context(), []string{"--machine", "nope", "x", "--home", home})
		takes := err != nil && strings.Contains(err.Error(), `session.machine: no machine "nope"`)
		want := c.Name == "start" || c.Name == "stop" || c.Name == "attach" || c.Name == "open" || c.Name == "open-request"
		if takes != want {
			t.Errorf("%s --machine: %v", c.Name, err)
		}
	}
}

// fakeSSHDir is a folder holding this test binary as ssh (TestMain answers as one).
func fakeSSHDir(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	name := "ssh"
	if runtime.GOOS == "windows" {
		name = "ssh.exe"
	}
	if err := os.Symlink(exe, filepath.Join(dir, name)); err != nil {
		b, rerr := os.ReadFile(exe)
		if rerr != nil {
			t.Fatal(err, rerr)
		}
		if err := os.WriteFile(filepath.Join(dir, name), b, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

// Another machine asked before its session home exists lists no sessions (not session.listing) and makes no home.
func TestListOfAHomeNotMadeYetIsEmpty(t *testing.T) {
	home := filepath.Join(t.TempDir(), "not yet")
	h, err := Open(home, ClaudeAdapter{})
	if err != nil {
		t.Fatal(err)
	}
	if l, err := h.List(); err != nil || l == nil || len(l) != 0 {
		t.Fatalf("list: %v %v", l, err)
	}
	if _, err := os.Stat(home); err == nil {
		t.Fatal("list made the home")
	}
}

// ssh reads options after its host too, so the word after the host must never start with "-": a --cockpit that
// does is refused as an --ssh that does is.
func TestAMachinesCockpitIsNeverAnSSHOption(t *testing.T) {
	m := Machine{Name: "buildhost", SSH: "build", Cockpit: "-oProxyCommand=/usr/bin/false"}
	if err := m.check(); err == nil {
		argv := SSHArgv(m, false, "list", "--json")
		for i, w := range argv {
			if w == m.SSH && i+1 < len(argv) && strings.HasPrefix(argv[i+1], "-") {
				t.Fatalf("the word after the host is an ssh option: %q", argv)
			}
		}
	}
}
