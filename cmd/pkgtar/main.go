// Command pkgtar packs each sealed package folder (packages/<name>@<n>/) into a gzipped tarball, for
// release.yml and for anyone checking a release's package assets against a checkout:
//
//	go run ./cmd/pkgtar -o DIR [packages]
//
// It writes DIR/package-<name>-<n>.tar.gz for every folder <name>@<n> directly in the packages folder (by
// default ./packages), and prints each file it wrote. A tarball holds the folder itself, so extracting it
// gives <name>@<n>/, the folder `cockpit install` takes. The asset name has no '@': GitHub renames an asset
// whose name holds one, and the SHA256SUMS line would then name a file the release does not have.
//
// The bytes depend on the folder's contents only, so a tarball built from the same tag is the same file
// everywhere: entries in lexical order, every time stamp zero, owner and group 0 with no names, mode 0755
// for folders and 0644 for files, and a gzip header with no name and no time. Anything but folders and
// regular files (a symlink, a device) is refused rather than packed.
package main

import (
	"archive/tar"
	"compress/gzip"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"time"
)

// sealedFolder is a sealed build's folder name: <name>@<revision label>.
var sealedFolder = regexp.MustCompile(`^([a-z0-9][a-z0-9-]*)@([0-9]+)$`)

func main() {
	out, src, err := args(os.Args[1:])
	if err != nil {
		fmt.Fprintln(os.Stderr, "pkgtar:", err)
		os.Exit(2)
	}
	files, err := packAll(src, out)
	for _, f := range files {
		fmt.Println(f)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "pkgtar:", err)
		os.Exit(1)
	}
}

func args(a []string) (out, src string, err error) {
	fs := flag.NewFlagSet("pkgtar", flag.ContinueOnError)
	fs.StringVar(&out, "o", "", "the folder to write the tarballs to")
	if err := fs.Parse(a); err != nil {
		return "", "", err
	}
	src = "packages"
	switch fs.NArg() {
	case 0:
	case 1:
		src = fs.Arg(0)
	default:
		out = ""
	}
	if out == "" {
		return "", "", errors.New("usage: pkgtar -o DIR [packages]")
	}
	return out, src, nil
}

// assetName is the tarball's file name for a sealed folder <name>@<n>.
func assetName(folder string) (string, bool) {
	m := sealedFolder.FindStringSubmatch(folder)
	if m == nil {
		return "", false
	}
	return "package-" + m[1] + "-" + m[2] + ".tar.gz", true
}

// packAll packs every sealed folder directly in src into out and returns the paths it wrote, in order.
// A src without one is an error: a release with no package assets would go unnoticed.
func packAll(src, out string) ([]string, error) {
	ents, err := os.ReadDir(src)
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(out, 0o755); err != nil {
		return nil, err
	}
	var wrote []string
	for _, e := range ents { // ReadDir sorts by name
		name, ok := assetName(e.Name())
		if !ok || !e.IsDir() {
			continue
		}
		to := filepath.Join(out, name)
		if err := packFile(filepath.Join(src, e.Name()), to); err != nil {
			return wrote, fmt.Errorf("%s: %w", e.Name(), err)
		}
		wrote = append(wrote, to)
	}
	if len(wrote) == 0 {
		return nil, fmt.Errorf("%s holds no sealed package folder (<name>@<n>)", src)
	}
	return wrote, nil
}

func packFile(dir, to string) (err error) {
	f, err := os.Create(to)
	if err != nil {
		return err
	}
	defer func() {
		if cerr := f.Close(); err == nil {
			err = cerr
		}
		if err != nil {
			os.Remove(to)
		}
	}()
	return pack(dir, f)
}

// pack writes the folder dir, under its own base name, to w as a gzipped tarball whose bytes depend on
// the names and contents below dir only.
func pack(dir string, w io.Writer) error {
	gz, err := gzip.NewWriterLevel(w, gzip.BestCompression)
	if err != nil {
		return err
	}
	gz.Header = gzip.Header{OS: 255} // no name, no time; 255 is "unknown", whatever builds it
	tw := tar.NewWriter(gz)
	root := filepath.Base(dir)
	var paths []string
	err = filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		paths = append(paths, p)
		return nil
	})
	if err != nil {
		return err
	}
	slices.Sort(paths) // WalkDir is lexical already; sorted again so the order is this file's, not its
	for _, p := range paths {
		rel, err := filepath.Rel(dir, p)
		if err != nil {
			return err
		}
		name := path.Join(root, filepath.ToSlash(rel))
		fi, err := os.Lstat(p)
		if err != nil {
			return err
		}
		hdr := &tar.Header{Name: name, ModTime: time.Unix(0, 0), Format: tar.FormatUSTAR}
		switch {
		case fi.IsDir():
			hdr.Typeflag, hdr.Name, hdr.Mode = tar.TypeDir, name+"/", 0o755
		case fi.Mode().IsRegular():
			hdr.Typeflag, hdr.Mode, hdr.Size = tar.TypeReg, 0o644, fi.Size()
		default:
			return fmt.Errorf("%s is neither a folder nor a regular file (%v); a package is packed from files only", p, fi.Mode().Type())
		}
		if err := tw.WriteHeader(hdr); err != nil {
			return fmt.Errorf("%s: %w", name, err)
		}
		if hdr.Typeflag == tar.TypeReg {
			if err := copyFile(tw, p, fi.Size()); err != nil {
				return err
			}
		}
	}
	if err := tw.Close(); err != nil {
		return err
	}
	return gz.Close()
}

func copyFile(w io.Writer, p string, size int64) error {
	f, err := os.Open(p)
	if err != nil {
		return err
	}
	defer f.Close()
	n, err := io.Copy(w, f)
	if err == nil && n != size {
		err = fmt.Errorf("%s changed size while it was packed", p)
	}
	return err
}
