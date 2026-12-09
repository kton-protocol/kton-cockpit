package git

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha1"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"hash"
	"hash/adler32"
	"hash/crc32"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/kton-protocol/kton-cockpit/cockpit/backend"
	"github.com/kton-protocol/kton-cockpit/internal/gitrange"
)

// WriteRange writes since..commit as a shallow bare repository whose bytes follow from the range alone
// (ADR-030 item 4): git reads the objects (rev-list, cat-file --batch), and the pack and its index are
// written here, pack version 2 without deltas, objects in hash order, each object zlib-wrapped in stored
// blocks only, an index version 2, and packed-refs, refs/heads/range, shallow, HEAD and config as fixed text.
func (Backend) WriteRange(ctx context.Context, r backend.Repo, since, commit, dir string) error {
	objs, boundary, format, err := rangeObjects(ctx, r.Dir, since, commit)
	if err != nil {
		return err
	}
	if entries, err := os.ReadDir(dir); err == nil && len(entries) > 0 {
		return fmt.Errorf("writing the range into %s: the directory is not empty", dir)
	}
	return writeRange(ctx, r.Dir, objs, boundary, format, since, commit, dir)
}

// rangeObjects checks the range and lists what the slot holds, sorted: every object of since..commit and each
// boundary commit with its root tree and every tree and blob below it. format is git's object format.
func rangeObjects(ctx context.Context, repo, since, commit string) (objs, boundary []string, format string, err error) {
	refuse := func(f string, a ...any) ([]string, []string, string, error) {
		return nil, nil, "", &backend.RangeRefused{Reason: fmt.Sprintf(f, a...)}
	}
	if _, _, err := gitrange.Hashes(since + gitrange.Sep + commit); err != nil {
		return refuse("%v", err)
	}
	since, commit = strings.ToLower(since), strings.ToLower(commit)
	out, err := gitOut(ctx, repo, nil, "rev-parse", "--show-object-format")
	if err != nil {
		return nil, nil, "", err
	}
	format = strings.TrimSpace(string(out))
	if want := map[string]int{"sha1": 40, "sha256": 64}[format]; want != len(since) {
		return refuse("%s..%s: this checkout names objects in %s", since, commit, format)
	}
	for _, h := range []string{since, commit} {
		t, err := gitOut(ctx, repo, nil, "cat-file", "-t", h)
		if err != nil || strings.TrimSpace(string(t)) != "commit" {
			return refuse("%s is not a commit of this checkout", h)
		}
	}
	if since == commit {
		return refuse("since and commit are both %s: the range holds no commit", since)
	}
	if _, err := gitOut(ctx, repo, nil, "merge-base", "--is-ancestor", since, commit); err != nil {
		var ee *exec.ExitError
		if errors.As(err, &ee) && ee.ExitCode() == 1 {
			return refuse("%s is not an ancestor of %s", since, commit)
		}
		return nil, nil, "", err
	}

	set := map[string]bool{}
	out, err = gitOut(ctx, repo, nil, "rev-list", "--objects", "--no-object-names", "--boundary", commit, "^"+since)
	if err != nil {
		return nil, nil, "", err
	}
	for _, line := range strings.Fields(string(out)) {
		if b, ok := strings.CutPrefix(line, "-"); ok {
			boundary = append(boundary, b)
		}
		set[strings.TrimPrefix(line, "-")] = true
	}
	slices.Sort(boundary)
	boundary = slices.Compact(boundary)
	// A boundary commit's full tree, so a diff has a base. ls-tree -r -t lists only what is below the
	// root, so the root tree is added by itself; a submodule's commit is not this repository's object.
	for _, b := range boundary {
		root, err := gitOut(ctx, repo, nil, "rev-parse", b+"^{tree}")
		if err != nil {
			return nil, nil, "", err
		}
		set[strings.TrimSpace(string(root))] = true
		tree, err := gitOut(ctx, repo, nil, "ls-tree", "-r", "-t", "-z", b)
		if err != nil {
			return nil, nil, "", err
		}
		for _, e := range bytes.Split(tree, []byte{0}) {
			meta, _, ok := bytes.Cut(e, []byte{'\t'})
			if f := strings.Fields(string(meta)); ok && len(f) == 3 && f[1] != "commit" {
				set[f[2]] = true
			}
		}
	}
	for id := range set {
		objs = append(objs, id)
	}
	slices.Sort(objs)
	return objs, boundary, format, nil
}

// packTypes are the pack's object type numbers.
var packTypes = map[string]byte{"commit": 1, "tree": 2, "blob": 3, "tag": 4}

