package gitrepo

import "testing"

// SPEC §5.2 (ADR-027): two remotes are the same repository when host and path agree, whatever the
// transport, user or password; the port is part of the host, and a different path is another
// repository (Bitbucket Server's /scm/ included).
func TestSameRemote(t *testing.T) {
	for _, tc := range []struct {
		a, b string
		same bool
	}{
		{"git@bitbucket.org:org/repo.git", "https://bitbucket.org/org/repo", true},
		{"git@bitbucket.org:org/repo.git", "ssh://git@bitbucket.org/org/repo.git", true},
		{"https://me:secret@Example.org/org/repo.git/", "https://example.org/org/repo", true},
		{"git@bitbucket.org:org/repo.git", "git@bitbucket.org:org/other.git", false},
		{"git@bitbucket.org:org/repo.git", "git@github.com:org/repo.git", false},
		{"ssh://git@host:7999/proj/repo.git", "https://host/proj/repo.git", false},
		{"ssh://git@host:7999/proj/repo.git", "https://host/scm/proj/repo.git", false},
		{"/srv/x.git", "file:///srv/x.git", true},
		{"/srv/x.git", "/srv/y.git", false},
		{"../x.git", "/srv/x.git", true},
	} {
		if got := SameRemote(tc.a, tc.b, "/srv/work"); got != tc.same {
			t.Errorf("SameRemote(%q, %q) = %v, want %v (keys %s, %s)", tc.a, tc.b, got, tc.same,
				RemoteKey(tc.a, "/srv/work"), RemoteKey(tc.b, "/srv/work"))
		}
	}
}

func TestRemoteURL_NeverCarriesAPassword(t *testing.T) {
	for in, want := range map[string]string{
		"https://me:secret@example.org/r.git": "https://example.org/r.git",
		"git@bitbucket.org:org/repo.git":      "ssh://git@bitbucket.org/org/repo.git",
		"ssh://git:pw@host:7999/p/r.git":      "ssh://git@host:7999/p/r.git",
	} {
		if got := RemoteURL(in, "/"); got != want {
			t.Errorf("RemoteURL(%q) = %q, want %q", in, got, want)
		}
	}
}

// SPEC §5.2, §9.8: only a remote on github.com itself is GitHub: a host that contains the name, a port,
// or a path that mentions github.com elsewhere is not (kton-review F1 on #420).
func TestGitHubOwnerRepo_OnlyOnGitHubItself(t *testing.T) {
	for _, u := range []string{"https://github.com/o/r.git", "https://github.com/o/r", "git@github.com:o/r.git",
		"ssh://git@github.com/o/r.git", "https://user@GitHub.com/o/r/"} {
		if o, n, ok := GitHubOwnerRepo(u); !ok || o != "o" || n != "r" {
			t.Errorf("%s: got %q %q %v, want o r true", u, o, n, ok)
		}
	}
	for _, u := range []string{"https://notgithub.com/o/r.git", "https://code.example/mirrors/github.com/o/r.git",
		"git@my-github.com:o/r.git", "https://github.com.evil/o/r.git", "https://github.com:8443/o/r.git",
		"https://github.com/o/r/extra.git", "https://github.com/o", "/srv/github.com/o/r.git", "file:///srv/github.com/o/r.git"} {
		if o, n, ok := GitHubOwnerRepo(u); ok {
			t.Errorf("%s: read as GitHub %s/%s", u, o, n)
		}
	}
}
