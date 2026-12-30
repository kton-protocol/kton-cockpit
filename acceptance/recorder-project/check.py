#!/usr/bin/env python3
"""check.py <checkout> [options]: the whole-project invariants (ui-design 14.12.), checked after a step.

Prints one line per invariant checked, "ok I-n ..." or "FAIL I-n ...", and exits 1 if any failed.

  --cockpit BIN          the cockpit with the recorder module (default: cockpit on PATH)
  --story F...           I-2 for these files: the story names every input's version used and here, and the
                         chain down to delivered data has no gap (every input some step produced names it)
  --produced F...        the paths some step of the project produced (for I-2's gap check)
  --snapshot FILE        I-4: the tree is byte-identical to this snapshot (taken with --take-snapshot)
  --take-snapshot FILE   write the snapshot of the tree, check nothing
  --no-clean             skip I-7 (a step that leaves work on purpose)

Always: I-1 one version per file in checkout --list, or said untracked; I-3 a file the manifest names that is
gone is said missing; I-5 checkout --list text and --json name the same files; I-7 git status clean (the
recorder's own .kton/local aside) and no claim of this commit unscoped; I-8 a source not read is said once.
"""
import hashlib
import json
import os
import subprocess
import sys

args = sys.argv[1:]
if not args:
    print(__doc__)
    sys.exit(2)
root = os.path.abspath(args.pop(0))
opts = {"--cockpit": ["cockpit"], "--story": [], "--produced": [], "--snapshot": [], "--take-snapshot": []}
noclean = False
cur = None
for a in args:
    if a == "--no-clean":
        noclean = True
        cur = None
    elif a in opts:
        cur = a
        opts[a] = []
    elif cur:
        opts[cur].append(a)
cockpit = opts["--cockpit"][0] if opts["--cockpit"] else "cockpit"
failed = []


def say(ok, inv, what):
    print(("ok   " if ok else "FAIL ") + inv + " " + what)
    if not ok:
        failed.append(inv)


def run(*cmd, check=False):
    p = subprocess.run(cmd, cwd=root, capture_output=True, text=True)
    if check and p.returncode != 0:
        raise RuntimeError(" ".join(cmd) + ": " + p.stderr.strip())
    return p


def snapshot():
    """Every file below the checkout but .git and .kton/local, with its bytes' hash; and HEAD."""
    h = hashlib.sha256()
    head = run("git", "rev-parse", "HEAD").stdout.strip()
    h.update(head.encode())
    # os.walk itself, not sorted(os.walk(...)): sorted() reads the whole walk first, so pruning dirs would not hold
    for d, dirs, files in os.walk(root):
        rel = os.path.relpath(d, root)
        dirs[:] = sorted(x for x in dirs if not (rel == "." and x == ".git") and os.path.join(rel, x) != os.path.join(".kton", "local"))
        h.update(("dir " + rel + "\n").encode())  # a directory counts too: an empty one made or removed changes the tree
        for f in sorted(files):
            p = os.path.join(d, f)
            h.update(os.path.relpath(p, root).encode())
            with open(p, "rb") as fh:
                h.update(hashlib.sha256(fh.read()).digest())
    return h.hexdigest()


if opts["--take-snapshot"]:
    open(opts["--take-snapshot"][0], "w").write(snapshot())
    sys.exit(0)

if opts["--snapshot"]:
    want = open(opts["--snapshot"][0]).read().strip()
    say(snapshot() == want, "I-4", "the tree is byte-identical to before the refused verb")

# I-1, I-3, I-5, I-8 from checkout --list
lj = run(cockpit, "recorder", "checkout", "--list", "--json")
lt = run(cockpit, "recorder", "checkout", "--list")
try:
    listing = json.loads(lj.stdout)
except ValueError:
    say(False, "I-1", "checkout --list --json is not JSON: " + (lj.stdout + lj.stderr)[:200])
    listing = None
if listing is not None:
    files = listing.get("files") or []
    paths = [f["path"] for f in files]
    dup = sorted({p for p in paths if paths.count(p) > 1})
    nover = [f["path"] for f in files if not f.get("version")]
    say(not dup and not nover, "I-1", "one version per checked-out file" + (": twice " + ", ".join(dup) if dup else "") + (": no version " + ", ".join(nover) if nover else ""))
    lost = [f["path"] for f in files if not os.path.exists(os.path.join(root, f["path"])) and f.get("here") != "missing"]
    say(not lost, "I-3", "a gone file is said missing" + (": not said for " + ", ".join(lost) if lost else ""))
    text = lt.stdout
    paths += [r["path"] for r in listing.get("results") or []]  # what was made here, not checked out
    nottext = [p for p in set(paths) if p not in text]
    lines = [l for l in text.splitlines() if l.strip() and not l.startswith(" ")]
    extra = [l for l in lines if not any(p in l for p in paths) and "could not be read" not in l and "not read" not in l and "nothing" not in l.lower()]
    say(not nottext and not extra, "I-5", "text and --json name the same files" + (": text lacks " + ", ".join(nottext) if nottext else "") + (": text has more: " + extra[0] if extra else ""))
    unread = [u["name"] for u in listing.get("notRead") or []]
    twice = sorted({u for u in unread if unread.count(u) > 1})
    # only the not-read lines count: a source's name also stands in the list as a publisher of a newer version
    textcount = {u: sum(1 for l in text.splitlines() if l.startswith("not read: federation source " + u)) for u in set(unread)}
    bad = [u for u, n in textcount.items() if n != 1]
    say(not twice and not bad, "I-8", "a source not read is said once" + (": twice in --json " + ", ".join(twice) if twice else "") + (": text says it %s" % textcount if bad else ""))

# I-7
if not noclean:
    st = [l for l in run("git", "status", "--porcelain").stdout.splitlines() if not l[3:].startswith(".kton/local")]
    say(not st, "I-7", "git status clean" + (": " + "; ".join(st[:5]) if st else ""))
    changed = run("git", "show", "--name-only", "--format=", "HEAD", "--", ".kton/nekton").stdout.split()
    uns = [c for c in changed if "unscoped" in c]
    say(not uns, "I-7", "no claim of this commit unscoped" + (": " + ", ".join(uns) if uns else ""))

# I-2
produced = set(opts["--produced"])


def story(path):
    p = run(cockpit, "recorder", "story", path, "--json")
    try:
        return json.loads(p.stdout)
    except ValueError:
        raise RuntimeError("story " + path + ": " + (p.stdout + p.stderr).strip()[:200])


for f in opts["--story"]:
    gaps, nohere, seen, todo = [], [], set(), [f]
    try:
        while todo:
            path = todo.pop()
            if path in seen:
                continue
            seen.add(path)
            s = story(path)
            made = [st for st in s.get("steps") or [] if st.get("role") == "made"]
            if not made:
                if path in produced:
                    gaps.append(path + " (no step made it)")
                continue
            for i in made[0].get("inputs") or []:
                if not i.get("hereHash") and not i.get("here"):
                    nohere.append(i["path"])
                if i["path"] in produced:
                    if not i.get("used"):
                        gaps.append("%s read %s, version used not named" % (path, i["path"]))
                    todo.append(i["path"])
        say(not gaps and not nohere, "I-2", "story of %s: inputs used and here, no gap to the delivered data" % f
            + (": " + "; ".join(gaps[:3]) if gaps else "") + (": here not said for " + ", ".join(nohere[:3]) if nohere else ""))
    except RuntimeError as e:
        say(False, "I-2", str(e))

sys.exit(1 if failed else 0)