func writeRange(ctx context.Context, repo string, objs, boundary []string, format, since, commit, dir string) (err error) {
	newHash := sha1.New
	if format == "sha256" {
		newHash = sha256.New
	}
	packDir := filepath.Join(dir, "objects", "pack")
	if err := os.MkdirAll(packDir, 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(packDir, "tmp-pack-")
	if err != nil {
		return err
	}
	defer func() {
		tmp.Close()
		os.Remove(tmp.Name())
	}()

	sum := newHash()
	pw := &countingWriter{w: bufio.NewWriterSize(io.MultiWriter(tmp, sum), 1<<16)}
	hdr := make([]byte, 12)
	copy(hdr, "PACK")
	binary.BigEndian.PutUint32(hdr[4:], 2)
	binary.BigEndian.PutUint32(hdr[8:], uint32(len(objs)))
	pw.Write(hdr)

	cmd := exec.CommandContext(ctx, "git", "-C", repo, "cat-file", "--batch")
	cmd.Stdin = strings.NewReader(strings.Join(objs, "\n") + "\n")
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	if err := cmd.Start(); err != nil {
		return err
	}
	defer func() {
		if werr := cmd.Wait(); err == nil && werr != nil {
			err = fmt.Errorf("git cat-file: %v: %s", werr, stderr.Bytes())
		}
	}()
	rd := bufio.NewReaderSize(stdout, 1<<16)
	offs := make([]uint64, len(objs))
	crcs := make([]uint32, len(objs))
	for i, id := range objs {
		line, err := rd.ReadString('\n')
		if err != nil {
			return fmt.Errorf("git cat-file: %v", err)
		}
		f := strings.Fields(line)
		if len(f) != 3 || f[0] != id {
			return fmt.Errorf("git cat-file: %q for %s", strings.TrimSpace(line), id)
		}
		typ, ok := packTypes[f[1]]
		if !ok {
			return fmt.Errorf("git cat-file: %s is a %s", id, f[1])
		}
		size, err := strconv.ParseUint(f[2], 10, 64)
		if err != nil {
			return err
		}
		offs[i] = pw.n
		crc := crc32.NewIEEE()
		ow := io.MultiWriter(pw, crc)
		ow.Write(objectHeader(typ, size))
		if err := storedZlib(ow, io.LimitReader(rd, int64(size)), size); err != nil {
			return err
		}
		if b, err := rd.ReadByte(); err != nil || b != '\n' {
			return fmt.Errorf("git cat-file: %s does not end where its size says", id)
		}
		crcs[i] = crc.Sum32()
	}
	if err := pw.w.(*bufio.Writer).Flush(); err != nil {
		return err
	}
	packSum := sum.Sum(nil)
	if _, err := tmp.Write(packSum); err != nil {
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	name := "pack-" + hex.EncodeToString(packSum)
	if err := os.Rename(tmp.Name(), filepath.Join(packDir, name+".pack")); err != nil {
		return err
	}
	idx, err := packIndex(objs, offs, crcs, packSum, newHash)
	if err != nil {
		return err
	}
	files := map[string][]byte{
		filepath.Join(packDir, name+".idx"):          []byte(idx),
		filepath.Join(dir, "shallow"):                []byte(strings.Join(boundary, "\n") + "\n"),
		filepath.Join(dir, "HEAD"):                   []byte("ref: refs/heads/range\n"),
		filepath.Join(dir, "config"):                 []byte(rangeConfig(format)),
		filepath.Join(dir, "refs", "heads", "range"): []byte(commit + "\n"),
		filepath.Join(dir, "packed-refs"):            []byte(packedRefs(since, boundary)),
	}
	for p, b := range files {
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			return err
		}
		if err := os.WriteFile(p, b, 0o644); err != nil {
			return err
		}
	}
	return nil
}

// packedRefs is refs/range/since and one refs/range/boundary/<hash> per boundary commit in one packed-refs
// file, sorted by name as git writes it: so every range has the same paths (HEAD, config, shallow,
// packed-refs, refs/heads/range, the pack and its index), and a range written where another was replaces it
// file for file instead of leaving the other's boundary refs behind.
func packedRefs(since string, boundary []string) string {
	refs := []string{since + " refs/range/since"}
	for _, b := range boundary {
		refs = append(refs, b+" refs/range/boundary/"+b)
	}
	slices.SortFunc(refs, func(a, b string) int {
		return strings.Compare(a[strings.IndexByte(a, ' '):], b[strings.IndexByte(b, ' '):])
	})
	return "# pack-refs with: peeled fully-peeled sorted \n" + strings.Join(refs, "\n") + "\n"
}

// rangeConfig is the slot's config: a bare repository, in the checkout's object format.
func rangeConfig(format string) string {
	if format == "sha256" {
		return "[core]\n\trepositoryformatversion = 1\n\tbare = true\n[extensions]\n\tobjectformat = sha256\n"
	}
	return "[core]\n\trepositoryformatversion = 0\n\tbare = true\n"
}

// objectHeader is a pack entry's type and size: the type and the low four bits of the size, then seven
// bits at a time, each byte but the last with its high bit set.
func objectHeader(typ byte, size uint64) []byte {
	c := typ<<4 | byte(size&15)
	size >>= 4
	var out []byte
	for size > 0 {
		out = append(out, c|0x80)
		c = byte(size & 0x7f)
		size >>= 7
	}
	return append(out, c)
}

// storedZlib writes size bytes of r as a zlib stream of stored blocks only: no compression, so the bytes
// are fixed by the format (RFC 1950, and RFC 1951 section 3.2.4), not by an encoder.
func storedZlib(w io.Writer, r io.Reader, size uint64) error {
	w.Write([]byte{0x78, 0x01})
	ad := adler32.New()
	if size == 0 {
		w.Write([]byte{1, 0, 0, 0xff, 0xff})
	}
	buf := make([]byte, 65535)
	for left := size; left > 0; {
		n := min(left, 65535)
		if _, err := io.ReadFull(r, buf[:n]); err != nil {
			return fmt.Errorf("git cat-file: %v", err)
		}
		left -= n
		var h [5]byte
		if left == 0 {
			h[0] = 1
		}
		binary.LittleEndian.PutUint16(h[1:], uint16(n))
		binary.LittleEndian.PutUint16(h[3:], ^uint16(n))
		w.Write(h[:])
		w.Write(buf[:n])
		ad.Write(buf[:n])
	}
	_, err := w.Write(binary.BigEndian.AppendUint32(nil, ad.Sum32()))
	return err
}

// packIndex is the pack's index, version 2: the fan-out table, the names, the CRCs, the offsets (an offset
// past 2^31 in the large-offset table), the pack's checksum and the index's own.
func packIndex(objs []string, offs []uint64, crcs []uint32, packSum []byte, newHash func() hash.Hash) (string, error) {
	var b bytes.Buffer
	b.Write([]byte{0xff, 't', 'O', 'c', 0, 0, 0, 2})
	var fan [256]uint32
	names := make([][]byte, len(objs))
	for i, id := range objs {
		h, err := hex.DecodeString(id)
		if err != nil {
			return "", err
		}
		names[i] = h
		fan[h[0]]++
	}
	var n uint32
	for i := range fan {
		n += fan[i]
		b.Write(binary.BigEndian.AppendUint32(nil, n))
	}
	for _, h := range names {
		b.Write(h)
	}
	for _, c := range crcs {
		b.Write(binary.BigEndian.AppendUint32(nil, c))
	}
	var large []uint64
	for _, o := range offs {
		if o < 1<<31 {
			b.Write(binary.BigEndian.AppendUint32(nil, uint32(o)))
			continue
		}
		b.Write(binary.BigEndian.AppendUint32(nil, 1<<31|uint32(len(large))))
		large = append(large, o)
	}
	for _, o := range large {
		b.Write(binary.BigEndian.AppendUint64(nil, o))
	}
	b.Write(packSum)
	s := newHash()
	s.Write(b.Bytes())
	b.Write(s.Sum(nil))
	return b.String(), nil
}

type countingWriter struct {
	w io.Writer
	n uint64
}

func (c *countingWriter) Write(p []byte) (int, error) {
	n, err := c.w.Write(p)
	c.n += uint64(n)
	return n, err
}

// gitOut runs git in repo and returns its standard output.
func gitOut(ctx context.Context, repo string, stdin io.Reader, args ...string) ([]byte, error) {
	cmd := exec.CommandContext(ctx, "git", append([]string{"-C", repo}, args...)...)
	cmd.Stdin = stdin
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		var ee *exec.ExitError
		if errors.As(err, &ee) {
			return out, &gitError{args: args, err: ee, stderr: strings.TrimSpace(stderr.String())}
		}
		return out, err
	}
	return out, nil
}

type gitError struct {
	args   []string
	err    *exec.ExitError
	stderr string
}

func (e *gitError) Error() string {
	return fmt.Sprintf("git %s: %v: %s", strings.Join(e.args, " "), e.err, e.stderr)
}
func (e *gitError) Unwrap() error { return e.err }
