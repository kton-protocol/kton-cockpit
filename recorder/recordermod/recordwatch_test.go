package recordermod

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/kton-protocol/kton-cockpit/cockpit/testrepo"
)

// recordOnHere runs record on --json in a fresh project with a stand-in cockpit for `cockpit config`, the user's
// cache in a folder of the test's own; it returns the project's root, the cache and the answer.
func recordOnHere(t *testing.T) (string, string, recordOnAnswer) {
	t.Helper()
	r := testrepo.New(t)
	r.Use(t)
	t.Chdir(r.Root)
	stand := filepath.Join(t.TempDir(), "cockpit")
	if err := os.WriteFile(stand, []byte("#!/bin/sh\nexit 0\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	wasBin, wasCache := cockpitBinary, traceCache
	cockpitBinary = func() (string, error) { return stand, nil }
	cache := t.TempDir()
	traceCache = func() (string, error) { return cache, nil }
	t.Cleanup(func() { cockpitBinary, traceCache = wasBin, wasCache })
	return r.Root, cache, recordOnJSON(t)
}

func recordOnJSON(t *testing.T) recordOnAnswer {
	t.Helper()
	var a recordOnAnswer
	out := capture(t, func() error { return cmdRecord(context.Background(), []string{"on", "--json"}) })
	if err := json.Unmarshal([]byte(out), &a); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	return a
}

func hashFileHolds(t *testing.T, file, folder string) bool {
	t.Helper()
	b, err := os.ReadFile(file)
	return err == nil && strings.Contains(":"+strings.TrimSpace(string(b))+":", ":"+folder+":")
}

// A person in a terminal (recorder.sh sourced: KTON_TRACE_HASH="@<cache>/kton-cockpit/watched"), no ktonwatch
// running: record on writes the folder into ktonwatch's list and the shim's file, so the shim hashes there and
// check-in finds the steps; a second record on finds it there. Found by a person's run by hand, 16.12.
func TestRecordOnPutsTheFolderAmongTheRecordedFolders(t *testing.T) {
	t.Setenv("KTON_WATCH", "http://127.0.0.1:1")
	t.Setenv("KTON_TRACE_HASH", "")
	root, cache, a := recordOnHere(t)
	hashFile := filepath.Join(cache, "kton-cockpit", "watched")
	if !hashFileHolds(t, hashFile, root) {
		t.Fatalf("the shim's file does not name %s", root)
	}
	b, err := os.ReadFile(filepath.Join(cache, "kton-cockpit", "observations", "watched", "watched.json"))
	if err != nil || !strings.Contains(string(b), root) {
		t.Fatalf("ktonwatch's list: %s %v", b, err)
	}
	if !strings.Contains(a.Watched, "the shim hashes the files read and written here") || !strings.Contains(a.Says, a.Watched) {
		t.Errorf("answer %+v", a)
	}
	if again := recordOnJSON(t); again.Watched != "" {
		t.Errorf("a second record on: %+v", again)
	}
}

// With KTON_TRACE_HASH="@<file>" and a ktonwatch answering, the folder goes through ktonwatch (its list is its
// own); a ktonwatch that writes another file leaves the shim's file to record on.
func TestRecordOnTellsTheRunningKtonwatch(t *testing.T) {
	var mu sync.Mutex
	var posted []string
	kw := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/api/config":
			w.Write([]byte(`{"web":""}`))
		case r.URL.Path == "/api/watched" && r.Method == http.MethodPost:
			var in struct {
				Folder string `json:"folder"`
				On     bool   `json:"on"`
			}
			json.NewDecoder(r.Body).Decode(&in)
			mu.Lock()
			posted = append(posted, in.Folder)
			mu.Unlock()
			w.Write([]byte(`{"set":true}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer kw.Close()
	t.Setenv("KTON_WATCH", kw.URL)
	own := filepath.Join(t.TempDir(), "my-watched")
	t.Setenv("KTON_TRACE_HASH", "@"+own)
	root, _, a := recordOnHere(t)
	if len(posted) == 0 || posted[0] != root {
		t.Fatalf("ktonwatch was told %v", posted)
	}
	if !hashFileHolds(t, own, root) || !strings.Contains(a.Watched, "through ktonwatch at "+kw.URL) || !strings.Contains(a.Watched, "so that one too") {
		t.Errorf("the shim's own file %s; answer %q", own, a.Watched)
	}

	// KTON_TRACE_HASH naming folders: the shim's list is that setting, nothing is written
	t.Setenv("KTON_TRACE_HASH", "/some/folder")
	posted = nil
	if a := recordOnJSON(t); !strings.Contains(a.Watched, "the shim hashes as set") || len(posted) != 0 {
		t.Errorf("explicit folders: %+v, posted %v", a, posted)
	}
}
