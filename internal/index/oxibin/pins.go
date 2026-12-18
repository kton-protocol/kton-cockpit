// Package oxibin is the Oxigraph server binary the index daemon runs as a process (MH 18.12.: "pinned Oxigraph from
// the release asset, else upstream, one compiled-in sha256 list; daemon as a process"). It holds the one list of
// pins, places a binary that matches its pin in the machine's cache (Install), and says where an installed one is
// (Installed).
//
// The pins are for traceability, not a guard: they say which bytes the daemon runs, and they are the same bytes
// however the binary arrived (the cockpit's release asset, upstream's release, a file given with --from).
// release.yml mirrors the same list (cmd/oxipins), so a release asset and this code never disagree.
//
// It imports nothing of the cockpit: cmd/oxipins and the configuration read it without the index.
package oxibin

import (
	"fmt"
	"runtime"
	"slices"
	"sort"
	"strings"
)

// Version is the Oxigraph release the daemon runs. --timeout-s, which the daemon is started with (the index's
// MaxQueryTimeout, SPEC §9.9), needs 0.5.11 at least.
const Version = "0.5.11"

// UpstreamRelease is upstream's release page the pins were read from: each asset's sha256 is the digest GitHub
// lists for it there (gh api repos/oxigraph/oxigraph/releases/tags/v0.5.11), and was checked against the
// downloaded bytes when the pins were written.
const UpstreamRelease = "https://github.com/oxigraph/oxigraph/releases/tag/v" + Version

// upstreamBase is where upstream's assets are downloaded from. A variable for a test only.
var upstreamBase = "https://github.com/oxigraph/oxigraph/releases/download/v" + Version + "/"

// Pin is the Oxigraph server binary of one platform: upstream's asset name and its sha256.
type Pin struct {
	OS       string `json:"os"`   // GOOS
	Arch     string `json:"arch"` // GOARCH
	Upstream string `json:"upstream"`
	SHA256   string `json:"sha256"`
}

// pins are the binaries of every platform a cockpit is released for (cockpit/buildgen/catalog.json's platforms):
// the one list (All). A variable for a test only.
var pins = []Pin{
	{OS: "linux", Arch: "amd64", Upstream: "oxigraph_v0.5.11_x86_64_linux_gnu", SHA256: "66df9e704fbd26cd943757c8c62698505a1193954f86651bb0bb4abf941a917b"},
	{OS: "linux", Arch: "arm64", Upstream: "oxigraph_v0.5.11_aarch64_linux_gnu", SHA256: "5c7531ff3dcb34772a857559f99a46729f9a50968199caaf3c0c9f1f4d9f6ab7"},
	{OS: "darwin", Arch: "amd64", Upstream: "oxigraph_v0.5.11_x86_64_apple", SHA256: "2bc244f4f537f932b63a827d4de78acf7084fe82a744f7463b934a513cb5016d"},
	{OS: "darwin", Arch: "arm64", Upstream: "oxigraph_v0.5.11_aarch64_apple", SHA256: "135c409a234d5f770f03e281c672c5c8ff17cb84573db41a7c178c33af0193ea"},
	{OS: "windows", Arch: "amd64", Upstream: "oxigraph_v0.5.11_x86_64_windows_msvc.exe", SHA256: "b067013a4d4202031199e56c5ef5cf91a3644824db554aabff8e1980ab38ede5"},
}

// Licence is one of upstream's licence files at the release's tag, which go beside a mirrored binary (Oxigraph is
// MIT OR Apache-2.0; the RocksDB it links is GPL-2.0 OR Apache-2.0).
type Licence struct {
	Name   string `json:"name"`
	URL    string `json:"url"`
	SHA256 string `json:"sha256"`
}

// licences are upstream's licence files at v0.5.11 (Licences).
var licences = []Licence{
	{Name: "LICENSE-APACHE", URL: "https://raw.githubusercontent.com/oxigraph/oxigraph/v" + Version + "/LICENSE-APACHE", SHA256: "a60eea817514531668d7e00765731449fe14d059d3249e0bc93b36de45f759f2"},
	{Name: "LICENSE-MIT", URL: "https://raw.githubusercontent.com/oxigraph/oxigraph/v" + Version + "/LICENSE-MIT", SHA256: "1f4f6736adc52ebfda18bb84947e0ef492bd86a408c0e83872efb75ed5e02838"},
}

// All are the pins, one per platform.
func All() []Pin { return slices.Clone(pins) }

// Licences are upstream's licence files at the pinned release.
func Licences() []Licence { return slices.Clone(licences) }

// Asset is the name a cockpit release gives the licence file beside the binaries: oxigraph-<version>-<name>.
func (l Licence) Asset() string { return "oxigraph-" + Version + "-" + l.Name }

// Asset is the name of the pin's binary as a cockpit release carries it: oxigraph-<version>-<os>-<arch>, .exe on
// Windows.
func (p Pin) Asset() string {
	name := "oxigraph-" + Version + "-" + p.OS + "-" + p.Arch
	if p.OS == "windows" {
		name += ".exe"
	}
	return name
}

// URL is where upstream serves the pin's binary.
func (p Pin) URL() string { return upstreamBase + p.Upstream }

// ID is how a daemon started from the pin's binary is named in its lock (daemon.json's image): the version and the
// binary's sha256, so two cockpits agree on one daemon exactly when they run the same bytes.
func (p Pin) ID() string { return "oxigraph-" + Version + "@sha256:" + p.SHA256 }

// UnknownPlatformError says no binary is pinned for a platform, and what to do instead.
type UnknownPlatformError struct{ OS, Arch string }

func (e *UnknownPlatformError) Error() string {
	var have []string
	for _, p := range pins {
		have = append(have, p.OS+"/"+p.Arch)
	}
	sort.Strings(have)
	return fmt.Sprintf("no Oxigraph %s binary is pinned for %s/%s (pinned: %s): run an Oxigraph server yourself and "+
		"set index.url, or use a container (query.image); docs/sparql.md, \"Where it runs\"",
		Version, e.OS, e.Arch, strings.Join(have, ", "))
}

// For is the pin of the platform goos/goarch.
func For(goos, goarch string) (Pin, error) {
	for _, p := range pins {
		if p.OS == goos && p.Arch == goarch {
			return p, nil
		}
	}
	return Pin{}, &UnknownPlatformError{OS: goos, Arch: goarch}
}

// Here is the pin of the platform this binary runs on.
func Here() (Pin, error) { return For(runtime.GOOS, runtime.GOARCH) }
