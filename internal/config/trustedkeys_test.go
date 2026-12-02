package config

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"kton.dev/plankton/core"

	"github.com/kton-protocol/kton-cockpit/internal/filestamp"
)

// settleNow lets a test count cache hits on files it has just written.
func settleNow(t testing.TB) {
	old := filestamp.Settle
	filestamp.Settle = 0
	t.Cleanup(func() { filestamp.Settle = old })
}

// A key file written moments ago is read on every call until it has settled: within the file system's
// tick a rewrite of the same size could keep its stamp.
func TestTrustedKeys_AFreshlyWrittenKeyIsNotKept(t *testing.T) {
	keys := filepath.Join(t.TempDir(), "keys")
	c := &Config{KeysDir: keys, Raw: Raw{Trust: Trust{Tiers: []string{"peers"}}}}
	h, _ := newPubHex(t)
	writeKey(t, filepath.Join(keys, "peers", "a.pub"), h)
	start := keyFileReads.Load()
	c.TrustedKeys()
	c.TrustedKeys()
	if n := keyFileReads.Load() - start; n != 2 {
		t.Fatalf("a key written just now was read %d times over two calls, want 2", n)
	}
}

func newPubHex(t *testing.T) (string, string) {
	t.Helper()
	pub, _, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	return hex.EncodeToString(pub), core.KeyIDHex(pub)
}

func writeKey(t *testing.T, p, body string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(body+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
}

func keyIDsOf(ks []TrustedKey) map[string]string {
	out := map[string]string{}
	for _, k := range ks {
		out[filepath.Base(k.Path)] = k.KeyID
	}
	return out
}

// The tier keys are read once however many consumers ask for them, and read again as soon as a key is
// added, removed or rewritten — by this process or another (scale test 02.12., finding 11: they were read
// three times per ask). A rewrite that keeps size and modification time is seen too, through the change
// time, where the system keeps one.
func TestTrustedKeys_ReadOnceAndAgainAfterAnyChange(t *testing.T) {
	settleNow(t)
	keys := filepath.Join(t.TempDir(), "keys")
	c := &Config{KeysDir: keys, Raw: Raw{Trust: Trust{Tiers: []string{"self", "peers"}}}}
	aHex, aID := newPubHex(t)
	bHex, bID := newPubHex(t)
	writeKey(t, filepath.Join(keys, "self", "a.pub"), aHex)
	writeKey(t, filepath.Join(keys, "peers", "b.pub"), bHex)

	reads := func() int64 { return keyFileReads.Load() }
	start := reads()
	got := c.TrustedKeys()
	if len(got) != 2 || got[0].Tier != "self" || got[0].KeyID != aID || got[1].Tier != "peers" || got[1].KeyID != bID {
		t.Fatalf("TrustedKeys: %+v", got)
	}
	for i := 0; i < 5; i++ {
		c.TrustedKeys()
		(&Config{KeysDir: keys, Raw: c.Raw}).TrustedKeys() // another call's configuration, same folders
	}
	if n := reads() - start; n != 2 {
		t.Fatalf("two key files read %d times over eleven calls, want 2", n)
	}

	// Added.
	cHex, cID := newPubHex(t)
	writeKey(t, filepath.Join(keys, "peers", "c.pub"), cHex)
	if ids := keyIDsOf(c.TrustedKeysOf("peers")); ids["c.pub"] != cID || ids["b.pub"] != bID {
		t.Fatalf("after adding c.pub: %v", ids)
	}
	// Removed.
	if err := os.Remove(filepath.Join(keys, "peers", "b.pub")); err != nil {
		t.Fatal(err)
	}
	if ids := keyIDsOf(c.TrustedKeysOf("peers")); len(ids) != 1 || ids["c.pub"] != cID {
		t.Fatalf("after removing b.pub: %v", ids)
	}
	// Rewritten with another key of the same size, the modification time put back.
	p := filepath.Join(keys, "self", "a.pub")
	fi, err := os.Stat(p)
	if err != nil {
		t.Fatal(err)
	}
	dHex, dID := newPubHex(t)
	time.Sleep(20 * time.Millisecond) // past the file system's tick, which filestamp.Settle guards in earnest
	writeKey(t, p, dHex)
	if err := os.Chtimes(p, fi.ModTime(), fi.ModTime()); err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS == "linux" || runtime.GOOS == "darwin" {
		if ids := keyIDsOf(c.TrustedKeysOf("self")); ids["a.pub"] != dID {
			t.Fatalf("a.pub rewritten in place (same size, same mtime): keyid %s, want the new %s", ids["a.pub"], dID)
		}
	}
	// Rewritten plainly.
	time.Sleep(10 * time.Millisecond)
	writeKey(t, p, aHex)
	if ids := keyIDsOf(c.TrustedKeysOf("self")); ids["a.pub"] != aID {
		t.Fatalf("a.pub rewritten: keyid %s, want %s", ids["a.pub"], aID)
	}
}

// A key file that does not parse is reported to each caller as before, and never kept: the fix is read
// on the next call even though nothing is cached for the broken state.
func TestTrustedKeys_ABrokenKeyIsReportedAndReadAgain(t *testing.T) {
	settleNow(t)
	keys := filepath.Join(t.TempDir(), "keys")
	c := &Config{KeysDir: keys, Raw: Raw{Trust: Trust{Tiers: []string{"peers"}}}}
	p := filepath.Join(keys, "peers", "x.pub")
	writeKey(t, p, "not a key")
	if got := c.TrustedKeys(); len(got) != 1 || got[0].ParseErr == nil || got[0].Pub != nil {
		t.Fatalf("a broken key: %+v", got)
	}
	start := keyFileReads.Load()
	c.TrustedKeys()
	if keyFileReads.Load() == start {
		t.Fatal("a tier holding a broken key was served from the cache")
	}
	h, id := newPubHex(t)
	writeKey(t, p, h)
	if got := c.TrustedKeys(); len(got) != 1 || got[0].KeyID != id || got[0].ParseErr != nil {
		t.Fatalf("after the fix: %+v", got)
	}
}

// BenchmarkTrustedKeys reads 200 trusted keys in two tiers (the scale test's order of magnitude): from
// the cache, and read afresh every time as before.
func BenchmarkTrustedKeys(b *testing.B) {
	settleNow(b)
	keys := filepath.Join(b.TempDir(), "keys")
	c := &Config{KeysDir: keys, Raw: Raw{Trust: Trust{Tiers: []string{"self", "peers"}}}}
	for i := 0; i < 200; i++ {
		pub, _, _ := ed25519.GenerateKey(rand.Reader)
		tier := "peers"
		if i == 0 {
			tier = "self"
		}
		p := filepath.Join(keys, tier, fmt.Sprintf("k%03d.pub", i))
		_ = os.MkdirAll(filepath.Dir(p), 0o755)
		_ = os.WriteFile(p, []byte(hex.EncodeToString(pub)+"\n"), 0o644)
	}
	for _, mode := range []string{"uncached", "cached"} {
		b.Run(mode, func(b *testing.B) {
			for i := 0; i < b.N; i++ {
				if mode == "uncached" {
					tierMu.Lock()
					clear(tierCache)
					tierMu.Unlock()
				}
				if n := len(c.TrustedKeys()); n != 200 {
					b.Fatalf("%d keys", n)
				}
			}
		})
	}
}
