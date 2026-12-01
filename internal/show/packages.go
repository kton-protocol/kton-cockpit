package show

import (
	"net/http"

	"github.com/kton-protocol/kton-cockpit/internal/config"
)

// PackageKey is a build key that signed admitted packages: the key that signed their records, which
// install --allow takes in. It is a label, not trust: the ring (keys.json) stays the configured tiers
// only (ADR-016 L2), and a viewer shows a record signed by such a key as "an admitted package's", a
// third state beside trusted and unknown (userinterface's graph@1). One author's key may sign several
// packages, so it lists them all (kton-review K2 on #167).
type PackageKey struct {
	// Key is the public key in hex, so a viewer can re-check what it signed: the key the packages'
	// seals verify under.
	Key      string        `json:"key"`
	Packages []PackageInfo `json:"packages"`
}

// PackageInfo is one admitted package a build key signed.
type PackageInfo struct {
	Package string `json:"package"` // the package's name
	ID      string `json:"id"`      // the package id
	Dir     string `json:"dir"`
}

// Packages maps each key an admitted package's seal verifies under to the package, and names the collisions
// it left out. The packages module sets it; without it no build key is labelled and nothing collides.
var Packages = func(*config.Config) (labels map[string]PackageKey, collisions []string, err error) {
	return map[string]PackageKey{}, nil, nil
}

func (s *Server) servePackages(w http.ResponseWriter, _ *http.Request) {
	p, _, err := Packages(s.cfg)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	writeJSON(w, p)
}
