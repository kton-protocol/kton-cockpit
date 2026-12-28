package recordermod

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/kton-protocol/kton-cockpit/cockpit/testrepo"
	"github.com/kton-protocol/kton-cockpit/recorder/watch"
)

// ownCache gives the test a cache folder of its own (the watched list and the shim's file lie under it) and a
// stand-in cockpit for record on's configuration calls; it returns the cache.
func ownCache(t *testing.T) string {
	t.Helper()
	cache := t.TempDir()
	wasCache := traceCache
	traceCache = func() (string, error) { return cache, nil }
	t.Cleanup(func() { traceCache = wasCache })
	stand := filepath.Join(t.TempDir(), "cockpit")
	if err := os.WriteFile(stand, []byte("#!/bin/sh\nexit 0\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	was := cockpitBinary
	cockpitBinary = func() (string, error) { return stand, nil }
	t.Cleanup(func() { cockpitBinary = was })
	return cache
}

func watchedFolders(t *testing.T, cache string) []string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(cache, "kton-cockpit", "observations", "watched", "watched.json"))
	if err != nil {
		t.Fatal(err)
	}
	var w struct {
		Folders []string `json:"folders"`
	}
	if err := json.Unmarshal(b, &w); err != nil {
		t.Fatal(err)
	}
	return w.Folders
}

// The bug from a real run: after record on, a program run in the project left no file accesses, because the shim
// hashes only under the watched folders and record on did not add the project. Now record on adds the root, once,
// to the list ktonwatch keeps (and a running ktonwatch reads it again); record off takes it out.
func TestRecordOnAddsTheProjectToTheWatchedFoldersAndOffTakesItOut(t *testing.T) {
	cache := ownCache(t)
	r := testrepo.New(t)
	r.Use(t)
	t.Chdir(r.Root)
	root := filepath.Clean(r.Root)
	running := watch.WatchedIn(cache) // ktonwatch, opened before: no list yet
	ctx := context.Background()
	var a recordOnAnswer
	for i, want := range []string{"added", "already"} {
		out := capture(t, func() error { return cmdRecord(ctx, []string{"on", "--json"}) })
		if err := json.Unmarshal([]byte(out), &a); err != nil {
			t.Fatalf("%v: %s", err, out)
		}
		if a.Watched != want || !strings.HasSuffix(a.Says, watchedRecorded) {
			t.Fatalf("record on #%d: %+v", i+1, a)
		}
		f := watchedFolders(t, cache)
		if n := len(slices.DeleteFunc(slices.Clone(f), func(s string) bool { return s != root })); n != 1 {
			t.Fatalf("record on #%d: the root %d times in %v", i+1, n, f)
		}
	}
	if fi, err := os.Stat(filepath.Join(cache, "kton-cockpit", "trace")); err != nil || !fi.IsDir() {
		t.Errorf("the folder for the recordings: %v", err) // the shim makes none
	}
	hash, _ := os.ReadFile(filepath.Join(cache, "kton-cockpit", "watched"))
	if !slices.Contains(strings.Split(strings.TrimSpace(string(hash)), ":"), root) {
		t.Fatalf("the shim's file: %q", hash)
	}
	if !running.Has(root) || !running.Covers(filepath.Join(root, "qc.R")) || running.Covers("/elsewhere") {
		t.Fatalf("a running ktonwatch does not see the change: %+v", running.State())
	}
	out := capture(t, func() error { return cmdRecord(ctx, []string{"on"}) })
	if !strings.Contains(out, watchedRecorded) {
		t.Fatalf("said %q", out)
	}
	var off map[string]any
	for i, want := range []string{"removed", "not watched"} {
		out := capture(t, func() error { return cmdRecord(ctx, []string{"off", "--json"}) })
		if err := json.Unmarshal([]byte(out), &off); err != nil || off["watched"] != want {
			t.Fatalf("record off #%d: %v %s", i+1, err, out)
		}
	}
	if f := watchedFolders(t, cache); slices.Contains(f, root) || running.Has(root) {
		t.Fatalf("record off left the root: %v", f)
	}
	if hash, _ := os.ReadFile(filepath.Join(cache, "kton-cockpit", "watched")); strings.Contains(string(hash), root) {
		t.Fatalf("the shim's file after off: %q", hash)
	}
}

// End to end with the real shim, set up as `cockpit recorder env` sets it (KTON_TRACE_HASH=@<cache>/kton-cockpit/watched):
// before record on a program run in a new project leaves no hashed file access; after it, its read and its write are
// there with their hashes (a write is hashed at its close).
func TestAfterRecordOnTheShimRecordsFileAccessesInTheProject(t *testing.T) {
	cache := ownCache(t)
	lib := filepath.Join(t.TempDir(), "libktontrace.so")
	if out, err := exec.Command("gcc", "-shared", "-fPIC", "-O2", "-o", lib, "../shim/ktontrace.c", "-ldl").CombinedOutput(); err != nil {
		t.Fatalf("building the shim: %v\n%s", err, out)
	}
	r := testrepo.New(t)
	r.Use(t)
	t.Chdir(r.Root)
	real, err := filepath.EvalSymlinks(r.Root)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(real, "in.csv"), []byte("a,b\n1,2\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	runRecorded := func(name string) string {
		t.Helper()
		logf := filepath.Join(t.TempDir(), name+".tsv")
		cmd := exec.Command("sh", "-c", "cat in.csv > out.csv")
		cmd.Dir = real
		cmd.Env = append(os.Environ(), "LD_PRELOAD="+lib, "KTON_TRACE_LOG="+logf,
			"KTON_TRACE_HASH=@"+filepath.Join(cache, "kton-cockpit", "watched"))
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("%v\n%s", err, out)
		}
		b, _ := os.ReadFile(logf)
		return string(b)
	}
	hashed := func(log, op, path string) bool {
		for _, l := range strings.Split(log, "\n") {
			if f := strings.Split(l, "\t"); len(f) == 10 && f[3] == op && f[5] == path && strings.Contains(f[9], "sha256=") {
				return true
			}
		}
		return false
	}
	in, out := filepath.Join(real, "in.csv"), filepath.Join(real, "out.csv")
	if log := runRecorded("before"); hashed(log, "open", in) || hashed(log, "closew", out) {
		t.Fatalf("before record on the project is not watched, yet:\n%s", log)
	}
	capture(t, func() error { return cmdRecord(context.Background(), []string{"on"}) })
	log := runRecorded("after")
	if !hashed(log, "open", in) || !hashed(log, "closew", out) {
		t.Fatalf("after record on the read and the write are not recorded:\n%s", log)
	}
}
