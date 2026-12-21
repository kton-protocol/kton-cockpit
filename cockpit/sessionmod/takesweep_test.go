package sessionmod

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/kton-protocol/kton-cockpit/cockpit/module"
)

// fakeDocker stands for `docker exec <container> kill -<sig> <pid>` over containers and their processes; it never
// runs docker.
type fakeDocker struct {
	procs    map[string]map[int]bool // container -> live pids; a container not here is gone
	stubborn map[int]bool            // pids that ignore TERM
	ids      map[string]string       // container -> its full id (docker inspect)
	calls    []string
}

func (d *fakeDocker) run(_ context.Context, args ...string) (string, error) {
	d.calls = append(d.calls, strings.Join(args, " "))
	if len(args) == 4 && args[0] == "inspect" && args[1] == "-f" && args[2] == "{{.Id}}" {
		if _, ok := d.procs[args[3]]; !ok {
			return "Error: No such object: " + args[3], fmt.Errorf("exit status 1")
		}
		return d.ids[args[3]] + "\n", nil
	}
	if len(args) != 5 || args[0] != "exec" || args[2] != "kill" {
		return "unexpected docker call", fmt.Errorf("exit status 125")
	}
	c, sig := args[1], args[3]
	pid, _ := strconv.Atoi(args[4])
	procs, ok := d.procs[c]
	if !ok {
		return "Error response from daemon: No such container: " + c, fmt.Errorf("exit status 1")
	}
	if !procs[pid] {
		return fmt.Sprintf("kill: can't kill pid %d: No such process", pid), fmt.Errorf("exit status 1")
	}
	switch sig {
	case "-KILL":
		delete(procs, pid)
	case "-TERM":
		if !d.stubborn[pid] {
			delete(procs, pid)
		}
	}
	return "", nil
}

// sweepHost is treeHost with a fake docker and no waiting.
func sweepHost(t *testing.T) (*Host, *fakeDocker) {
	t.Helper()
	h := treeHost(t)
	d := &fakeDocker{procs: map[string]map[int]bool{}, stubborn: map[int]bool{}, ids: map[string]string{}}
	h.docker = d.run
	h.sleep = func(float64) {}
	t.Setenv("USER", "win-user")
	t.Setenv(noStartEnv, "")
	return h, d
}

// expire sets the take of node as refreshed secs ago. It stops the host's clock at the whole second it first
// reads (a test that expires a take runs on that time from then on): a lapse is told within a second of its TTL
// (301 s on 300), and a wall clock that steps between the stamp and the sweep's look turned that second around
// (a WSL clock stepped back 15 s and the lapse of TestSweepEndsALapsedConversationTakeInAContainer was not seen).
func expire(t *testing.T, h *Host, node string, secs int) {
	t.Helper()
	if h.clock == nil {
		at := time.Now().Truncate(time.Second)
		h.clock = func() time.Time { return at }
	}
	tk, err := h.takes()
	if err != nil {
		t.Fatal(err)
	}
	for i := range tk {
		if tk[i].Node == node {
			tk[i].RefreshedAt = h.now().Add(-time.Duration(secs) * time.Second).Format(time.RFC3339)
		}
	}
	if err := h.saveTakes(tk); err != nil {
		t.Fatal(err)
	}
}

func takeOf(t *testing.T, h *Host, node string) (Take, bool) {
	t.Helper()
	tk, err := h.takes()
	if err != nil {
		t.Fatal(err)
	}
	for _, x := range tk {
		if x.Node == node {
			return x, true
		}
	}
	return Take{}, false
}

func sweepLog(t *testing.T, h *Host) []Swept {
	t.Helper()
	f, err := os.Open(h.sweepLogPath())
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	var out []Swept
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		var s Swept
		if err := json.Unmarshal(sc.Bytes(), &s); err != nil {
			t.Fatalf("sweep.log line %q: %v", sc.Text(), err)
		}
		out = append(out, s)
	}
	return out
}

