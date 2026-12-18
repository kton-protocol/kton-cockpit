// packvsix packs the recorder's Positron extension (recorder/positron, kton-recorder) into
// <out>/kton-recorder-<version>.vsix and prints the file's absolute path. No vsce and no node are needed.
//
//	go run ./cmd/packvsix               from recorder/: packs positron/ into .build/
//	go run ../cmd/packvsix .            from recorder/positron/ (CI, release)
//	go run ./cmd/packvsix -o DIR [EXT]  into DIR instead of EXT/../.build
//
// Install into Positron's WSL server:
//
//	~/.positron-server/bin/<commit>/bin/positron-server --install-extension .build/kton-recorder-<version>.vsix
//
// The same source gives the same bytes: every entry has a fixed date, fixed permissions and a fixed order, so
// a VSIX someone rebuilds from the commit is byte-identical to the one shipped (no file's mtime goes into it).
package main

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// files: the extension's own scripts, in the order they go into the zip; media/ follows, sorted by name.
// Tests (*.test.js) and the test stand-in for vscode (testvscode.js) stay out.
var files = []string{"package.json", "extension.js", "newrun.js", "reprolocal.js", "recorderverbs.js", "words.js",
	"storystate.js", "improvesignin.js", "externalurl.js", "tokenfile.js", "runsteps.js"}

const contentTypes = `<?xml version="1.0" encoding="utf-8"?>
<Types xmlns="http://schemas.openxmlformats.org/package/2006/content-types"><Default Extension=".json" ContentType="application/json"/><Default Extension=".js" ContentType="application/javascript"/><Default Extension=".vsixmanifest" ContentType="text/xml"/><Default Extension=".css" ContentType="text/css"/><Default Extension=".svg" ContentType="image/svg+xml"/></Types>`

const manifestFormat = `<?xml version="1.0" encoding="utf-8"?>
<PackageManifest Version="2.0.0" xmlns="http://schemas.microsoft.com/developer/vsx-schema/2011">
  <Metadata>
    <Identity Language="en-US" Id="%s" Version="%s" Publisher="%s" TargetPlatform="universal"/>
    <DisplayName>%s</DisplayName>
    <Description xml:space="preserve">%s</Description>
    <Properties>
      <Property Id="Microsoft.VisualStudio.Code.Engine" Value="%s"/>
      <Property Id="Microsoft.VisualStudio.Code.ExtensionKind" Value="workspace"/>
    </Properties>
  </Metadata>
  <Installation><InstallationTarget Id="Microsoft.VisualStudio.Code"/></Installation>
  <Dependencies/>
  <Assets><Asset Type="Microsoft.VisualStudio.Code.Manifest" Path="extension/package.json" Addressable="true"/></Assets>
</PackageManifest>`

type pkgJSON struct {
	Name        string `json:"name"`
	Version     string `json:"version"`
	Publisher   string `json:"publisher"`
	DisplayName string `json:"displayName"`
	Description string `json:"description"`
	Engines     struct {
		VSCode string `json:"vscode"`
	} `json:"engines"`
}

func main() {
	out := flag.String("o", "", "the directory the .vsix goes to (default: the extension's ../.build)")
	flag.Usage = func() {
		fmt.Fprintln(flag.CommandLine.Output(), "usage: packvsix [-o DIR] [EXTENSION_DIR]   (default EXTENSION_DIR: positron)")
		flag.PrintDefaults()
	}
	flag.Parse()
	dir := "positron"
	switch flag.NArg() {
	case 0:
	case 1:
		dir = flag.Arg(0)
	default:
		flag.Usage()
		os.Exit(2)
	}
	if *out == "" {
		*out = filepath.Join(dir, "..", ".build")
	}
	path, err := pack(dir, *out)
	if err != nil {
		fmt.Fprintln(os.Stderr, "packvsix:", err)
		os.Exit(1)
	}
	fmt.Println(path)
}

// pack writes outDir/<name>-<version>.vsix from the extension in dir and returns its absolute path.
func pack(dir, outDir string) (string, error) {
	raw, err := os.ReadFile(filepath.Join(dir, "package.json"))
	if err != nil {
		return "", err
	}
	var p pkgJSON
	if err := json.Unmarshal(raw, &p); err != nil {
		return "", fmt.Errorf("package.json: %w", err)
	}
	if p.Name == "" || p.Version == "" || p.Publisher == "" {
		return "", fmt.Errorf("package.json: name, version and publisher are needed")
	}
	media, err := os.ReadDir(filepath.Join(dir, "media"))
	if err != nil {
		return "", err
	}
	names := make([]string, 0, len(media))
	for _, e := range media {
		if !e.IsDir() {
			names = append(names, e.Name())
		}
	}
	sort.Strings(names)

	var buf bytes.Buffer
	z := zip.NewWriter(&buf)
	add := func(name string, data []byte) error {
		h := &zip.FileHeader{Name: name, Method: zip.Deflate}
		// 1980-01-01 00:00:00 in MS-DOS form, set directly: a Modified time would add an extended-time field.
		h.ModifiedDate = 1<<5 | 1
		h.ModifiedTime = 0
		// rw-r--r-- from a Unix system, with no file-type bits, as pack.py wrote it.
		h.CreatorVersion = 3 << 8
		h.ExternalAttrs = 0o644 << 16
		w, err := z.CreateHeader(h)
		if err != nil {
			return err
		}
		_, err = w.Write(data)
		return err
	}
	// & < > and " only: the values sit in text and in double-quoted attributes, and an apostrophe stays as it is.
	esc := strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;", `"`, "&quot;").Replace
	manifest := fmt.Sprintf(manifestFormat, esc(p.Name), esc(p.Version), esc(p.Publisher), esc(p.DisplayName),
		esc(p.Description), esc(p.Engines.VSCode))
	if err := add("[Content_Types].xml", []byte(contentTypes)); err != nil {
		return "", err
	}
	if err := add("extension.vsixmanifest", []byte(manifest)); err != nil {
		return "", err
	}
	for _, f := range files {
		data, err := os.ReadFile(filepath.Join(dir, f))
		if err != nil {
			return "", err
		}
		if err := add("extension/"+f, data); err != nil {
			return "", err
		}
	}
	for _, f := range names {
		data, err := os.ReadFile(filepath.Join(dir, "media", f))
		if err != nil {
			return "", err
		}
		if err := add("extension/media/"+f, data); err != nil {
			return "", err
		}
	}
	if err := z.Close(); err != nil {
		return "", err
	}
	if err := os.MkdirAll(outDir, 0o755); err != nil {
		return "", err
	}
	// absolute, as a caller may change directory before it uses the path (ci.yml installs it from elsewhere)
	path, err := filepath.Abs(filepath.Join(outDir, p.Name+"-"+p.Version+".vsix"))
	if err != nil {
		return "", err
	}
	if err := os.WriteFile(path, buf.Bytes(), 0o644); err != nil {
		return "", err
	}
	return path, nil
}
