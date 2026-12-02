package config

import (
	"crypto/ed25519"
	"os"
	"strings"
	"sync"
	"sync/atomic"

	"kton.dev/plankton/core"

	"github.com/kton-protocol/kton-cockpit/internal/dirfiles"
	"github.com/kton-protocol/kton-cockpit/internal/filestamp"
)

// TrustedKey is one key file of a trust tier, read and parsed. Its fields are shared between calls:
// a caller reads them and never changes them.
type TrustedKey struct {
	Path string // absolute
	Tier string
	// Hex is the file's content, trimmed; Pub and KeyID are its key, when it is one.
	Hex   string
	Pub   ed25519.PublicKey
	KeyID string
	// ReadErr says why the file could not be read, ParseErr why its content is not a public key; each
	// caller decides whether that is an error or a skip, as it did when it read the file itself.
	ReadErr  error
	ParseErr error
}

// TrustedKeys returns every key file of every configured tier, read and parsed: the tiers in the
// configuration's order, each tier's files sorted by path (the files TierKeys lists).
//
// The files are read once and kept while the tier's folder and its key files are unchanged (names,
// sizes, modification and change times; internal/filestamp): every consumer in one call — the
// verifier, the projection, the signer names — and every later call of a long-running process share
// one read, and a key added, removed or rewritten, by this process or another, is read afresh on the
// next call. A key file written within filestamp.Settle is read on every call until it has settled.
func (c *Config) TrustedKeys() []TrustedKey {
	var out []TrustedKey
	for _, tier := range c.Raw.Trust.Tiers {
		out = append(out, c.TrustedKeysOf(tier)...)
	}
	return out
}

// TrustedKeysOf is TrustedKeys for one tier, whether or not the configuration names it.
func (c *Config) TrustedKeysOf(tier string) []TrustedKey {
	keys := tierKeysCached(c.TierDir(tier))
	out := make([]TrustedKey, len(keys))
	for i, k := range keys {
		k.Tier = tier
		out[i] = k
	}
	return out
}

type tierEntry struct {
	stamp string
	keys  []TrustedKey // Tier unset: one folder can be read under more than one configuration
}

var (
	tierMu    sync.Mutex
	tierCache = map[string]tierEntry{}
	// keyFileReads counts the key files read from disk, for the tests that hold the cache to "once".
	keyFileReads atomic.Int64
)

// tierStamp fingerprints a tier folder's key files without reading them; ok is false when one of them
// cannot be stamped, has no change time (filestamp.File.Sound: Windows reads every time), or was written too recently for its stamp to show the next write
// (filestamp.Settled), and then nothing is cached.
func tierStamp(paths []string) (string, bool) {
	var b strings.Builder
	for _, p := range paths {
		st, err := filestamp.Stat(p)
		if err != nil || !st.Sound() || !st.Settled() {
			return "", false
		}
		b.WriteString(p)
		b.WriteByte(0)
		b.WriteString(st.String())
		b.WriteByte(0)
	}
	return b.String(), true
}

func tierKeysCached(dir string) []TrustedKey {
	paths, err := dirfiles.Named(dir, "", ".pub")
	if err != nil {
		return nil // as TierKeys: a folder that cannot be listed lists nothing
	}
	stamp, stampOK := tierStamp(paths)
	if stampOK {
		tierMu.Lock()
		e, hit := tierCache[dir]
		tierMu.Unlock()
		if hit && e.stamp == stamp {
			return e.keys
		}
	}
	keys := make([]TrustedKey, 0, len(paths))
	clean := true
	for _, p := range paths {
		k := TrustedKey{Path: p}
		keyFileReads.Add(1)
		b, err := os.ReadFile(p)
		if err != nil {
			k.ReadErr, clean = err, false
		} else {
			k.Hex = strings.TrimSpace(string(b))
			if pub, perr := core.ParsePublicKeyHex(k.Hex); perr != nil {
				k.ParseErr, clean = perr, false
			} else {
				k.Pub, k.KeyID = pub, core.KeyIDHex(pub)
			}
		}
		keys = append(keys, k)
	}
	// Only a folder whose every file read and parsed is kept: a failure is read again next time, so a
	// fix is seen even if it leaves the stamp as it was. And the stamp was taken BEFORE the reads, so
	// a file written in between makes the next call read again rather than serve bytes nobody stamped.
	if stampOK && clean {
		tierMu.Lock()
		tierCache[dir] = tierEntry{stamp: stamp, keys: keys}
		tierMu.Unlock()
	}
	return keys
}
