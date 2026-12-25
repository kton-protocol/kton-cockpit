---
title: "One copy per source and computer, shared by every folder that reads it"
type: "decision"
project: "kton-cockpit"
date: 2026-12-25
status: "proposed"
tags: [architecture, federation, cache, index, performance, listener]
---

# ADR-042: One copy per source and computer

## Status

**Proposed 2026-12-25.** MH agreed on 25.12. to have this document written; whether it is built is decided after
reading it. The open points are in section 9.

Amends ADR-027 item 9 (where a source's copy lives) and ADR-016 (the cache's folders). ADR-025 stays as it is
(section 2).

## In short

Today every working folder keeps its own copy of every source it reads, and the index reads each copy from the
beginning. With this change a computer keeps one copy per source, and all folders of that user read it. In a
measurement the first question in a new folder took about 5 seconds instead of 41.

What a user notices: a new folder with known sources is ready at once, and when one folder pulls a source, the other
folders see the new records too. Which sources a folder reads and whose signatures it trusts stays that folder's own
setting.

## 1. Context

A source's copy lives in `<cache>/<hash of the folder's path>/sources/<name>/clone`, a git worktree of a bare
repository beside it (`remotes/`). Folders share neither. On one computer (25.12.), 44 folders with network remotes
held 44 bare repositories of only 5 different remotes: 264 MB, and 630 MB of worktrees.

The index names a registry by its folder path (`regIRI`, `internal/index/oxigraph/store.go`). Every copy is therefore
a new registry to it, read from its first record although the records are the same.

Measured with cockpit v0.5.46 in a separate cache, 21 sources, 1,366 records, one run each, machine load about 5:

| first question in a second folder | time | written to the index's log |
|---|---|---|
| today: own copies | 41 s: fetching 9, reading into the index 29, building the view 2.3 | 163 MB |
| the sources' copies shared | 5 to 6 s: reading in 1.6, building the view 2.7 | 19 MB |

The second row was simulated: the folder's sources were set to `dir` sources that point at the first folder's
copies. The times are single runs on a busy computer. The size of the difference is safe, the decimals are not.

## 2. Decision

**The copy moves out of the folder's part of the cache. The index is not changed.**

```
<cache>/sources/<R>.git            the bare repository of one remote; R = hash of its normalised address (RemoteKey)
<cache>/sources/<R>/<B>/clone      the detached worktree of one branch; B = hash of the branch name
<cache>/<hash of the folder>/      stays: pulls.json and the folder's other state
```

- Two folders share a copy when remote and branch are the same. The source's name in the configuration does not
  matter, nor does `path`, which only narrows what is read inside the copy.
- A source that names no branch has a copy of its own, since the remote's default branch can change.
- The index finds the same path for every folder and so reads the records once. It needs no new rule: ADR-025 already
  keeps the path as the place a registry is read from and derives nothing else from it. An earlier estimate, given
  before this was measured, counted a second change, to the index. It is not needed.
- Each folder still builds its own view, 2 to 3 seconds here, because a view depends on the folder's own records and
  trusted keys.
- `dir` sources are read in place as before.

## 3. What a folder sees

- **Sources.** A folder reads the copies its configuration names, and no others. The list of inputs is made from the
  configuration, never from what lies in the cache.
- **Trust.** Unchanged: the folder's tiers decide which signatures count. The index already keeps, per registry, which
  keys were checked, and filters per folder.
- **When it moves.** Today a copy changes only when its own folder pulls. A shared copy changes when any folder pulls.
  A folder can therefore see new records without having pulled. It never sees fewer than after its own last pull,
  unless the remote itself was rewritten.
- **Reproducing.** A reproducible query pins its records itself (ADR-020) and does not depend on where a copy stands.

## 4. Pulls

- **Whether a source moved is asked per folder.** The window reads its inbox again when a pull says that a source
  moved. If another folder has already pulled, the copy no longer moves, and that window would show old messages. So
  `pulls.json` keeps, per folder, the commit the folder last reported, and `from`, `to` and `moved` compare with that.
- **One fetch serves those who waited.** A pull that had to wait for another folder's fetch of the same remote uses
  its result when that fetch began after the pull was asked for; otherwise it fetches itself.
- **Another way to the same remote.** One remote may be named as `https` in one folder and `ssh` in another. The copy
  is fetched through the address it was made with. When that fails, the pulling folder tries its own address before
  it reports a failure, so one folder's missing login does not stop the others.
- `federation add` and `federation remove` delete the source's copy today. They must leave a shared one alone;
  `add` pulls it instead, so that it is fresh.

## 5. Locks

Today one lock per folder covers all its sources, and it is held while git talks to the network. Shared, that would
let one slow remote stop every folder. So there are two kinds:

- **The repository's lock** is held for a fetch. No reader takes it once its branch is there.
- **The copy's lock** is held shared while a copy is read, and exclusively only while its files move to the new
  commit. Nothing talks to the network under it.

A reader takes the locks of its copies in the order of their paths. A pull holds one copy's lock at a time and never
asks for a repository's lock while holding a copy's. So no two can wait for each other.

## 6. Listeners: no message may be lost at the change

This is the part that needs the most care. A listener remembers how far it has read as a position in each copy, and
the copy is named by its path. After the change it would meet copies it does not know. It then reads them from the
start and, when it was itself started at a position (the usual way for a lane), **runs nothing** from them
(SPEC §12.7), so that old messages do not run again. Messages that arrived since its last pass would be skipped with the rest, and nobody would be woken for them.

- The first time a folder reads a shared copy for a source it has an old copy of, the position is carried over by
  record id: what the old copy holds up to the remembered position is read, everything else is new. The source is
  not reported as read from its start.
- The old copy is only read for this and is left where it is.
- Without a readable old copy the present rule applies, and the listener's report names the source as it does today.

A shared copy that is damaged is made again under both locks and takes over the old numbering when that can be read.
When it cannot, every listener on it reads it from the start and runs nothing, as today for one folder, and says so.

## 7. Old copies, and other versions

- Nothing is deleted by the update. Old copies stay until the user removes them.
- `cockpit federation clean` lists copies nobody uses: the old per-folder copies, and shared copies no existing folder
  names. It only lists; `--delete` deletes what it listed. For this, a folder notes itself beside each copy it reads.
- An older cockpit on the same computer keeps using its own copies. Both work side by side, and going back to the
  older version works, at the old cost.

## 8. Building it

| part | what | checked by |
|---|---|---|
| PR 1 | shared copies, the locks, `moved` per folder, positions carried over, SPEC §9.8 and SPEC §12.7 | the tests below |
| PR 2 | `federation clean` | it lists nothing an existing folder uses, and deletes nothing without `--delete` |

PR 1 cannot be split: shared copies without carried positions would lose messages.

Tests PR 1 must bring, each failing without its rule:

1. Two folders with one source make one copy, one fetch and one read into the index.
2. A folder whose configuration does not name a source gets none of its records, although the copy is there.
3. Two folders that trust different keys read one copy, and each gets only what its keys signed.
4. After folder A pulled, folder B's pull says `moved`, with the commit B last knew.
5. A listener that changes from its old copy to the shared one runs exactly the messages that came since its last pass.
6. A fetch that hangs does not stop another folder's question.
7. Many folders pull and ask at once: no deadlock, and no half-moved copy is read.
8. Removing a source in one folder leaves it readable in the other.

Then the measurement of section 1 is repeated with the real program, and a dry run is made on a copy of a lane's
folder with its listener before a release.

**Cost and risk.** After the update each computer reads its sources once more. The largest risk is section 6; the
next is that more folders depend on one copy. No signed record is at risk: a folder's own records are not in the
cache, and every copy can be fetched again.

## 9. Open points for MH

**Q1. Another folder pulls: do you see its new records too?**
- (a) **Yes, all folders follow the one copy.** Recommended. It is what makes one copy possible, and new records
  arrive sooner.
- (b) No, each folder stays where it was until it pulls itself. That needs one copy for every state some folder is
  still at, and the index reads each of them. Most of the gain is lost.

**Q2. Old copies: who removes them?**
- (a) **The user, with a command that lists first.** Recommended.
- (b) The cockpit, once a copy was not used for 30 days. Less to do, but it deletes without being asked.

**Q3. Build it now?**
- (a) **Yes, before someone works in several projects.** Recommended.
- (b) Later. Everything keeps working, at about 40 seconds and 160 MB for every new folder with this many sources.

## Alternatives considered

- **Naming a registry in the index by address and branch instead of by path**, and leaving the copies as they are. It
  saves the reading but not the downloads and the space, and the index would have to decide which of many copies, at
  different commits, it reads.
- **Sharing only the bare repositories.** It saves downloads, at most 9 of the 41 seconds, and leaves the reading.
- **Linking each folder's copy to a shared one.** The index names a registry by the path as given, so every link would
  again be a registry of its own.
