package backend

import (
	"net/url"
	"path"
	"path/filepath"
	"regexp"
	"strings"
)

// TreeLocator is a Locator whose store is a tree of files that is copied as it is: git's working tree at a commit,
// which a clone, an archive and a folder published from either hold. Optional. LocateInTree gives a path's locator
// relative to the root of that tree (InTree), so a store copied or published elsewhere still names its files: the
// root is wherever the copy is, the directory that holds its .kton/. A Locate locator, absolute and pinned to a
// revision, is given beside it, not replaced: a reader tries every locator and keeps the bytes that hash to the
// record.
type TreeLocator interface {
	// LocateInTree gives the relative locator of a path persisted in rev, if there is one. No revision, no locator,
	// as for Locate: the tree holds the bytes only once they are persisted.
	LocateInTree(r Repo, rev Revision, path string) (uri string, ok bool)
}

// InTree is the locator of a repository-relative path relative to the repository's root: "./" and the path
// percent-encoded as a URL path. It is an RFC 3986 relative reference, which a reader resolves against the root of
// the store it read the locator from, as a browser resolves it against the URL of a published store. The "./" keeps
// a first segment holding a ':' from reading as a scheme, and sorts it before every absolute locator (a statement
// orders a file's locators), so a reader that takes the first one takes this.
func InTree(p string) string {
	return "./" + (&url.URL{Path: strings.TrimLeft(filepath.ToSlash(p), "/")}).EscapedPath()
}

// scheme is the start of an absolute URI (RFC 3986, section 3.1).
var scheme = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9+.-]*:`)

// IsInTree says whether uri is a relative locator: no scheme, no authority, not an absolute path. Readers accept
// both forms: a locator with a scheme is fetched as it is, one without is resolved against a store's root.
func IsInTree(uri string) bool {
	return uri != "" && !scheme.MatchString(uri) && !strings.HasPrefix(uri, "/") && !strings.HasPrefix(uri, `\`)
}

// ResolveInTree is the file a relative locator names under root: its path percent-decoded and cleaned, which must
// name a file inside root, by name (lexically: a symbolic link there is followed by whoever reads it). An absolute locator, one with a query or a fragment (no file in a tree has one), one that
// leaves root, and an empty root resolve to nothing (ok false). The bytes there are the record's only if they hash
// to it: the caller checks, as for every locator.
func ResolveInTree(root, uri string) (string, bool) {
	if root == "" || !IsInTree(uri) || strings.ContainsAny(uri, "?#") {
		return "", false
	}
	p, err := url.PathUnescape(uri)
	if err != nil {
		return "", false
	}
	c := filepath.FromSlash(path.Clean(p))
	if c == "." || !filepath.IsLocal(c) {
		return "", false
	}
	return filepath.Join(root, c), true
}

// FileURL is the file: URL of an absolute local path: how a relative locator resolved against a store on this
// machine is handed to whoever fetches it (FilePath reads it back).
func FileURL(abs string) string {
	p := filepath.ToSlash(abs)
	if !strings.HasPrefix(p, "/") {
		p = "/" + p // a Windows drive: file:///C:/…
	}
	return (&url.URL{Scheme: "file", Path: p}).String()
}

// FilePath is the local path a file: URL names, for a URL with no host or "localhost" (ok false otherwise).
func FilePath(uri string) (string, bool) {
	u, err := url.Parse(uri)
	if err != nil || u.Scheme != "file" || (u.Host != "" && u.Host != "localhost") || u.Path == "" ||
		u.RawQuery != "" || u.Fragment != "" {
		return "", false
	}
	p := u.Path
	if len(p) > 2 && p[0] == '/' && p[2] == ':' { // /C:/… is a Windows drive
		p = p[1:]
	}
	return filepath.FromSlash(p), true
}
