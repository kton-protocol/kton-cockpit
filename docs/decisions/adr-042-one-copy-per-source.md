---
title: "One copy per source and computer, shared by every folder that reads it"
type: "decision"
project: "kton-cockpit"
date: 2026-12-25
status: "accepted"
tags: [architecture, federation, cache, index, performance, listener]
---

# ADR-042: One copy per source and computer

## Status

**Accepted by MH (2026-12-25)**, with these answers to the three questions of section 9:

- **Q1: yes, all folders follow the one copy.** When one folder pulls, the others see the new records too.
- **Q2: the user removes old copies**, with a command that lists first and deletes only when told to.
- **Q3: build it**, after the release of v0.5.47.

Proposed 2026-12-25. Nothing of it is built yet; section 8 has the order. kton-review's design checks of 8c76ef27 and
13d66128 are worked in (sections 2 and 4 to 8).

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
<cache>/sources/<R>.git            the bare repository of one remote; R = hash of its address (below)
<cache>/sources/<R>/<B>/clone      the detached worktree of one branch; B = hash of the branch name
<cache>/numberings/<hash>          the numbering of a copy that is gone (section 6)
<cache>/<hash of the folder>/      stays: pulls.json, which sources the folder joined (section 6), its other state
```

- Two folders share a copy when remote and branch are the same. The source's name in the configuration does not
  matter, nor does `path`, which only narrows what is read inside the copy.
- **The same remote** is judged more strictly than `RemoteKey` does today, because the name now counts for all folders:
  - `ssh` and `https` addresses of one repository share a copy; `http` and `git` ones have a copy of their own. So a
    folder that names a protected address is never served what came over an unprotected one.
  - For a relative `ssh` path the user is part of the address unless it is `git`: `alice@host:repo` and
    `bob@host:repo` can be two repositories.
- One folder may name the same copy twice (two names, or once by `https` and once by `ssh`). It is then read once,
  under the first name. The feed does not handle this today: with two `dir` sources on one place it never reaches the
  end (kton-review). That is a fault of its own and gets its own fix (section 8).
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
  `pulls.json` gets a field `reported` per source: the commit this folder last reported. `from`, `to` and `moved`
  compare with it, and only a pull that worked changes it. This one field decides something, unlike the rest of the
  file; losing it means one `moved` too many, never one too few.
- `pulls.json` gets a lock of its own, since the folder's one source lock goes away.
- **`events/sourcePulled` after another folder's pull** has no pull of this folder to take `from` and `to` from. They are
  then the commit this connection last knew and the one the copy is at.
- **One fetch serves those who waited.** A pull that had to wait for another folder's fetch of the same remote uses
  its result when that fetch began after the pull was asked for; otherwise it fetches itself.
- **Another way to the same remote.** The copy is fetched through the address it was made with. When that fails, the
  pulling folder tries its own address before it reports a failure, so one folder's missing login does not stop the
  others.
- `federation add` and `federation remove` delete the source's copy today. They must leave a shared one alone;
  `add` pulls it instead, so that it is fresh.

## 5. Locks

Today one lock per folder covers all its sources, and it is held while git talks to the network. Shared, that would
let one slow remote stop every folder. So there are two kinds:

- **The repository's lock** is held for a fetch. No reader takes it once its branch is there.
- **The copy's lock** is held shared while a copy is read. It is held exclusively while the files move to the new
  commit and the new records are numbered (`.seq`), both in one hold. Nothing talks to the network under it.

The rules:

1. A reader takes the locks of its copies in the order of their paths. A pull holds one copy's lock at a time. Nobody
   asks for a repository's lock while holding a copy's: a reader that finds a copy missing first lets go of all it holds,
   makes the copy, and starts again.
2. **A waiting pull gets its turn.** The system's file locks give it none: with six steady readers a writer was still
   waiting after 20 s (measured by kton-review). So each copy has a second lock file as a gate. A pull takes the gate,
   then the lock. A reader takes the gate shared, then the lock shared, then lets go of the gate. New readers then
   queue behind the pull; it got in after 0.2 to 0.3 s in the same measurement.
3. Because of the gate no reader may take one copy's lock twice, one inside the other: it would wait for a pull that
   waits for it. The locks a call holds travel with its context, and a second request finds them there.
4. **A pull does not close the gate for long.** While one long reading holds the copy, for example a first reading into the
   index, a pull waiting behind the gate would shut out every new reader until its own limit (20 s). So it keeps the gate
   for at most 2 s, lets go for 1 s, and tries again until its limit. Ordinary readers hold a copy far shorter than 2 s,
   so it still gets in; behind a longer reading it fails, says that the source is being read, and the next pull tries
   again. The two times are chosen, not measured; PR 2 measures them.
5. **The index holds a copy's lock while it reads that copy.** Today it holds none: it opens the registries after the
   sources' lock was let go, and repairs a half-moved reading at the next question. With many folders pulling one copy
   that is no longer rare enough. It takes the copy's lock, shared, before its own lock for that registry, one registry
   at a time, so a long first reading holds up a pull of that one source only. The hold begins before the registry's stat and
   position are read, not only at the records. A reader that skips a registry because another reads it lets go of the copy
   too.
6. **Who starts a build of the index holds no copy's lock.** Holding a later copy while the index asks for an earlier one
   could close a circle with two waiting pulls.
7. Waiting for any of these locks ends with the caller's time limit, as a pull's own limit promises today.

## 6. Listeners: no message may be lost, none may run twice

This is the part that needs the most care. A listener remembers a position per registry, in a cursor. The registry is
named by the path of its copy, and the position counts in that copy's own numbering. Another copy of the same source
numbers the same records differently. A listener that meets a registry it does not know reads it from the start and, when
it was itself started at a position (the usual way for a lane), **runs nothing** of it (SPEC §12.7). Without further
rules, messages that arrived since its last pass would be lost at the change, and nobody would be woken for them.

**A place belongs to a source the folder joined, not to a path.** When a folder starts to read a source, it notes a
random id for it, the *join*, beside its name and address. The cursor's entry is kept under the join, the registry's
place in the copy (`path` and layout, since one source can bring several) and the layer (records or claims). It says, as
today, in which numbering it counts: every numbering has its own mark (`epoch`). A `dir` source has no copy and no
join; its entry stays under its path, as today.

**What ends a join** is `federation remove`, or another repository under the same name. Nothing else does:

- a configuration that lacks the source for a while (another branch checked out, an edit by hand) keeps it;
- the way to the same repository does not count. From `http` to `https` is another copy (section 2) but the same join,
  so the place is translated and no message is lost.

**Another numbering is translated by what the kernel numbers.** That is not the id of a claim or a record, but the hash
of the whole signed envelope (the kernel's `EnvelopeKey`), so that a second signature on one claim has a position of its
own. When the entry's mark is not that of the present copy, the feed computes this key for each record of the present
copy and skips those that stand in the old numbering at or before the old position. Every other record is new and runs.
Comparing the feed's own ids instead would match nothing, and every old message would run again.

No single position in the new copy can say this, because old and new records are mixed there, so:

- the entry keeps a **list of old marks and positions** until one reading has reached the present copy's end. All of
  them are skipped. A page may stop in the middle, and the copy may be made again in the middle; then what was read of it
  so far joins the list;
- `reread` is carried over with the position. A cursor that was in the middle of its first reading still has old records
  ahead of it, and they must not count as new;
- it holds for **each cursor by itself**, whenever it is used. A listener has two: where it stands, and where it
  started, which it reads again from when a rule is added, perhaps weeks later;
- the source is not reported as read from its start, unless it was before.

**Two names for one copy** are two joins, read once under the first. The feed moves the entries of all joins of that copy
forward together, so removing the first name leaves the second at the same place.

**A numbering outlives its copy.** It is a list of keys and positions, about 80 bytes for each record. Whoever removes
or remakes a copy first puts its numbering into `numberings/`. While a copy is there its own `.seq` is the numbering, and
the join notes which copies it has had, the old per-folder one included, so the feed knows where to look. So a cursor
finds its place again however old it is, and deleting old copies loses nobody's place. When a numbering is nowhere to
be found (the cache was wiped), today's rule holds: read from the start, run nothing, and say so.

**A remote has no say in a numbering.** A repository can have a `.seq` committed, and today it is taken over, mark and
all. With kept numberings that would let a remote choose a file name in the cache or replace another source's numbering.
So:

- the cockpit numbers every copy itself. A `.seq` that git brings is put aside, and the copy's own is put back after each
  move;
- a kept numbering's file is named by a hash of the copy's path, the registry's place in it and the mark. A mark, from a
  file or from a cursor somebody hands in, is only ever compared, never used as a path.

**Cursors from before the update** hold a hash of the old copy's path. It is computed again from the folder and the
source's name, and the entry's mark finds the numbering, also after a cleanup. Only the join that the update itself makes
for a source may claim this old entry, never one made by a later remove and add.

What follows from this:

| case | what a listener runs |
|---|---|
| the update to shared copies | exactly what came since its place |
| the source's branch is changed | the records the old branch did not have, as today |
| the address changes from `http` to `https` | exactly what came since its place |
| a damaged copy is made again | exactly what came since its place |
| the source is removed and added again | nothing said before it was added again, as today: adding makes a new join |
| the source's name now points to another repository | nothing of its past, as today: that is a new join |

## 7. Old copies, and other versions

- Nothing is deleted by the update. Old copies stay until the user removes them.
- `cockpit federation clean` lists copies nobody uses: the old per-folder copies, and shared copies no existing folder
  names. It only lists; `--delete` deletes what it listed, after putting each numbering into `numberings/`. For this, a
  folder notes itself beside each copy it reads. Numberings are not cleaned: they are small, and only the owner of a
  cursor knows whether it is still needed.
- An older cockpit on the same computer keeps using its own copies. Both work side by side. Going back to the older
  version works at the old cost, but a cursor written by the new version is not known to the old one: its listener reads
  every source from the start and runs nothing of it, once. The release notes have to say so. Coming forward again finds
  the place it had.

## 8. Building it

| part | what | needs |
|---|---|---|
| PR 1 | the feed reads a place that is named twice only once (section 2). A fault of today, useful without the rest | nothing |
| PR 2 | shared copies, locks, `reported`, joins and translated places, SPEC §9.8, SPEC §9.10 and SPEC §12.7 | MH's yes (given 25.12.) |
| PR 3 | `federation clean` | PR 2 |

PR 2 cannot be split further: shared copies without translated places would lose messages.

Tests PR 2 must bring, each failing without its rule:

1. Two folders with one source make one copy, one fetch and one reading into the index.
2. A folder whose configuration does not name a source gets none of its records, although the copy is there.
3. Two folders that trust different keys read one copy, and each gets only what its keys signed.
4. After folder A pulled, folder B's pull says `moved`, with the commit B last reported; also when a pull of B failed
   between two moves.
5. A listener that changes from its old copy to the shared one runs exactly the messages since its last pass: with
   records of several scopes in mixed order, and with pages so small that one stops in the middle.
6. A rule added after the change gets its messages since the listener's start, also after another cursor of the folder
   has read the shared copy to its end.
7. The same after `clean --delete`, for a listener that stood still meanwhile.
8. A changed branch runs only what the old branch did not have; `http` changed to `https` runs what came since. A source
   removed and added again runs nothing old; one missing from the configuration for a while keeps its place.
9. Two names for one source give each record once, and the feed ends. With the first name removed, the second goes on.
10. `alice@host:repo` and `bob@host:repo` are two copies, `http` and `https` too; `https` and `ssh` are one.
11. A fetch that hangs does not stop another folder's question.
12. A pull gets in under steady readers, and a wait for a lock ends with the time limit.
13. Many folders pull and ask at once, asking **through the index**: no deadlock, and no answer from a half-moved copy.
14. Removing a source in one folder leaves it readable in the other.
15. A copy made again while a cursor is being translated: nothing is lost and nothing runs twice.
16. A cursor in the middle of its first reading at the change runs nothing old.
17. A remote with a committed `.seq`, also one whose mark is `../../outside`: the cockpit's own numbering stands, and
    nothing is read or written outside the cache.
18. A claim signed a second time counts as today, before and after the change.

Then the measurement of section 1 is repeated with the real program, and a dry run is made on a copy of a lane's
folder with its listener before a release.

**Cost and risk.** After the update each computer reads its sources once more. The largest risk is section 6; the
next is that more folders depend on one copy. No signed record is at risk: a folder's own records are not in the
cache, and every copy can be fetched again. The change is larger than its idea:
most of the work is in sections 5 and 6.

## 9. The questions MH answered

The answer to each was (a); see Status.

**Q1. Another folder pulls: do you see its new records too?**
- (a) **Yes, all folders follow the one copy.** Recommended. It is what makes one copy possible, and new records
  arrive sooner.
- (b) No, each folder stays where it was until it pulls itself. That needs one copy for every state some folder is
  still at, and the index reads each of them. Most of the gain is lost.

**Q2. Old copies: who removes them?**
- (a) **The user, with a command that lists first.** Recommended.
- (b) The cockpit, once a copy was not used for 30 days. Less to do, but it deletes without being asked.

Neither loses a listener's place, because the numberings stay (section 6).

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
