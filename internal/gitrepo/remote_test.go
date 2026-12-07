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
