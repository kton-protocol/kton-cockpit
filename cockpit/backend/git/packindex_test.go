package git

import (
	"bytes"
	"crypto/sha1"
	"encoding/binary"
	"strings"
	"testing"
)

// An offset past 2 GiB goes to the index's large-offset table, its entry in the offset table naming its
// place there with the high bit set (pack index version 2).
func TestPackIndex_AnOffsetPast2GiBIsInTheLargeOffsetTable(t *testing.T) {
	objs := []string{strings.Repeat("0a", 20), strings.Repeat("ff", 20)}
	idx, err := packIndex(objs, []uint64{12, 3 << 30}, []uint32{1, 2}, make([]byte, 20), sha1.New)
	if err != nil {
		t.Fatal(err)
	}
	b := []byte(idx)
	off := 8 + 256*4 + 2*20 + 2*4
	if got := binary.BigEndian.Uint32(b[off:]); got != 12 {
		t.Errorf("first offset %d", got)
	}
	if got := binary.BigEndian.Uint32(b[off+4:]); got != 1<<31 {
		t.Errorf("second offset entry %#x, want the large table's first", got)
	}
	if got := binary.BigEndian.Uint64(b[off+8:]); got != 3<<30 {
		t.Errorf("large offset %d", got)
	}
	if got := binary.BigEndian.Uint32(b[8+0x0a*4:]); got != 1 {
		t.Errorf("fan-out at 0x0a: %d", got)
	}
	if got := binary.BigEndian.Uint32(b[8+255*4:]); got != 2 {
		t.Errorf("fan-out at 0xff: %d", got)
	}
	sum := sha1.Sum(b[:len(b)-20])
	if !bytes.Equal(sum[:], b[len(b)-20:]) {
		t.Error("the index's own checksum")
	}
}
