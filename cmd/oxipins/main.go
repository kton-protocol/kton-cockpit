// Command oxipins prints and checks the pinned Oxigraph binaries (internal/index/oxibin), so release.yml and the
// cockpit use one list:
//
//	go run ./cmd/oxipins print          one line per pin: os, arch, the release asset name, sha256, upstream's URL
//	go run ./cmd/oxipins fetch -o DIR   download every pinned binary and upstream's licence files, check each against
//	                                    its pin, and write them under the release's asset names
//	go run ./cmd/oxipins verify DIR     check every release asset of the pins in DIR (binaries and licence files)
//
// fetch writes nothing it has not checked: a file whose sha256 is not its pin's is refused and the command fails, so a
// release never carries bytes other than those the cockpit's `index install` accepts. It prints each file it wrote.
// Network access is Go's own HTTP client.
package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"time"

	"github.com/kton-protocol/kton-cockpit/internal/index/oxibin"
)

// file is one release asset of the pins: its name, its sha256, where upstream serves it, and whether it is a binary.
type file struct {
	Asset, SHA256, URL string
	binary             bool
}

// files are the release assets of the pins: each binary, then each licence file.
func files() []file {
	var out []file
	for _, p := range oxibin.All() {
		out = append(out, file{Asset: p.Asset(), SHA256: p.SHA256, URL: p.URL(), binary: true})
	}
	for _, l := range oxibin.Licences() {
		out = append(out, file{Asset: l.Asset(), SHA256: l.SHA256, URL: l.URL})
	}
	return out
}

func main() {
	if err := run(os.Args[1:], os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, "oxipins:", err)
		os.Exit(1)
	}
}

const usage = "usage: oxipins print | fetch -o DIR | verify DIR"

func run(args []string, out io.Writer) error {
	if len(args) == 0 {
		return errors.New(usage)
	}
	switch args[0] {
	case "print":
		if len(args) != 1 {
			return errors.New(usage)
		}
		fmt.Fprintf(out, "# Oxigraph %s, from %s\n", oxibin.Version, oxibin.UpstreamRelease)
		for _, p := range oxibin.All() {
			fmt.Fprintf(out, "%s\t%s\t%s\t%s\t%s\n", p.OS, p.Arch, p.Asset(), p.SHA256, p.URL())
		}
		for _, l := range oxibin.Licences() {
			fmt.Fprintf(out, "-\t-\t%s\t%s\t%s\n", l.Asset(), l.SHA256, l.URL)
		}
		return nil
	case "fetch":
		fs := flag.NewFlagSet("fetch", flag.ContinueOnError)
		dir := fs.String("o", "", "the folder to write the assets to")
		if err := fs.Parse(args[1:]); err != nil || *dir == "" || fs.NArg() != 0 {
			return errors.New(usage)
		}
		if err := os.MkdirAll(*dir, 0o755); err != nil {
			return err
		}
		client := &http.Client{Timeout: 10 * time.Minute}
		for _, f := range files() {
			if err := fetch(context.Background(), client, f, *dir); err != nil {
				return err
			}
			fmt.Fprintln(out, filepath.Join(*dir, f.Asset))
		}
		return nil
	case "verify":
		if len(args) != 2 {
			return errors.New(usage)
		}
		return verify(args[1], files(), out)
	}
	return errors.New(usage)
}

// fetch downloads f.URL into dir/f.Asset, written only when its sha256 is f's.
func fetch(ctx context.Context, client *http.Client, f file, dir string) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, f.URL, nil)
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", "kton-cockpit-release")
	resp, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("%s: %w", f.URL, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("%s: %s", f.URL, resp.Status)
	}
	tmp, err := os.CreateTemp(dir, ".oxipins-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	h := sha256.New()
	_, err = io.Copy(io.MultiWriter(tmp, h), io.LimitReader(resp.Body, 256<<20))
	if cerr := tmp.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return fmt.Errorf("%s: %w", f.URL, err)
	}
	if got := hex.EncodeToString(h.Sum(nil)); got != f.SHA256 {
		return fmt.Errorf("%s has sha256 %s, not the pinned %s: refused", f.URL, got, f.SHA256)
	}
	mode := os.FileMode(0o644)
	if f.binary {
		mode = 0o755
	}
	if err := os.Chmod(tmp.Name(), mode); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), filepath.Join(dir, f.Asset))
}

// verify checks that dir holds every file of fs with its pinned sha256.
func verify(dir string, fs []file, out io.Writer) error {
	var bad int
	for _, f := range fs {
		got, err := sum(filepath.Join(dir, f.Asset))
		switch {
		case err != nil:
			fmt.Fprintf(out, "%s: %v\n", f.Asset, err)
			bad++
		case got != f.SHA256:
			fmt.Fprintf(out, "%s: sha256 %s, pinned %s\n", f.Asset, got, f.SHA256)
			bad++
		default:
			fmt.Fprintf(out, "%s: OK\n", f.Asset)
		}
	}
	if bad > 0 {
		return fmt.Errorf("%d of %d file(s) are not the pinned ones", bad, len(fs))
	}
	return nil
}

func sum(name string) (string, error) {
	f, err := os.Open(name)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}