func TestRefreshSetsRefreshedAtAndTTL(t *testing.T) {
	h, _ := sweepHost(t)
	if _, _, err := h.TakeNode("h", ""); err != nil {
		t.Fatal(err)
	}
	r, err := h.RefreshTake("h", "", 0)
	if err != nil {
		t.Fatal(err)
	}
	at, err := time.Parse(time.RFC3339, r.RefreshedAt)
	if err != nil || time.Since(at) > time.Minute || r.TTL != 90 || r.By != "win-user" {
		t.Fatalf("first refresh: %+v (%v)", r, err)
	}
	if r, err = h.RefreshTake("h", "win-user", 30); err != nil || r.TTL != 30 {
		t.Fatalf("refresh with a ttl: %+v %v", r, err)
	}
	if r, err = h.RefreshTake("h", "", 0); err != nil || r.TTL != 30 {
		t.Fatalf("a refresh without a ttl keeps the take's: %+v %v", r, err)
	}
	if x, _ := takeOf(t, h, "h"); x.TTL != 30 || x.RefreshedAt == "" {
		t.Fatalf("takes.json keeps it: %+v", x)
	}
	b, _ := json.Marshal(r)
	if !strings.Contains(string(b), `"refreshedAt":`) || !strings.Contains(string(b), `"ttl":30`) {
		t.Fatalf("JSON: %s", b)
	}
	if b, _ := json.Marshal(Take{ID: "x", Node: "n", Since: now()}); strings.Contains(string(b), "refreshedAt") || strings.Contains(string(b), "ttl") {
		t.Fatalf("a take never refreshed has neither field: %s", b)
	}
}

func TestRefreshRefusesNotHeldAndAnotherOwner(t *testing.T) {
	h, _ := sweepHost(t)
	if _, err := h.RefreshTake("h", "", 0); err == nil || !strings.HasPrefix(err.Error(), "session.not-held:") {
		t.Fatalf("no take: %v", err)
	}
	if _, _, err := h.TakeNode("g", "other-user"); err != nil {
		t.Fatal(err)
	}
	if _, err := h.RefreshTake("h", "other-user", 0); err == nil || !strings.HasPrefix(err.Error(), "session.not-held:") {
		t.Fatalf("held only through the node above: %v", err)
	}
	if _, err := h.RefreshTake("g", "", 0); err == nil || !strings.HasPrefix(err.Error(), "session.take-other:") {
		t.Fatalf("another owner's take: %v", err)
	}
	if x, _ := takeOf(t, h, "g"); x.RefreshedAt != "" {
		t.Fatalf("a refused refresh changed the take: %+v", x)
	}
}

func TestTakeRefreshIsAFeature(t *testing.T) {
	for _, f := range module.Features() { // as init registered them
		if f == "session.take-refresh" {
			return
		}
	}
	t.Fatal("session.take-refresh is not among the session module's features")
}

