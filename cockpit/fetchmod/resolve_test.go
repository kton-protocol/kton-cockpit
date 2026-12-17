package fetchmod

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"kton.dev/nekton/claim"
	nreg "kton.dev/nekton/registry"
	"kton.dev/plankton/blobstore"
	"kton.dev/plankton/core"
)

// locate signs a located-at claim (dcat:downloadURL) about hash at uri with priv and adds it to the registry
// in dir.
func locate(t *testing.T, dir, hash, uri string, priv ed25519.PrivateKey) {
	t.Helper()
	env, _, err := claim.SignWith(claim.Spec{
		Subject: []claim.SubjectSpec{{Hash: hash}}, Predicate: LocatedAtTerm,
		Object: map[string]any{"uri": uri}, By: "CN=mirror", When: "2026-12-17T00:00:00Z",
	}, priv)
	if err != nil {
		t.Fatal(err)
	}
	r, err := nreg.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := r.Add(env); err != nil {
		t.Fatal(err)
	}
}

func trustDir(t *testing.T, pubs ...ed25519.PublicKey) string {
	t.Helper()
	d := t.TempDir()
	for i, p := range pubs {
		if err := os.WriteFile(filepath.Join(d, fmt.Sprintf("k%d.pub", i)), []byte(hex.EncodeToString(p)+"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return d
}

// TestFetch_OnlyATrustedSignersLocationIsOpenedAndOnlyMatchingBytesArePinned is kton fetch's whole path, through
// the cockpit's registry and blob store: a located-at claim nobody trusted is listed and never opened; one a
// trusted key signed is opened, and its bytes are pinned only when they hash to what was asked; a location whose
// bytes differ is passed over for the next.
func TestFetch_OnlyATrustedSignersLocationIsOpenedAndOnlyMatchingBytesArePinned(t *testing.T) {
	content := []byte("the bytes somebody said were there\n")
	hash := core.HashBytes(content)
	var hits []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits = append(hits, r.URL.Path)
		if r.URL.Path == "/wrong" {
			fmt.Fprint(w, "other bytes")
			return
		}
		w.Write(content)
	}))
	defer srv.Close()

	base := t.TempDir()
	ndir, bdir := filepath.Join(base, "nekton"), filepath.Join(base, "blobs")
	mirrorPub, mirrorPriv, _ := ed25519.GenerateKey(rand.Reader)
	_, strangerPriv, _ := ed25519.GenerateKey(rand.Reader)
	locate(t, ndir, hash, srv.URL+"/stranger", strangerPriv)
	locate(t, ndir, hash, srv.URL+"/wrong", mirrorPriv)
	locate(t, ndir, hash, srv.URL+"/right", mirrorPriv)
	ctx := context.Background()

	// No trust policy: listed, nothing opened.
	res, err := fetch(ctx, ndir, bdir, Request{Hash: strings.TrimPrefix(hash, "sha256:"), AllowLocal: true})
	if err == nil || !strings.Contains(err.Error(), "--trust-keys") {
		t.Fatalf("without --trust-keys: %v", err)
	}
	if len(res.Locations) != 3 || len(hits) != 0 {
		t.Fatalf("without --trust-keys: %d locations listed, %d requests made", len(res.Locations), len(hits))
	}
	// An empty trust policy is refused as one.
	if _, err := fetch(ctx, ndir, bdir, Request{Hash: hash, TrustKeys: trustDir(t), AllowLocal: true}); err == nil {
		t.Fatal("an empty --trust-keys was accepted")
	}

	// The stranger's location is never requested; the mirror's wrong bytes are passed over; the right ones pinned.
	res, err = fetch(ctx, ndir, bdir, Request{Hash: hash, TrustKeys: trustDir(t, mirrorPub), AllowLocal: true})
	if err != nil {
		t.Fatal(err)
	}
	if res.Verified != 2 || res.Pinned != srv.URL+"/right" || res.Bytes != len(content) {
		t.Fatalf("result: %+v", res)
	}
	for _, h := range hits {
		if h == "/stranger" {
			t.Fatal("a location no trusted key signed was requested")
		}
	}
	bs, err := blobstore.Open(bdir)
	if err != nil {
		t.Fatal(err)
	}
	if got, err := bs.Get(hash); err != nil || string(got) != string(content) {
		t.Fatalf("the bytes were not pinned: %v", err)
	}

	// Without --allow-local the same loopback locations are refused before any request.
	hits = nil
	if _, err := fetch(ctx, ndir, t.TempDir(), Request{Hash: hash, TrustKeys: trustDir(t, mirrorPub)}); err == nil {
		t.Fatal("a loopback location was fetched without --allow-local")
	}
	if len(hits) != 0 {
		t.Fatalf("%d requests reached loopback without --allow-local", len(hits))
	}
}
