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
	ntemplate "kton.dev/nekton/template"
	"kton.dev/plankton/blobstore"
	"kton.dev/plankton/core"
)

// installed is the template set a repository gets from the cockpit's skeleton: the located-at template (predicate
// https://kton.dev/v/located-at, field url) and one that describes no location.
func installed(t *testing.T) ntemplate.Set {
	t.Helper()
	raw := map[string][]byte{}
	for _, n := range []string{"located-at", "describes"} {
		b, err := os.ReadFile(filepath.Join("..", "cli", "skeleton", "templates", n+".json"))
		if err != nil {
			t.Fatal(err)
		}
		raw[n] = b
	}
	set, err := ntemplate.New(raw, nil)
	if err != nil {
		t.Fatal(err)
	}
	return set
}

// locate signs a located-at claim about hash at uri with priv, as say builds it from the installed template, and
// adds it to the registry in dir.
func locate(t *testing.T, dir, hash, uri string, priv ed25519.PrivateKey) {
	t.Helper()
	spec, err := installed(t).Spec("located-at", hash, map[string]string{"server": "mirror", "step": "s", "url": uri}, nil)
	if err != nil {
		t.Fatal(err)
	}
	spec.By, spec.When = "CN=mirror", "2026-12-17T00:00:00Z"
	env, _, err := claim.SignWith(spec, priv)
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
// the cockpit's registry, blob store and installed located-at template: a located-at claim nobody trusted is listed and never opened; one a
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
	kinds := locationTemplates(installed(t))

	// No trust policy: listed, nothing opened.
	res, err := fetch(ctx, ndir, bdir, kinds, Request{Hash: strings.TrimPrefix(hash, "sha256:"), AllowLocal: true})
	if err == nil || !strings.Contains(err.Error(), "--trust-keys") {
		t.Fatalf("without --trust-keys: %v", err)
	}
	if len(res.Locations) != 3 || len(hits) != 0 {
		t.Fatalf("without --trust-keys: %d locations listed, %d requests made", len(res.Locations), len(hits))
	}
	// An empty trust policy is refused as one.
	if _, err := fetch(ctx, ndir, bdir, kinds, Request{Hash: hash, TrustKeys: trustDir(t), AllowLocal: true}); err == nil {
		t.Fatal("an empty --trust-keys was accepted")
	}

	// The stranger's location is never requested; the mirror's wrong bytes are passed over; the right ones pinned.
	res, err = fetch(ctx, ndir, bdir, kinds, Request{Hash: hash, TrustKeys: trustDir(t, mirrorPub), AllowLocal: true})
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
	if _, err := fetch(ctx, ndir, t.TempDir(), kinds, Request{Hash: hash, TrustKeys: trustDir(t, mirrorPub)}); err == nil {
		t.Fatal("a loopback location was fetched without --allow-local")
	}
	if len(hits) != 0 {
		t.Fatalf("%d requests reached loopback without --allow-local", len(hits))
	}
}

// TestFetch_TheLocationPredicateComesFromTheInstalledTemplates: the cockpit builds in no location term
// (PRINCIPLES.md 4). Every installed template with a url field describes a location under its own predicate;
// a template without one does not; a claim whose predicate no installed template describes - kton's
// dcat:downloadURL among them - is not read as a location.
func TestFetch_TheLocationPredicateComesFromTheInstalledTemplates(t *testing.T) {
	mirror := []byte(`{"name": "mirrored-at", "predicate": "https://example.org/v/mirrored-at", "fields": {"url": {"type": "string"}}}`)
	set, err := ntemplate.New(map[string][]byte{"mirrored-at": mirror, "describes": []byte(`{"name": "describes", "predicate": "http://purl.org/dc/terms/description", "fields": {"value": {}}}`)}, nil)
	if err != nil {
		t.Fatal(err)
	}
	kinds := locationTemplates(installed(t))
	kinds = append(kinds, locationTemplates(set)...)
	if len(kinds) != 2 || kinds[0].Predicate != "https://kton.dev/v/located-at" || kinds[1].Predicate != "https://example.org/v/mirrored-at" {
		t.Fatalf("location templates: %+v", kinds)
	}
	none, _ := ntemplate.New(map[string][]byte{"describes": []byte(`{"name": "describes", "predicate": "http://purl.org/dc/terms/description", "fields": {"value": {}}}`)}, nil)
	if got := locationTemplates(none); len(got) != 0 {
		t.Fatalf("a template without a url field was read as a location: %+v", got)
	}

	content := []byte("bytes")
	hash := core.HashBytes(content)
	ndir := filepath.Join(t.TempDir(), "nekton")
	pub, priv, _ := ed25519.GenerateKey(rand.Reader)
	other, _, err := claim.SignWith(claim.Spec{Subject: []claim.SubjectSpec{{Hash: hash}}, Predicate: "http://www.w3.org/ns/dcat#downloadURL",
		Object: map[string]any{"uri": "https://example.org/x", "url": "https://example.org/x"}, By: "CN=t", When: "2026-12-17T00:00:00Z"}, priv)
	if err != nil {
		t.Fatal(err)
	}
	r, err := nreg.Open(ndir)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := r.Add(other); err != nil {
		t.Fatal(err)
	}
	mspec, err := set.Spec("mirrored-at", hash, map[string]string{"url": "https://example.org/y"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	mspec.By, mspec.When = "CN=t", "2026-12-17T00:00:00Z"
	menv, _, err := claim.SignWith(mspec, priv)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := r.Add(menv); err != nil {
		t.Fatal(err)
	}
	reg, err := nreg.Open(ndir)
	if err != nil {
		t.Fatal(err)
	}
	locs := locatedAt(reg, hash, []ed25519.PublicKey{pub}, kinds)
	if len(locs) != 1 || locs[0].URI != "https://example.org/y" || locs[0].Template != "mirrored-at" || locs[0].Signer == "" {
		t.Fatalf("locations: %+v", locs)
	}
}
