package binaries

import "kton.dev/plankton/core"

// Stat is the part of a registry's position (core.Position, kton#233) that a stat reads: the numbering
// (.seq: Epoch and MaxSeq) and Objects, the digest of every object file's path, size and modification
// time. It is what a reader compares to tell whether a registry moved, without opening one record.
//
// It leaves out Held on purpose. Held is a digest of the record keys the files hold, so computing it reads
// and parses every record of the registry, on every question, whether anything changed or not (kernel
// core/position.go: ReadPosition counts keys with heldKeys, which reads each file). And a Held computed by
// any rule but the registry's own kernel is unsound for what Held is for, detecting loss: it must count
// exactly the keys Records can deliver, or a writer can plant keys that cancel a lost record in a
// consumer's XOR (kton-review 30.11.). A Stat therefore never carries a Held, is never stored as a
// registry's position, and is compared only with the Stat of a position (StatOf), field by field.
//
// Why a Stat moves whenever the records do: every record or material file lives under objects/, and
// Objects covers each one's relative path, size and modification time (nanoseconds, as the file system
// keeps them). A record added is a new path (plankton) or a longer file (nekton appends a line); a file
// removed drops a path; a file rewritten gets a new size or a new modification time; a renumbering or a
// new epoch moves .seq. What it does not see is a file replaced by other bytes of the same size AND the
// same modification time: the kernel's own position leaves that out of Objects too (records are
// content-addressed and append-only, so that is the same content or tampering, which verification
// catches, not a change detector). The full position, Held included, is still read through the kernel
// once a Stat moved, and that is what the index stores and checks loss against.
type Stat struct {
	Epoch   string
	MaxSeq  int
	Objects string
}

// ReadStat reads dir's Stat: the kernel's position with no record keys counted (core.ReadPositionWith
// and a rule that reads no file), so nothing under objects/ is opened.
func ReadStat(dir string) (Stat, error) {
	p, err := core.ReadPositionWith(dir, noKeys)
	if err != nil {
		return Stat{}, err
	}
	return StatOf(p), nil
}

// StatOf is the Stat part of a position read in full. The kernel computes Epoch, MaxSeq and Objects the
// same way whatever rule counts the keys, so a Stat read now equals the Stat of a full position read
// when nothing moved in between.
func StatOf(p core.Position) Stat { return Stat{Epoch: p.Epoch, MaxSeq: p.MaxSeq, Objects: p.Objects} }

func noKeys(path, rel string) []string { return nil }
