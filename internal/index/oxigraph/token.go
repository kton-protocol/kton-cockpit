package oxigraph

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/kton-protocol/kton-cockpit/internal/nofollow"
)

// TokenFile is the bearer token of an index directory's daemon, beside daemon.json: 32 random bytes
// as hex, mode 0600. The daemon is started with it mounted read-only and, when its image enforces
// it (a guard that reads the file KTON_INDEX_TOKEN_FILE names), answers only requests that carry it; any
// local account could otherwise write the store over the loopback port and falsify an answer. The
// upstream Oxigraph image ignores it.
const TokenFile = "token"

const (
	tokenMount = "/run/kton-index/token"
	tokenEnv   = "KTON_INDEX_TOKEN_FILE"
)

// readToken reads dir's token file, refusing one that is a link or readable by anyone but its owner.
// The error names the file, never its content.
func readToken(dir string) (string, error) {
	path := filepath.Join(dir, TokenFile)
	f, err := nofollow.OpenFile(path, os.O_RDONLY, 0)
	if err != nil {
		return "", fmt.Errorf("index token %s: %w", path, err)
	}
	defer f.Close()
	fi, err := f.Stat()
	if err != nil {
		return "", fmt.Errorf("index token %s: %w", path, err)
	}
	if !fi.Mode().IsRegular() {
		return "", fmt.Errorf("index token %s is not a regular file", path)
	}
	if runtime.GOOS != "windows" && fi.Mode().Perm()&0o077 != 0 {
		return "", fmt.Errorf("index token %s has mode %04o: others could read it, so it is not used (mode 0600 only)", path, fi.Mode().Perm())
	}
	b, err := io.ReadAll(io.LimitReader(f, 4096))
	if err != nil {
		return "", fmt.Errorf("index token %s: %w", path, err)
	}
	t := strings.TrimSpace(string(b))
	if t == "" {
		return "", fmt.Errorf("index token %s is empty", path)
	}
	return t, nil
}

// ensureToken returns dir's token, creating the file when there is none. A file that cannot be used
// (a link, a mode wider than 0600, empty) is replaced, not trusted: it is called only on the start
// path, after the old daemon is removed, so the replaced token belongs to no running daemon, and the
// store, which holds no token, is untouched. Refusing would leave the index unusable until a person
// removed the file by hand.
func ensureToken(dir string) (string, error) {
	if t, err := readToken(dir); err == nil {
		return t, nil
	}
	path := filepath.Join(dir, TokenFile)
	if err := os.Remove(path); err != nil && !os.IsNotExist(err) { // a link is removed, not followed
		return "", fmt.Errorf("index token %s cannot be replaced: %w", path, err)
	}
	raw := make([]byte, 32)
	if _, err := rand.Read(raw); err != nil {
		return "", err
	}
	t := hex.EncodeToString(raw)
	f, err := nofollow.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return "", fmt.Errorf("index token %s cannot be created: %w", path, err)
	}
	if _, err := f.WriteString(t + "\n"); err != nil {
		f.Close()
		return "", fmt.Errorf("index token %s cannot be written: %w", path, err)
	}
	if err := f.Close(); err != nil {
		return "", fmt.Errorf("index token %s cannot be written: %w", path, err)
	}
	return t, nil
}

// fromLock is the daemon a lock describes, with the token it was started with. A lock without Token
// is a daemon an older cockpit started: it takes every request, so it is adopted as it is and sent no
// header. A lock with one whose file cannot be used gets the error back (the daemon is unreachable
// until it is started again).
func fromLock(l lock, dir string) (*Daemon, error) {
	d := &Daemon{URL: l.URL, Dir: dir}
	if !l.Token {
		return d, nil
	}
	t, err := readToken(dir)
	d.token = t
	return d, err
}

// urlToken is the token a person left for the daemon index.url names, in that URL's bookkeeping
// directory; none is created, and none is the usual case.
func urlToken(dir string) string {
	if dir == "" {
		return ""
	}
	t, _ := readToken(dir)
	return t
}

// newRequest is the one place a request to the daemon is made, so none goes out without the token.
func (d *Daemon) newRequest(ctx context.Context, method, path, contentType string, body io.Reader) (*http.Request, error) {
	req, err := http.NewRequestWithContext(ctx, method, d.URL+path, body)
	if err != nil {
		return nil, err
	}
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	if d.token != "" {
		req.Header.Set("Authorization", "Bearer "+d.token)
	}
	return req, nil
}

// refusesWithoutToken asks the daemon one query without the header and says whether it was refused
// (401 or 403): whether the image enforces the token, not merely whether one was handed to it. It is
// the only request that goes out bare, on purpose, and so does not use newRequest.
func (d *Daemon) refusesWithoutToken(ctx context.Context) bool {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, d.URL+"/query?query="+url.QueryEscape("ASK {}"), nil)
	if err != nil {
		return false
	}
	resp, err := (&http.Client{Timeout: 10 * time.Second}).Do(req)
	if err != nil {
		return false
	}
	resp.Body.Close()
	return resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden
}

// UnguardedNote is what doctor says of the machine's daemon when it was started with a token but its
// image ignores it ("" otherwise, and for a daemon started before the check).
func UnguardedNote() string {
	dir, err := Dir()
	if err != nil {
		return ""
	}
	if l, ok := readLock(dir); ok && l.Token && l.Guarded != nil && !*l.Guarded {
		return "index unguarded (its image ignores the token)"
	}
	return ""
}