func TestSweepLeavesATakeNeverRefreshed(t *testing.T) {
	h, d := sweepHost(t)
	tk, _, err := h.TakeNode("h", "")
	if err != nil {
		t.Fatal(err)
	}
	tk.Since = time.Now().Add(-time.Hour).Format("2006-01-02T15:04:05")
	h.saveTakes([]Take{tk})
	r, err := h.Sweep(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(r.Released) != 0 || len(r.Skipped) != 0 || len(d.calls) != 0 {
		t.Fatalf("report %+v, docker %v", r, d.calls)
	}
	if _, ok := takeOf(t, h, "h"); !ok {
		t.Fatal("a take never refreshed was released")
	}
}

func TestSweepLeavesAFreshTake(t *testing.T) {
	h, d := sweepHost(t)
	h.TakeNode("h", "")
	if _, err := h.RefreshTake("h", "", 90); err != nil {
		t.Fatal(err)
	}
	expire(t, h, "h", 60)
	r, err := h.Sweep(context.Background())
	if err != nil || len(r.Released) != 0 || len(r.Skipped) != 0 || len(d.calls) != 0 {
		t.Fatalf("report %+v %v, docker %v", r, err, d.calls)
	}
	if _, ok := takeOf(t, h, "h"); !ok {
		t.Fatal("a fresh take was released")
	}
	if l := sweepLog(t, h); len(l) != 0 {
		t.Fatalf("sweep.log: %+v", l)
	}
}

// An expired take: the window's process ends (TERM), its marker goes, the take is released, the lane runs in host
// tmux again, and sweep.log has the line.
func TestSweepEndsReleasesAndHandsBack(t *testing.T) {
	for _, tc := range []struct {
		name     string
		stubborn bool
		how      string
	}{{"term", false, "term"}, {"kill", true, "kill"}} {
		t.Run(tc.name, func(t *testing.T) {
			h, d := sweepHost(t)
			d.procs["c0ffee"] = map[int]bool{4242: true}
			d.stubborn[4242] = tc.stubborn
			writeJSON(h.markerPath("b"), &Marker{Owner: "panel", PID: 4242, Since: now(), Container: "c0ffee"})
			h.TakeNode("h", "")
			h.RefreshTake("h", "", 30)
			expire(t, h, "h", 31)
			r, err := h.Sweep(context.Background())
			if err != nil {
				t.Fatal(err)
			}
			if len(r.Released) != 1 || len(r.Skipped) != 0 {
				t.Fatalf("report %+v", r)
			}
			s := r.Released[0]
			want := []Ended{{Session: "b", Container: "c0ffee", PID: 4242, How: tc.how}}
			if s.Node != "h" || s.By != "win-user" || s.TTL != 30 || !slices.Equal(s.Ended, want) ||
				!slices.Equal(s.HandedBack, []string{"b"}) || len(s.Errors) != 0 {
				t.Fatalf("released %+v", s)
			}
			if d.procs["c0ffee"][4242] {
				t.Fatal("the window's process still runs")
			}
			if !slices.Contains(d.calls, "exec c0ffee kill -TERM 4242") || tc.stubborn != slices.Contains(d.calls, "exec c0ffee kill -KILL 4242") {
				t.Fatalf("docker calls %v", d.calls)
			}
			if m := h.marker("b"); m != nil && m.Owner == "panel" {
				t.Fatalf("the stale marker is left: %+v", m)
			}
			if _, ok := takeOf(t, h, "h"); ok {
				t.Fatal("the take was not released")
			}
			if _, _, up := h.pane("b"); !up {
				t.Fatal("the lane was not handed back to host tmux")
			}
			l := sweepLog(t, h)
			if len(l) != 1 || l[0].Take != s.Take || l[0].Node != "h" || !slices.Equal(l[0].Ended, want) ||
				!slices.Equal(l[0].HandedBack, []string{"b"}) || l[0].RefreshedAt == "" {
				t.Fatalf("sweep.log %+v", l)
			}
		})
	}
}

// A container that is gone took its process with it: nothing to end, the take is released all the same.
func TestSweepContainerGoneIsGone(t *testing.T) {
	h, d := sweepHost(t)
	writeJSON(h.markerPath("b"), &Marker{Owner: "panel", PID: 4242, Since: now(), Container: "dead00"})
	h.TakeNode("h", "")
	h.RefreshTake("h", "", 30)
	expire(t, h, "h", 300)
	r, err := h.Sweep(context.Background())
	if err != nil || len(r.Released) != 1 {
		t.Fatalf("report %+v %v", r, err)
	}
	if e := r.Released[0].Ended; len(e) != 1 || e[0].How != "gone" {
		t.Fatalf("ended %+v", e)
	}
	if slices.ContainsFunc(d.calls, func(c string) bool { return strings.Contains(c, "TERM") }) {
		t.Fatalf("signalled a process in a container that is gone: %v", d.calls)
	}
	if h.marker("b") != nil && h.marker("b").Owner == "panel" {
		t.Fatal("the stale marker is left")
	}
	if _, ok := takeOf(t, h, "h"); ok {
		t.Fatal("the take was not released")
	}
}

// A panel with no container is a window from before: nothing is ended, the take stays, and the report says why.
func TestSweepSkipsAPanelWithoutContainer(t *testing.T) {
	h, d := sweepHost(t)
	writeJSON(h.markerPath("b"), &Marker{Owner: "panel", PID: 4242, Since: now()})
	h.TakeNode("g", "")
	h.RefreshTake("g", "", 30)
	expire(t, h, "g", 300)
	r, err := h.Sweep(context.Background())
	if err != nil || len(r.Released) != 0 || len(r.Skipped) != 1 || !strings.Contains(r.Skipped[0].Reason, "no container") {
		t.Fatalf("report %+v %v", r, err)
	}
	if len(d.calls) != 0 {
		t.Fatalf("docker %v", d.calls)
	}
	if m := h.marker("b"); m == nil || m.Owner != "panel" {
		t.Fatal("the marker of a window from before was removed")
	}
	if _, ok := takeOf(t, h, "g"); !ok {
		t.Fatal("the take was released")
	}
	if _, _, up := h.pane("a"); up {
		t.Fatal("a session below was handed back")
	}
	if l := sweepLog(t, h); len(l) != 0 {
		t.Fatalf("sweep.log: %+v", l)
	}
}

func TestSweepRefusedInAWindow(t *testing.T) {
	h, _ := sweepHost(t)
	h.TakeNode("h", "")
	h.RefreshTake("h", "", 30)
	expire(t, h, "h", 300)
	t.Setenv(noStartEnv, "1")
	if _, err := h.Sweep(context.Background()); err == nil || !strings.Contains(err.Error(), "the sweep is the host's") {
		t.Fatalf("sweep in a window: %v", err)
	}
	if _, ok := takeOf(t, h, "h"); !ok {
		t.Fatal("a window's sweep released the take")
	}
}

// A marker written in a window container records the container (its host name).
func TestMarkerRecordsTheWindowContainer(t *testing.T) {
	h := host(t, fake{})
	if err := h.Adopt("a", t.TempDir(), "11111111-2222-3333-4444-555555555555"); err != nil {
		t.Fatal(err)
	}
	t.Setenv(noStartEnv, "")
	hook(t, h, 4242, "", "SessionStart")
	if m := h.marker("a"); m == nil || m.Container != "" {
		t.Fatalf("on the host: %+v", m)
	}
	os.Remove(h.markerPath("a"))
	t.Setenv(noStartEnv, "1")
	t.Setenv(containerEnv, "")
	hook(t, h, 4244, "", "SessionStart")
	if m := h.marker("a"); m == nil || m.Container != "" {
		t.Fatalf("a window that names no container: %+v (its hostname is no container name)", m)
	}
	os.Remove(h.markerPath("a"))
	want := "kton-wb-test"
	t.Setenv(containerEnv, want)
	hook(t, h, 4243, "", "SessionStart")
	if m := h.marker("a"); m == nil || m.Container != want {
		t.Fatalf("in a window: %+v, want container %q", m, want)
	}
	hook(t, h, 4243, "", "Stop")
	if m := h.marker("a"); m == nil || m.Container != want {
		t.Fatalf("a later hook keeps it: %+v", m)
	}
}

// A group take: only the session the window had open goes back to tmux; a stopped session below stays stopped.
func TestSweepHandsBackOnlyTheWindowsSessions(t *testing.T) {
	h, d := sweepHost(t)
	d.procs["c0ffee"] = map[int]bool{4242: true}
	writeJSON(h.markerPath("b"), &Marker{Owner: "panel", PID: 4242, Since: now(), Container: "c0ffee"})
	h.TakeNode("g", "") // a (stopped, never opened) and b (open in the window) below
	h.RefreshTake("g", "", 30)
	expire(t, h, "g", 300)
	r, err := h.Sweep(context.Background())
	if err != nil || len(r.Released) != 1 {
		t.Fatalf("report %+v %v", r, err)
	}
	if s := r.Released[0]; !slices.Equal(s.HandedBack, []string{"b"}) || len(s.Errors) != 0 {
		t.Fatalf("released %+v", s)
	}
	if _, _, up := h.pane("b"); !up {
		t.Fatal("the window's session was not handed back")
	}
	if _, _, up := h.pane("a"); up {
		t.Fatal("a stopped session was started")
	}
	if _, ok := takeOf(t, h, "g"); ok {
		t.Fatal("the take was not released")
	}
}

// a window's mount table, as docker makes it (the id in the resolv.conf, hostname and hosts mounts)
const sampleMountinfo = `1207 1110 0:345 / / rw,relatime master:520 - overlay overlay rw,lowerdir=/var/lib/docker/overlay2/l/ABC
1208 1207 0:347 / /proc rw,nosuid,nodev,noexec,relatime - proc proc rw
1215 1207 8:32 /var/lib/docker/containers/%[1]s/resolv.conf /etc/resolv.conf rw,relatime - ext4 /dev/sdc rw
1216 1207 8:32 /var/lib/docker/containers/%[1]s/hostname /etc/hostname rw,relatime - ext4 /dev/sdc rw
1217 1207 8:32 /var/lib/docker/containers/%[1]s/hosts /etc/hosts rw,relatime - ext4 /dev/sdc rw
`

var (
	oldContainerID = strings.Repeat("a1", 32)
	newContainerID = strings.Repeat("b2", 32)
)

func writeMountinfo(t *testing.T, id string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "mountinfo")
	body := "1 0 0:1 / / rw - overlay overlay rw\n"
	if id != "" {
		body = fmt.Sprintf(sampleMountinfo, id)
	}
	if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestContainerIDFromMountinfo(t *testing.T) {
	if got := ownContainerID(writeMountinfo(t, oldContainerID)); got != oldContainerID {
		t.Fatalf("id = %q, want %q", got, oldContainerID)
	}
	if got := ownContainerID(writeMountinfo(t, "")); got != "" {
		t.Fatalf("no docker mounts: %q", got)
	}
	if got := ownContainerID(filepath.Join(t.TempDir(), "none")); got != "" {
		t.Fatalf("no mount table: %q", got)
	}
}

// A window marker records the id of its container beside its name; none outside a named window container.
func TestMarkerRecordsTheContainerID(t *testing.T) {
	h := host(t, fake{})
	h.mounts = writeMountinfo(t, oldContainerID)
	if err := h.Adopt("a", t.TempDir(), "11111111-2222-3333-4444-555555555555"); err != nil {
		t.Fatal(err)
	}
	t.Setenv(noStartEnv, "")
	hook(t, h, 4242, "", "SessionStart")
	if m := h.marker("a"); m == nil || m.ContainerID != "" {
		t.Fatalf("on the host: %+v", m)
	}
	os.Remove(h.markerPath("a"))
	t.Setenv(noStartEnv, "1")
	t.Setenv(containerEnv, "kton-wb-test")
	hook(t, h, 4243, "", "SessionStart")
	if m := h.marker("a"); m == nil || m.Container != "kton-wb-test" || m.ContainerID != oldContainerID {
		t.Fatalf("in a window: %+v", m)
	}
	hook(t, h, 4243, "", "Stop")
	if m := h.marker("a"); m == nil || m.ContainerID != oldContainerID {
		t.Fatalf("a later hook keeps it: %+v", m)
	}
}

// A window container recreated under the same name (another id), with a process of the same pid: the old marker
// is stale, nothing is signalled, the take goes and the lane comes back. Same id or no id recorded: as before.
func TestSweepRecreatedContainer(t *testing.T) {
	for _, tc := range []struct {
		name, markerID string
		killed         bool
	}{{"recreated", oldContainerID, false}, {"same", newContainerID, true}, {"no id", "", true}} {
		t.Run(tc.name, func(t *testing.T) {
			h, d := sweepHost(t)
			d.procs["kton-wb"] = map[int]bool{4242: true}
			d.ids["kton-wb"] = newContainerID
			writeJSON(h.markerPath("b"), &Marker{Owner: "panel", PID: 4242, Since: now(), Container: "kton-wb", ContainerID: tc.markerID})
			h.TakeNode("h", "")
			h.RefreshTake("h", "", 30)
			expire(t, h, "h", 300)
			r, err := h.Sweep(context.Background())
			if err != nil || len(r.Released) != 1 || len(r.Skipped) != 0 {
				t.Fatalf("report %+v %v", r, err)
			}
			s := r.Released[0]
			how := "term"
			if !tc.killed {
				how = "gone"
			}
			if len(s.Ended) != 1 || s.Ended[0].How != how || !slices.Equal(s.HandedBack, []string{"b"}) || len(s.Errors) != 0 {
				t.Fatalf("released %+v", s)
			}
			signalled := slices.ContainsFunc(d.calls, func(c string) bool { return strings.HasPrefix(c, "exec ") })
			if signalled != tc.killed || d.procs["kton-wb"][4242] == tc.killed {
				t.Fatalf("signalled %v, new window's process alive %v; docker %v", signalled, d.procs["kton-wb"][4242], d.calls)
			}
			if inspected := slices.Contains(d.calls, "inspect -f {{.Id}} kton-wb"); inspected != (tc.markerID != "") {
				t.Fatalf("docker inspect only for a marker with an id: %v", d.calls)
			}
			if m := h.marker("b"); m != nil && m.Owner == "panel" {
				t.Fatalf("the stale marker is left: %+v", m)
			}
			if _, ok := takeOf(t, h, "h"); ok {
				t.Fatal("the take was not released")
			}
			if _, _, up := h.pane("b"); !up {
				t.Fatal("the lane was not handed back")
			}
		})
	}
}

// A lapsed conversation take (take --conversation, refreshed by a window that lost its client) is swept as any
// other: the view's process in its container ends, the take is released and the lane handed back; a process
// already gone (its container still there) is only recorded gone.
func TestSweepEndsALapsedConversationTakeInAContainer(t *testing.T) {
	for _, tc := range []struct {
		name string
		live bool
		how  string
	}{{"live", true, "term"}, {"gone", false, "gone"}} {
		t.Run(tc.name, func(t *testing.T) {
			h, d := sweepHost(t)
			d.procs["c0ffee"] = map[int]bool{4242: tc.live}
			writeJSON(h.markerPath("b"), &Marker{Owner: "panel", PID: 4242, Since: now(), Container: "c0ffee"})
			if _, _, err := h.takeNode("sb", "", true); err != nil {
				t.Fatal(err)
			}
			if _, err := h.refreshTake("sb", "", 300, true); err != nil {
				t.Fatal(err)
			}
			expire(t, h, "sb", 301)
			r, err := h.Sweep(context.Background())
			if err != nil || len(r.Released) != 1 || len(r.Skipped) != 0 {
				t.Fatalf("report %+v %v", r, err)
			}
			want := []Ended{{Session: "b", Container: "c0ffee", PID: 4242, How: tc.how}}
			if s := r.Released[0]; !slices.Equal(s.Ended, want) || !slices.Equal(s.HandedBack, []string{"b"}) || len(s.Errors) != 0 {
				t.Fatalf("released %+v", s)
			}
			if d.procs["c0ffee"][4242] {
				t.Fatal("the view's process still runs")
			}
			if tc.live != slices.Contains(d.calls, "exec c0ffee kill -TERM 4242") {
				t.Fatalf("docker calls %v", d.calls)
			}
			if _, ok := takeOf(t, h, "sb"); ok {
				t.Fatal("the take was not released")
			}
			if _, _, up := h.pane("b"); !up {
				t.Fatal("the lane was not handed back to host tmux")
			}
			if st, _ := h.who("b"); st.Status == "conversation" {
				t.Fatalf("after the sweep: %+v", st)
			}
		})
	}
}

// the sweep tells a lapse by the host's clock (h.now), never by the wall clock
func TestSweepTellsALapseByTheHostsClock(t *testing.T) {
	for _, c := range []struct {
		name   string
		offset time.Duration
		ago    int
		lapsed bool
	}{{"an hour behind, within the ttl", -time.Hour, 299, false}, {"an hour ahead, past the ttl", time.Hour, 301, true}} {
		t.Run(c.name, func(t *testing.T) {
			h, _ := sweepHost(t)
			at := time.Now().Add(c.offset).Truncate(time.Second)
			h.clock = func() time.Time { return at }
			h.TakeNode("h", "")
			h.RefreshTake("h", "", 300)
			expire(t, h, "h", c.ago)
			r, err := h.Sweep(context.Background())
			if err != nil {
				t.Fatal(err)
			}
			if got := len(r.Released) == 1; got != c.lapsed {
				t.Fatalf("lapsed %v, want %v: %+v", got, c.lapsed, r)
			}
		})
	}
}
