#!/usr/bin/env bash
# Recorder check-out, command line first: the scenarios T1-T19 (ui-design, 09.12.) and T20-T37 (COVERAGE.md, 15.12.)
# as acceptance cases.
# Every act is a `cockpit` verb; the recorder's verbs are `cockpit recorder <command>` (a module, ADR-011, section 5).
# These are acceptance cases: most fail until the module and the backends have what they name. Each case
# prints PASS, FAIL (with the first Then that did not hold, and who builds it), or SKIP (with why).
#
#   acceptance/recorder-checkout/run.sh [T5 T7 ...]       the git backend (default); no network
#   BACKEND=improve acceptance/recorder-checkout/run.sh   an improve server, from the environment (improve.sh, README.md)
#
# Needs go, git, python3, sh, awk. Writes only below .work/ here, and results/RESULTS.md.
# Synthetic fixture: two people, user-a and user-b; small sh scripts stand in for R; a fake nmfe75.
set -uo pipefail
HERE="$(cd "$(dirname "$0")" && pwd)"
REPO="$(cd "$HERE/../.." && pwd)"
BACKEND="${BACKEND:-git}"
WORK="$HERE/.work"
RESULTS="$HERE/results/RESULTS.md"
ONLY=" $* "

rm -rf "$WORK"; mkdir -p "$WORK/bin" "$HERE/results"
( cd "$REPO/recorder" && go build -o "$WORK/bin/cockpit" ./presets/recorder/cockpit ) || { echo "build failed" >&2; exit 2; }
COCKPIT="$WORK/bin/cockpit"
export PATH="$WORK/bin:$PATH" GIT_CONFIG_NOSYSTEM=1

# ---------------------------------------------------------------- the fake NONMEM
# nmfe75 <model.mod> <out.lst>: reads $DATA and `; based_on:` like the real shim would see them, writes .lst and
# .ext beside the model, and a line per run to .work/nmfe.log. It never fails on its own.
cat > "$WORK/bin/nmfe75" <<'SH'
#!/bin/sh
mod=$1; lst=$2; dir=$(dirname "$mod"); base=$(basename "$mod" .mod)
data=$(sed -n 's/^\$DATA[[:space:]]*\([^[:space:]]*\).*/\1/p' "$mod")
cat "$dir/$data" >/dev/null 2>&1 || cat "$data" >/dev/null 2>&1 || { echo "nmfe75: cannot open $data" >&2; exit 1; }
rows=$(cat "$dir/$data" 2>/dev/null || cat "$data" | wc -l)
{ echo "model $base"; echo "data $data"; cksum < "$mod"; } > "$lst"
printf 'ITERATION OBJ\n0 %s\n' "$(cksum < "$mod" | cut -c1-5)" > "$dir/$base.ext"
echo "$base $data" >> "${NMFE_LOG:-/dev/null}"
SH
chmod +x "$WORK/bin/nmfe75"
export NMFE_LOG="$WORK/nmfe.log"
SHIM=""
command -v gcc >/dev/null && gcc -shared -fPIC -O2 -o "$WORK/libktontrace.so" "$REPO/recorder/shim/ktontrace.c" -ldl 2>/dev/null && SHIM="$WORK/libktontrace.so"

# ---------------------------------------------------------------- report
: > "$WORK/results.tsv"
CASE="" BK="" FAILED="" WHY="" OWNER=""
begin() { CASE=$1; FAILED=""; WHY=""; OWNER=""; printf '\n=== %s (%s): %s\n' "$1" "$BACKEND" "$2"; }
# then <owner> <what> <command...>: one Then; the case fails at the first that does not hold.
then_() {
  local owner=$1 what=$2; shift 2
  [ -n "$FAILED" ] && { printf '   - (not checked) %s\n' "$what"; return 0; }
  if ( "$@" ) >"$WORK/then.out" 2>&1; then printf '   + %s\n' "$what"
  else FAILED=1; WHY=$what; OWNER=$owner; printf '   x %s  [%s]\n' "$what" "$owner"; sed 's/^/     | /' "$WORK/then.out" | head -6; fi
}
end_() {
  local v=PASS; [ -n "$FAILED" ] && v=FAIL
  printf '%s\t%s\t%s\t%s\t%s\n' "$CASE" "$BACKEND" "$v" "$WHY" "$OWNER" >> "$WORK/results.tsv"
}
skip() { printf '\n=== %s (%s): SKIP %s\n' "$1" "$BACKEND" "$2"; printf '%s\t%s\tSKIP\t%s\t\n' "$1" "$BACKEND" "$2" >> "$WORK/results.tsv"; }
wanted() { [ "$ONLY" = "  " ] || [[ "$ONLY" == *" $1 "* ]]; }

# json <file> <python expression over j>: holds when the expression is true for the parsed file.
json() { python3 -I -c 'import json,sys; j=json.load(open(sys.argv[1])); sys.exit(0 if eval(sys.argv[2]) else 1)' "$1" "$2"; }
# runs <dir> <command...>: the command succeeds in dir; its output in .work/out
runs() { local d=$1; shift; ( cd "$d" && "$@" ) >"$WORK/out" 2>&1 || { cat "$WORK/out"; return 1; }; }
# refuses <dir> <command...>: the command exits non-zero in dir; its output in .work/out
refuses() { # a refusal counts only from a cockpit that has the recorder module (an unknown verb is no refusal)
  local d=$1; shift
  "$COCKPIT" recorder help >/dev/null 2>&1 || { echo "no recorder module in this cockpit: cockpit recorder is unknown"; return 1; }
  if ( cd "$d" && "$@" ) >"$WORK/out" 2>&1; then echo "exit 0, expected a refusal"; cat "$WORK/out"; return 1; fi
  if grep -q 'the recorder module has no command' "$WORK/out"; then echo "an unknown recorder command, not a refusal:"; head -2 "$WORK/out"; return 1; fi
}
says() { grep -q -- "$1" "$WORK/out" || { echo "output does not say: $1"; cat "$WORK/out"; return 1; }; }
unchanged() { [ "$(cd "$1" && git status --porcelain | grep -v '^?? .kton/local' )" = "" ] || { (cd "$1" && git status --short); return 1; }; }
# story_based_on <story.json> <own id>: every basedOn value in the story names no foton but its own (a root)
root_story() { python3 -I -c '
import json, sys
j = json.load(open(sys.argv[1])); own = sys.argv[2]; found = []
def walk(x):
    if isinstance(x, dict):
        for k, v in x.items():
            if k == "basedOn": found.append(json.dumps(v))
            walk(v)
    elif isinstance(x, list):
        for v in x: walk(v)
walk(j)
import re
ownhex = own.split(":")[-1]
bad = [f for f in found if any(h != ownhex for h in re.findall(r"[0-9a-f]{64}", f))]
sys.exit(0 if found and not bad else 1)' "$1" "$2"; }
# story_is_root <dir> <file> <foton>: the story of file names no based-on but the foton itself (root_story is a
# function of this shell, so not inside sh -c)
story_is_root() { ( cd "$1" && $R story "$2" --json > "$WORK/s1.json" ) && root_story "$WORK/s1.json" "$3"; }
# committed_claims <repo>: the statements of the claims the last commit added to the nekton store, one JSON line
# each (the store keeps each in its envelope, base64; a grep over the raw diff sees none of its words)
committed_claims() { ( cd "$1" && git show --format= HEAD -- .kton/nekton ) | python3 -I -c '
import base64, json, sys
for l in sys.stdin:
    if not l.startswith("+{"):
        continue
    try:
        print(base64.b64decode(json.loads(l[1:])["envelope"]["payload"]).decode(errors="replace"))
    except Exception:
        pass'; }
# differs_committed <repo> <step> [<file>]: one of the last three commits names the reproduction, and the last added a differs claim (pmx/differs) about step, naming
# file among the outputs that differ when given
differs_committed() { # (set -o pipefail: a grep -q that stops early fails its writer, so the text is read first)
  local log claims; log=$(cd "$1" && git log -3 --format=%s); claims=$(committed_claims "$1")
  grep -q reproduces <<<"$log" || { echo "no commit of the last three names the reproduction"; return 1; }
  grep '/pmx/differs' <<<"$claims" | grep "${2#sha256:}" | grep -q -- "${3:-differs}" || { echo "no differs claim about $2${3:+ naming $3} in the last commit:"; echo "$claims"; return 1; }; }
same() { cmp -s "$1" "$2" || { echo "$1 differs from $2"; return 1; }; }
absent() { [ ! -e "$1" ] || { echo "$1 exists"; return 1; }; }
present() { [ -e "$1" ] || { echo "$1 missing"; return 1; }; }
# based_on <dir> <new foton> <earlier foton>: the new foton names the earlier one as its based-on, signed into its
# corpus like '; based_on:' (K3, decided by ui-design 09.12.), not as a separate claim
based_on() {
  [ -n "$2" ] && [ -n "$3" ] || { echo "based_on: a foton id is missing (the publish before failed)"; return 1; }
  python3 -I - "$1" "$2" "$3" <<'PY'
import base64, hashlib, json, os, re, sys
root, new, old = sys.argv[1], sys.argv[2].split(":")[-1], sys.argv[3].split(":")[-1]
own = os.path.join(root, ".kton", "plankton", "objects", "sha256", new + ".json")
text = open(own, errors="replace").read() if os.path.exists(own) else ""
try:  # the signed statement is the envelope's payload, base64
    text += base64.b64decode(json.loads(text)["envelope"]["payload"]).decode(errors="replace")
except Exception:
    pass
if old in text:
    sys.exit(0)
# the corpus is signed as an input manifest (corpus/<signer>-<n>.json) with its hash: read it here, if its bytes
# are the ones the record names
for path in sorted(set(re.findall(r"corpus/[A-Za-z0-9._-]+\.json", text))):
    f = os.path.join(root, path)
    if os.path.exists(f):
        b = open(f, "rb").read()
        if hashlib.sha256(b).hexdigest() in text and old in b.decode(errors="replace"):
            sys.exit(0)
print("foton", new[:12], "does not name", old[:12], "(nor its corpus)"); sys.exit(1)
PY
}

# ---------------------------------------------------------------- the people and the pipeline
ORIGIN="$WORK/origin.git"
# in_branch_scope <repo> <n>: the claims of the last n commits are all in the scope branch/<checked-out branch>, the
# file its seed made (a scope's file is named by its seed claim); not merely somewhere other than unscoped.
in_branch_scope() {
  # the last <n> commits wrote their claims into one scope file, and that scope's genesis names branch/<branch>
  # (seeded by hand, or by the first claim with claims.defaultScope "branch": ADR-031, seed + claim in one commit)
  ( cd "$1" && b=$(git branch --show-current) &&
    got=$(for c in $(git log -"$2" --format=%H); do git show --name-only --format= "$c" -- .kton/nekton/objects/scope; done | sort -u) &&
    [ -n "$got" ] && [ "$(printf '%s\n' "$got" | wc -l)" -eq 1 ] &&
    head -1 "$got" | python3 -I -c 'import base64,json,sys; p=json.loads(base64.b64decode(json.loads(sys.stdin.readline())["envelope"]["payload"])); sys.exit(0 if p["predicate"].get("scope")==sys.argv[1] and p["predicate"].get("genesis") else 1)' "branch/$b" )
}
person() { # person <user> -> exports HOME and git identity for that user
  export HOME="$WORK/home-$1" GIT_AUTHOR_NAME=$1 GIT_AUTHOR_EMAIL=$1@example.invalid GIT_COMMITTER_NAME=$1 GIT_COMMITTER_EMAIL=$1@example.invalid
  mkdir -p "$HOME"
}
# checkout_of <user> <dir>: a clone of origin on the user's own branch, with the user's key
clone_for() {
  local u=$1 d=$2
  person "$u"
  git clone -q "$ORIGIN" "$d" && ( cd "$d" && git checkout -q -B "$u" && { "$COCKPIT" keygen "$u" >/dev/null 2>&1 || true; } \
    && git add .kton/keys && git commit -q -m "keys of $u" ) >/dev/null 2>&1 || return 1
  # every case starts the user's branch fresh from main: it replaces an earlier case's on origin (else every later push
  # from this checkout is rejected), and a push that still fails, fails loudly
  ( cd "$d" && git push -q -f -u origin "$u" ) >/dev/null 2>&1 || { echo "clone_for: the push of $u's branch to origin failed" >&2; return 1; }
}
pub() { # pub <dir> <command> --in ... --out ...: run the step, then publish it; prints the foton id
  local d=$1 cmd=$2; shift 2
  ( cd "$d" && sh -c "$cmd" && "$COCKPIT" publish "$@" -- $cmd ) > "$WORK/pub.out" 2>&1 || { cat "$WORK/pub.out" >&2; return 1; }
  sed -n 's/^record *\(sha256:[0-9a-f]*\).*/\1/p' "$WORK/pub.out" | head -1
}

world() { # the published pipeline of user-a: QC, EDA v1, run1, run2 (+ EDA v2 kept aside)
  person user-a
  git init -q --bare -b main "$ORIGIN"
  local m="$WORK/main"
  git clone -q "$ORIGIN" "$m" 2>/dev/null
  ( cd "$m" && git commit -q --allow-empty -m init && git push -q origin main && "$COCKPIT" init >/dev/null 2>&1 && "$COCKPIT" recorder record on >/dev/null \
    && mkdir -p data/raw R models && printf 'ID,TIME,DV\n1,0,0\n1,1,5\n1,2,3\n2,0,0\n2,1,7\n' > data/raw/pk_analysis.csv \
    && cat > R/02_qc.R <<'SH' && cat > R/03_eda.R <<'SH' && cat > models/run1.mod <<'NM' && cat > models/run2.mod <<'NM' \
    && git add -A && git commit -q -m "the pipeline (delivered data, scripts, models)" && git push -q origin main ) >/dev/null 2>&1
mkdir -p figures/qc
awk -F, 'NR>1{n++} END{print "rows," n}' data/raw/pk_analysis.csv > figures/qc/qc.csv
SH
mkdir -p figures/eda data/derived
awk -F, 'NR>1{print $1}' data/raw/pk_analysis.csv | sort -u > figures/eda/ids.txt
awk -F, 'NR>1 && $3>m{m=$3} END{print m}' data/raw/pk_analysis.csv > figures/eda/cmax.txt
awk -F, 'NR>1{n++} END{print n}' data/raw/pk_analysis.csv > figures/eda/n.txt
awk -F, 'NR==1 || $2>0' data/raw/pk_analysis.csv > data/derived/pk_obs.csv
SH
$PROBLEM base model
$DATA ../data/derived/pk_obs.csv
NM
; based_on: run1
$PROBLEM run1 with IIV on V
$DATA ../data/derived/pk_obs.csv
NM
  A="$WORK/a"; clone_for user-a "$A"
  QC=$(pub "$A" "sh R/02_qc.R" --in data/raw/pk_analysis.csv --in R/02_qc.R --out figures/qc/qc.csv) || return 1
  EDA1=$(pub "$A" "sh R/03_eda.R" --in data/raw/pk_analysis.csv --in R/03_eda.R --out figures/eda/ids.txt \
    --out figures/eda/cmax.txt --out figures/eda/n.txt --out data/derived/pk_obs.csv) || return 1
  RUN1=$(pub "$A" "nmfe75 models/run1.mod models/run1.lst" --in models/run1.mod --in data/derived/pk_obs.csv --out models/run1.lst --out models/run1.ext) || return 1
  RUN2=$(pub "$A" "nmfe75 models/run2.mod models/run2.lst" --in models/run2.mod --in data/derived/pk_obs.csv --out models/run2.lst --out models/run2.ext) || return 1
  # run2's files as run2 used and wrote them, before EDA v2 changes the dataset (T5 compares with these)
  AT2="$WORK/at-run2"
  ( cd "$A" && for f in models/run2.mod models/run2.lst data/derived/pk_obs.csv figures/eda/ids.txt; do
      mkdir -p "$AT2/$(dirname "$f")" && cp "$f" "$AT2/$f"; done ) || return 1
  # T3's When, done here so that every case meets the same world: user-a changes 03_eda.R and publishes EDA v2
  # v2 changes the script and its dataset (late samples only), so v1's and v2's outputs differ
  ( cd "$A" && sed -i 's/sort -u/sort -un/; s/\$2>0/\$2>1/' R/03_eda.R ) || return 1
  EDA2=$(pub "$A" "sh R/03_eda.R" --in data/raw/pk_analysis.csv --in R/03_eda.R --out figures/eda/ids.txt \
    --out figures/eda/cmax.txt --out figures/eda/n.txt --out data/derived/pk_obs.csv) || return 1
  ( cd "$A" && git push -q origin user-a ) >/dev/null 2>&1
  echo "world: QC $QC EDA1 $EDA1 RUN1 $RUN1 RUN2 $RUN2 EDA2 $EDA2"
  [ -n "$QC" ] && [ -n "$EDA1" ] && [ -n "$RUN1" ] && [ -n "$RUN2" ] && [ -n "$EDA2" ]
}
fresh_b() { # fresh_b [untrusted]: a fresh checkout of user-b, reading user-a's branch (a git source naming it, K4)
  B="$WORK/b-$CASE"; rm -rf "$B"; clone_for user-b "$B"
  python3 -I - "$B/.kton/cockpit.config.json" "$ORIGIN" <<'PY'
import json, sys
p, origin = sys.argv[1], sys.argv[2]
j = json.load(open(p))
j.setdefault("federation", {})["sources"] = [{"name": "user-a", "remote": origin, "branch": "user-a"}]
open(p, "w").write(json.dumps(j, indent=2) + "\n")
PY
  # user-b trusts user-a's keys, once, as a person does for each team member (MH 09.12.); T19 does not
  if [ "${1:-}" != untrusted ]; then ( cd "$B" && "$COCKPIT" trust add user-a "$A" --yes >/dev/null 2>&1 ); fi
  ( cd "$B" && git add .kton/cockpit.config.json && { [ ! -d .kton/keys/user-a ] || git add .kton/keys/user-a; } && git commit -qm "read user-a's branch${1:+ (not trusted)}" && git push -q ) >/dev/null 2>&1
}

if [ "$BACKEND" = improve ]; then
  RESULTS="$HERE/results/RESULTS-improve.md"
  . "$HERE/improve.sh"
  if why=$(improve_ready); then
    world_improve || { echo "the improve fixture could not be built" >&2; exit 2; }
    cases_improve
  else
    for t in T1 T2 T3 T4 T5 T6 T7 T8 T9 T10 T11 T12 T13 T14 T15 T16 T17 T18 T19 T20 T21 T22 T23 T24 T25 T26 T27 T28 T29 T30 T31 T32 T33 T34 T35 T36 T37; do
      wanted $t && skip $t "no improve server: $why (README.md)"
    done
  fi
  BACKEND_READY=""
else
  world || { echo "the fixture could not be built" >&2; exit 2; }
  BACKEND_READY=1
fi
[ -n "$BACKEND_READY" ] && { A="$WORK/a"; AT2="$WORK/at-run2"; }
R="$COCKPIT recorder"

# ---------------------------------------------------------------- the scenarios (git)
[ -n "$BACKEND_READY" ] && {

if wanted T1; then begin T1 "first publish"
  then_ core "QC and EDA are signed fotons on user-a's branch (as today)" test -n "$QC" -a -n "$EDA1"
  then_ recorder "the recorder module is there: cockpit recorder answers" runs "$A" $R help
  then_ recorder "story of EDA's output names EDA's foton" sh -c "cd '$A' && $R story figures/eda/ids.txt --json > '$WORK/s.json' && python3 -I -c \"import json,sys; j=json.load(open('$WORK/s.json')); sys.exit(0 if '$EDA1' in json.dumps(j) else 1)\""
  end_
fi

if wanted T2; then skip T2 "improve only (trees per output folder); git has no trees"; fi

if wanted T3; then begin T3 "a new version, based on the earlier foton"
  then_ core "EDA v2 is a new foton" test -n "$EDA2" -a "$EDA2" != "$EDA1"
  then_ "recorder (K3: corpus)" "EDA v2 is signed as based on EDA v1 (in its corpus)" based_on "$A" "$EDA2" "$EDA1"
  then_ recorder "story of R/03_eda.R --json says based on EDA v1" sh -c "cd '$A' && $R story R/03_eda.R --json > '$WORK/s.json' && grep -q '$EDA1' '$WORK/s.json'"
  end_
fi

if wanted T4; then begin T4 "NONMEM: run2 derived from run1"
  then_ core "run1 and run2 are fotons" test -n "$RUN1" -a -n "$RUN2"
  then_ "recorder (K3: corpus)" "run2 is signed as based on run1 (from '; based_on: run1')" based_on "$A" "$RUN2" "$RUN1"
  then_ recorder "story of models/run2.lst --json names run1 as based-on" sh -c "cd '$A' && $R story models/run2.lst --json > '$WORK/s.json' && grep -q '$RUN1' '$WORK/s.json'"
  then_ recorder "run1 is a root: its story's basedOn names no other foton" story_is_root "$A" models/run1.lst "$RUN1"
  end_
fi

if wanted T5; then begin T5 "check out run2 with its outputs"
  fresh_b
  then_ "recorder (core K1a, K1b)" "checkout run2 imports it: exit 0" runs "$B" $R checkout "$RUN2"
  then_ "recorder (core K1a, K1b)" "run2's inputs and outputs are at their paths, same bytes as user-a's" sh -c "cmp '$AT2/models/run2.mod' '$B/models/run2.mod' && cmp '$AT2/models/run2.lst' '$B/models/run2.lst' && cmp '$AT2/data/derived/pk_obs.csv' '$B/data/derived/pk_obs.csv'"
  then_ "recorder (core K1a, K1b)" "the steps run2 rests on came too: EDA's outputs" sh -c "cmp '$AT2/figures/eda/ids.txt' '$B/figures/eda/ids.txt'"
  then_ "recorder (core K1a, K1b)" "one import commit on user-b's branch naming run2's foton" sh -c "cd '$B' && git log -1 --format=%B | grep -q '$RUN2' && git log -1 --format=%B | grep -qi import"
  then_ "recorder (core K1a, K1b)" "the claims stay in user-a's subscope: the import commit touches no nekton file of user-a's branch" bash -c "cd '$B' && git fetch -q origin && a=\$(git ls-tree -r --name-only origin/user-a -- .kton/nekton | sort) && c=\$(git show --name-only --format= HEAD -- .kton/nekton | sort) && test -z \"\$(comm -12 <(echo \"\$a\") <(echo \"\$c\") | grep .)\""
  then_ recorder "the manifest .kton/local/checkouts.json has a line per file: path, step, version, hash, when, tree, call" sh -c "python3 -I -c \"import json,sys; L=[json.loads(x) for x in open('$B/.kton/local/checkouts.json') if x.strip()]; sys.exit(0 if L and all(all(k in l for k in ('path','step','version','hash','when','tree','call')) for l in L) and any(l['path']=='models/run2.lst' for l in L) else 1)\""
  then_ recorder "checkout --list --json names each file's step and version" sh -c "cd '$B' && $R checkout --list --json > '$WORK/l.json' && python3 -I -c \"import json,sys; j=json.load(open('$WORK/l.json')); s=json.dumps(j); sys.exit(0 if 'models/run2.lst' in s and '$RUN2' in s and '$EDA1' in s else 1)\""
  end_
fi

if wanted T6; then begin T6 "check out inputs only: the next run is a child"
  fresh_b
  then_ "recorder (core K1a, K1b)" "checkout --inputs-only: exit 0" runs "$B" $R checkout "$RUN2" --inputs-only
  then_ "recorder (core K1a, K1b)" "the model and its data are here" sh -c "test -f '$B/models/run2.mod' -a -f '$B/data/derived/pk_obs.csv'"
  then_ "recorder (core K1a, K1b)" "run2's outputs are not here" absent "$B/models/run2.lst"
  person user-b
  ( cd "$B/models" && nmfe75 run2.mod run2.lst ) >/dev/null 2>&1
  CHILD=$(pub "$B" "nmfe75 models/run2.mod models/run2.lst" --in models/run2.mod --in data/derived/pk_obs.csv --out models/run2.lst --out models/run2.ext 2>/dev/null)
  then_ core "the new run is a foton" test -n "$CHILD"
  then_ "recorder (K3: corpus)" "the new run is based on run2's foton" based_on "$B" "$CHILD" "$RUN2"
  end_
fi

if wanted T7; then begin T7 "clash: EDA v2 here, run2 used v1"
  fresh_b
  person user-b
  ( cd "$B" && git fetch -q origin && git checkout -q origin/user-a -- R/03_eda.R figures/eda data/derived && git commit -qm "EDA v2 here" ) >/dev/null 2>&1
  then_ "recorder (core K2a)" "checkout with no choice exits non-zero" refuses "$B" $R checkout "$RUN2"
  then_ "recorder (core K2a)" "it lists R/03_eda.R with --take/--keep" sh -c "grep -q 'R/03_eda.R' '$WORK/out' && grep -q -- '--take' '$WORK/out' && grep -q -- '--keep' '$WORK/out'"
  then_ "recorder (core K2a)" "nothing was written" unchanged "$B"
  then_ "recorder (core K2a)" "--keep R/03_eda.R: run2 comes, EDA stays v2" sh -c "cd '$B' && $R checkout '$RUN2' --keep R/03_eda.R >/dev/null && grep -q 'sort -un' R/03_eda.R && test -f models/run2.lst"
  then_ recorder "the story of run2 names EDA v1 (used) and EDA v2 (here)" sh -c "cd '$B' && $R story models/run2.lst --json > '$WORK/s.json' && grep -q '$EDA1' '$WORK/s.json' && grep -q '$EDA2' '$WORK/s.json'"
  end_
fi

if wanted T8; then begin T8 "publish first"
  fresh_b
  person user-b
  ( cd "$B" && echo '# local edit, not published' >> R/03_eda.R ) >/dev/null 2>&1
  then_ "recorder (core K2a)" "checkout --take R/03_eda.R over an unpublished change is refused" refuses "$B" $R checkout "$RUN2" --take R/03_eda.R
  then_ "recorder (core K2a)" "it says: publish first" says "publish first"
  then_ "recorder (core K2a)" "the local change is still there, nothing set aside" sh -c "grep -q '# local edit, not published' '$B/R/03_eda.R' && ! ls '$B'/.kton/local | grep -qi aside"
  end_
fi

if wanted T9; then begin T9 "derived across folders"
  fresh_b
  then_ "recorder (core K1a, K1b)" "checkout run2" runs "$B" $R checkout "$RUN2"
  person user-b
  mkdir -p "$B/models/iiv/run3"
  printf '; based_on: run2\n$PROBLEM run3\n$DATA ../../../data/derived/pk_obs.csv\n' > "$B/models/iiv/run3/run3.mod"
  RUN3=$(pub "$B" "nmfe75 models/iiv/run3/run3.mod models/iiv/run3/run3.lst" --in models/iiv/run3/run3.mod --in data/derived/pk_obs.csv --out models/iiv/run3/run3.lst --out models/iiv/run3/run3.ext 2>/dev/null)
  then_ core "run3 is a foton" test -n "$RUN3"
  then_ "recorder (K3: corpus)" "run3 is based on run2's foton (user-a's)" based_on "$B" "$RUN3" "$RUN2"
  end_
fi

if wanted T10; then begin T10 "in-place edit of a checked-out model"
  fresh_b
  then_ "recorder (core K1a, K1b)" "checkout run2" runs "$B" $R checkout "$RUN2"
  person user-b
  ( cd "$B/models" && echo '$OMEGA 0.1' >> run2.mod ) 2>/dev/null
  V2=$(pub "$B" "nmfe75 models/run2.mod models/run2.lst" --in models/run2.mod --in data/derived/pk_obs.csv --out models/run2.lst --out models/run2.ext 2>/dev/null)
  then_ core "the rerun is a foton" test -n "$V2"
  then_ "recorder (K3: corpus)" "the rerun is based on run2's imported foton (a new version of run2)" based_on "$B" "$V2" "$RUN2"
  then_ recorder "checkout --list moves models/run2.lst to the new version" sh -c "cd '$B' && $R checkout --list --json | grep -q '$V2'"
  end_
fi

if wanted T11; then skip T11 "the nmfe75 shim in improve (C3, C4); in git the local shim's based-on is T10"; fi

if wanted T12; then begin T12 "a newer version of what is checked out"
  fresh_b
  then_ "recorder (core K1a, K1b)" "checkout run2" runs "$B" $R checkout "$RUN2"
  person user-a
  ( cd "$A/models" && echo '$THETA 2' >> run2.mod ) 2>/dev/null
  RUN2V2=$(pub "$A" "nmfe75 models/run2.mod models/run2.lst" --in models/run2.mod --in data/derived/pk_obs.csv --out models/run2.lst --out models/run2.ext 2>/dev/null)
  ( cd "$A" && git push -q origin user-a ) >/dev/null 2>&1
  person user-b
  then_ core "user-a's run2 v2 is a foton" test -n "$RUN2V2"
  then_ recorder "checkout --list says newer: run2 has a version after the one here" sh -c "cd '$B' && $R checkout --list --json | grep -q '$RUN2V2'"
  then_ recorder "and that it came from branch user-a (another branch than user-b's)" sh -c "cd '$B' && $R checkout --list --json | python3 -I -c \"import json,sys; fs=json.load(sys.stdin)['files']; sys.exit(0 if any(f.get('newerBranch',{}).get('$RUN2V2')=='user-a' for f in fs) else 1)\" && $R checkout --list | grep -q 'from branch user-a'"
  # kton-review #645: a newer version read from the branch I write on names no branch (here: a local branch user-a)
  then_ recorder "and from my own branch it names none" sh -c "cd '$B' && git checkout -q -b user-a && $R checkout --list --json > '$WORK/l.json'; $R checkout --list > '$WORK/l.txt'; git checkout -q user-b && git branch -q -D user-a && grep -q '$RUN2V2' '$WORK/l.json' && ! grep -q newerBranch '$WORK/l.json' && ! grep -q 'from branch' '$WORK/l.txt'"
  then_ "recorder (core K2a)" "switching to it follows the clash rules (runs, or lists clashes and exits non-zero)" sh -c "cd '$B' && { $R checkout '$RUN2V2' > '$WORK/sw.out' 2>&1 || grep -q -- '--take' '$WORK/sw.out'; }"
  end_
fi

if wanted T13; then begin T13 "compare a file with the version a run used"
  fresh_b
  person user-b
  ( cd "$B" && git fetch -q origin && git checkout -q origin/user-a -- R/03_eda.R figures/eda data/derived && git commit -qm "EDA v2 here" ) >/dev/null 2>&1
  then_ recorder "compare R/03_eda.R <EDA v1> --json: exit 0" sh -c "cd '$B' && $R compare R/03_eda.R '$EDA1' --json > '$WORK/c.json'"
  then_ recorder "it holds the script diff" json "$WORK/c.json" "'diff' in json.dumps(j) and 'sort -un' in json.dumps(j)"
  then_ recorder "outputs same or differ, per file" json "$WORK/c.json" "'figures/eda/ids.txt' in json.dumps(j)"
  then_ recorder "and the environment" json "$WORK/c.json" "'environment' in json.dumps(j)"
  end_
fi

if wanted T14; then begin T14 "open a version read-only"
  fresh_b
  person user-b
  ( cd "$B" && git fetch -q origin && git checkout -q origin/user-a -- R/03_eda.R figures/eda data/derived && git commit -qm "EDA v2 here" ) >/dev/null 2>&1
  then_ recorder "open R/03_eda.R@<EDA v1> prints a path" sh -c "cd '$B' && $R open 'R/03_eda.R@$EDA1' > '$WORK/p' && test -s '$WORK/p'"
  then_ recorder "the copy is outside the folder, read-only, and is v1" sh -c "p=\$(tail -1 '$WORK/p'); case \"\$p\" in /*) ;; *) echo 'not an absolute path'; exit 1;; esac; p=\$(realpath \"\$p\"); case \"\$p\" in '$B'/*) exit 1;; esac; test ! -w \"\$p\" && ! grep -q 'sort -un' \"\$p\""
  then_ recorder "the folder is unchanged" unchanged "$B"
  end_
fi

if wanted T15; then begin T15 "put back QC and EDA"
  # run3 reads EDA's dataset, which came by the check-out (the scenario's pk_analysis.csv is delivered on main
  # here, so the known read the warning must name is EDA's data/derived/pk_obs.csv)
  fresh_b
  then_ "recorder (core K1a, K1b)" "checkout QC and EDA" sh -c "cd '$B' && $R checkout '$QC' >/dev/null && $R checkout '$EDA1' >/dev/null"
  person user-b
  mkdir -p "$B/models/iiv/run3"
  printf '$PROBLEM run3\n$DATA ../../../data/derived/pk_obs.csv\n' > "$B/models/iiv/run3/run3.mod"
  RUN3=$(pub "$B" "nmfe75 models/iiv/run3/run3.mod models/iiv/run3/run3.lst" --in models/iiv/run3/run3.mod --in data/derived/pk_obs.csv --out models/iiv/run3/run3.lst 2>/dev/null)
  then_ core "run3 is a foton" test -n "$RUN3"
  then_ recorder "checkout --remove <QC> --remove <EDA>: exit 0" runs "$B" $R checkout --remove "$QC" --remove "$EDA1"
  then_ recorder "the warning names only the known read: pk_obs.csv read by run3" sh -c "grep -i warning '$WORK/out' > '$WORK/warn'; grep -q 'pk_obs.csv' '$WORK/warn' && grep -q 'run3' '$WORK/warn' && ! grep -q 'qc.csv' '$WORK/warn'"
  then_ recorder "QC's and EDA's files are gone" sh -c "test ! -e '$B/figures/qc/qc.csv' -a ! -e '$B/figures/eda/ids.txt' -a ! -e '$B/data/derived/pk_obs.csv'"
  then_ "recorder (core K1a, K1b)" "one removing commit naming the check-outs" sh -c "cd '$B' && git log -1 --format=%B | grep -q '$EDA1' && git show --stat HEAD | grep -q 'figures/eda/ids.txt'"
  then_ recorder "run3's own files stay" present "$B/models/iiv/run3/run3.lst"
  end_
fi

if wanted T16; then begin T16 "restore what a run read"
  fresh_b
  then_ "recorder (core K1a, K1b)" "checkout run2, then put back EDA" sh -c "cd '$B' && $R checkout '$RUN2' >/dev/null && $R checkout --remove '$EDA1' >/dev/null"
  person user-b
  then_ shim "the shim is built (gcc)" test -n "$SHIM"
  then_ shim "the rerun fails, and the shim records the failed open of the missing dataset (openfail)" sh -c "cd '$B' && ! KTON_TRACE_LOG='$WORK/trace.tsv' KTON_TRACE_HASH='$B' LD_PRELOAD='$SHIM' nmfe75 models/run2.mod models/run2.lst 2>/dev/null && grep -P '^[^\t]*\t[^\t]*\t[^\t]*\topenfail\t[^\t]*\t[^\t]*pk_obs\.csv' '$WORK/trace.tsv'"
  then_ recorder "restore run2 --json lists what run2 read, before writing" sh -c "cd '$B' && $R restore '$RUN2' --json > '$WORK/r.json'"
  then_ recorder "it offers the dataset with its producing step (EDA v1)" json "$WORK/r.json" "'data/derived/pk_obs.csv' in json.dumps(j) and '$EDA1' in json.dumps(j)"
  then_ recorder "it skips what run2 did not read (QC)" json "$WORK/r.json" "'figures/qc' not in json.dumps(j)"
  then_ recorder "restore with nothing undecided brings the file back" sh -c "cd '$B' && $R restore '$RUN2' >/dev/null && test -f data/derived/pk_obs.csv"
  then_ recorder "a script that never ran: nothing is offered" sh -c "cd '$B' && printf 'cat nowhere.csv\n' > R/never.R && $R restore R/never.R --json > '$WORK/n.json' && python3 -I -c \"import json,sys; j=json.load(open('$WORK/n.json')); sys.exit(0 if not j.get('bring') else 1)\""
  end_
fi

if wanted T17; then begin T17 "story fields"
  # Each branch has its own nekton subscope, branch/<branch>, of the branch written on; nobody names a scope
  # (ui-design 14.12., MH 09.12./11.12.): claims.defaultScope "branch", which cockpit init writes (ADR-031, #625).
  person user-a
  R2=${RUN2V2:-$RUN2} # the version of run2 in user-a's checkout now: T12, when it ran, published v2 there
  then_ core "cockpit init wrote claims.defaultScope branch" sh -c "cd '$A' && grep -q '\"defaultScope\": *\"branch\"' .kton/cockpit.config.json"
  then_ core "user-a says a description and a rationale of run2, no --scope" sh -c "cd '$A' && $COCKPIT say describes '$R2' value='run1 with IIV on V' >/dev/null && $COCKPIT say rationale '$R2' value='IIV needed for V' >/dev/null"
  then_ core "both are claims committed on user-a's branch, naming run2" sh -c "cd '$A' && git log -2 --format=%s | grep -c 'on $R2' | grep -qx 2 && git log -2 --format=%s | grep -q describes && git log -2 --format=%s | grep -q rationale"
  then_ recorder "they are in the branch's own nekton subscope, branch/user-a" in_branch_scope "$A" 2
  then_ recorder "the story says they were said in branch user-a (one branch, however many keys)" sh -c "cd '$A' && $R story models/run2.lst | grep -q 'said in    branch user-a'"
  then_ "recorder (K3: corpus)" "story of models/run2.lst --json reads them back, with based-on" sh -c "cd '$A' && $R story models/run2.lst --json > '$WORK/s.json' && python3 -I -c \"import json,sys; s=json.dumps(json.load(open('$WORK/s.json'))); sys.exit(0 if all(k in s for k in ('run1 with IIV on V','IIV needed for V','basedOn','$RUN1')) else 1)\""
  end_
fi

if wanted T18; then begin T18 "story across branches"
  fresh_b
  then_ "recorder (core K1a, K1b)" "checkout run2" runs "$B" $R checkout "$RUN2"
  then_ "recorder (K3: corpus)" "user-b's story of run2 shows its steps from user-a's branch (run1, through run2's based-on)" sh -c "cd '$B' && $R story models/run2.lst --json > '$WORK/s.json' && grep -q '$RUN1' '$WORK/s.json'"
  end_
fi

if wanted T19; then begin T19 "a step signed by a key not trusted here"
  fresh_b untrusted
  then_ recorder "checkout run2 stops: exit non-zero" refuses "$B" $R checkout "$RUN2"
  then_ "recorder (core K1a)" "it says who signed it and shows the trust command" sh -c "grep -q 'cockpit trust add' '$WORK/out' && grep -qi 'sign' '$WORK/out'"
  then_ "recorder (core K1a)" "nothing was written" unchanged "$B"
  end_
fi

# ---------------------------------------------------------------- T20-T36 (ui-design COVERAGE.md, 15.12.)
# The cases for the proposals in VIEWS, FLOWS, CHECKOUT, WORKSETS and DIAGNOSTIC; they fail until built.
# fresh_a: a fresh checkout of user-a's branch, as user-a (their key), for cases that change user-a's folder
fresh_a() { AA="$WORK/a-$CASE"; rm -rf "$AA"; person user-a; git clone -q -b user-a "$ORIGIN" "$AA" 2>/dev/null
  [ -d "$A/.kton/local" ] && cp -r "$A/.kton/local" "$AA/.kton/"; } # user-a's local identity (which key signs), as on their machine
# traced <dir> <command>: run a command in dir under the shim, into the folder's trace log (how the recorder sees
# unpublished steps); without the shim the case cannot be set up
traced() { [ -n "$SHIM" ] || { echo "no shim (gcc)"; return 1; }
  ( cd "$1" && mkdir -p .kton/local && KTON_TRACE_LOG="$1/.kton/local/trace.tsv" KTON_TRACE_HASH="$1" LD_PRELOAD="$SHIM" sh -c "$2" ); }
# report_from_run1 <dir>: two unpublished steps on run1's output: a figure, then report.html from it
report_from_run1() {
  mkdir -p "$1/R" && printf 'mkdir -p figures/run1\ngrep -c . models/run1.lst > figures/run1/gof.txt\n' > "$1/R/04_gof.R" &&
  printf 'cat figures/run1/gof.txt figures/qc/qc.csv > report.html\n' > "$1/R/05_report.R" &&
  traced "$1" "sh R/04_gof.R" && traced "$1" "sh R/05_report.R"
}

if wanted T20; then begin T20 "check in a result"
  fresh_a; report_from_run1 "$AA" >/dev/null 2>&1
  then_ recorder "the two steps ran under the shim" present "$AA/report.html"
  then_ recorder "check-in report.html --json answers" sh -c "cd '$AA' && $R check-in report.html --json > '$WORK/ci.json'"
  then_ recorder "it lists the 2 unpublished steps, each with its command, inputs and outputs" json "$WORK/ci.json" "len([s for s in j.get('new',[]) if s.get('command') and s.get('inputs') and s.get('outputs')])==2"
  then_ recorder "run1 and QC are listed as already checked in" json "$WORK/ci.json" "'$RUN1' in json.dumps(j.get('checkedIn',j)) and '$QC' in json.dumps(j.get('checkedIn',j))"
  then_ recorder "other changed files are listed as not part of it" sh -c "cd '$AA' && echo x > other.txt && $R check-in report.html --json > '$WORK/ci2.json' && python3 -I -c \"import json,sys; j=json.load(open('$WORK/ci2.json')); sys.exit(0 if 'other.txt' in json.dumps(j.get('notPart',[])) else 1)\""
  then_ recorder "with descriptions: one commit per step on user-a's branch, its description in the message" sh -c "cd '$AA' && rm -f other.txt && n=\$(git rev-list --count HEAD) && $R check-in report.html --describe 'R/04_gof.R=goodness of fit of run1' --describe 'R/05_report.R=the report' >/dev/null && [ \$(( \$(git rev-list --count HEAD) - n )) -ge 2 ] && git log -6 --format=%B | grep -q 'goodness of fit of run1'"
  then_ recorder "nothing else in the folder changed" unchanged "$AA"
  end_
fi

if wanted T21; then begin T21 "a draft from an assistant is not signed"
  fresh_a; report_from_run1 "$AA" >/dev/null 2>&1
  ( cd "$AA" && git status --porcelain ) > "$WORK/st21"
  then_ recorder "the MCP draft (kton_note) for the gof step is stored, marked as drafted" sh -c "cd '$AA' && $R note R/04_gof.R --draft --description 'drafted: gof of run1' --json > '$WORK/d.json' && python3 -I -c \"import json,sys; j=json.load(open('$WORK/d.json')); sys.exit(0 if j.get('drafted') else 1)\""
  then_ recorder "nothing is signed or published by the draft (no commit, the folder as before)" sh -c "cd '$AA' && [ \"\$(git status --porcelain | grep -v '^?? .kton/local')\" = \"\$(grep -v '^?? .kton/local' '$WORK/st21')\" ] && [ \"\$(git log -1 --format=%H)\" = \"\$(git rev-parse origin/user-a)\" ]"
  then_ recorder "check-in without confirming the drafted field refuses and names it" refuses "$AA" $R check-in report.html --describe 'R/05_report.R=the report'
  then_ recorder "it names the unreviewed field" says "unreviewed"
  then_ recorder "after confirming, the claim is signed by user-a only" sh -c "cd '$AA' && $R check-in report.html --confirm-drafts --describe 'R/05_report.R=the report' >/dev/null && git log -1 --format=%B | grep -qi 'user-a'"
  end_
fi

if wanted T22; then begin T22 "select a version"
  fresh_b
  then_ "recorder (core K1a)" "checkout EDA v2" runs "$B" $R checkout "$EDA2" --take R/03_eda.R
  then_ recorder "select EDA@v1 exits 0" runs "$B" $R select "$EDA1"
  then_ recorder "EDA's outputs and script are at v1's bytes" sh -c "cd '$B' && grep -q 'sort -u >' R/03_eda.R && cmp -s figures/eda/ids.txt '$AT2/figures/eda/ids.txt' && cmp -s data/derived/pk_obs.csv '$AT2/data/derived/pk_obs.csv'"
  then_ recorder "checkout --list says EDA v1" sh -c "cd '$B' && $R checkout --list --json | grep -q '$EDA1'"
  then_ recorder "select EDA v2 gives back v2's bytes" sh -c "cd '$B' && $R select '$EDA2' >/dev/null && grep -q 'sort -un' R/03_eda.R"
  end_
fi

if wanted T23; then begin T23 "inputs changed after select"
  fresh_b
  then_ "recorder (core K1a)" "checkout run1 (made from EDA v1's dataset), then EDA v2" sh -c "cd '$B' && $R checkout '$RUN1' >/dev/null && $R checkout '$EDA2' --take data/derived/pk_obs.csv --take R/03_eda.R --take figures/eda/ids.txt --take figures/eda/cmax.txt --take figures/eda/n.txt >/dev/null"
  then_ recorder "select EDA v1 stops: run1's inputs would change; it says so" refuses "$B" $R select "$EDA1"
  then_ recorder "the refusal names run1 and the three choices" sh -c "{ grep -q '$RUN1' '$WORK/out' || grep -q run1 '$WORK/out'; } && grep -q -- --rerun '$WORK/out' && grep -q -- --with-matching '$WORK/out' && grep -q -- --keep-as-is '$WORK/out'"
  then_ recorder "with --keep-as-is, status --json marks run1 inputs changed, with the file" sh -c "cd '$B' && $R select '$EDA1' --keep-as-is >/dev/null && $R status --json > '$WORK/st.json' && python3 -I -c \"import json,sys; s=json.dumps(json.load(open('$WORK/st.json'))); sys.exit(0 if 'inputs changed' in s and 'pk_obs.csv' in s else 1)\""
  end_
fi

if wanted T24; then begin T24 "bring several steps in one act"
  fresh_b
  then_ "recorder (core K1a)" "checkout EDA v2 and run2 in one act, --json lists whose each file becomes" sh -c "cd '$B' && $R checkout '$EDA2' '$RUN2' --json --dry-run > '$WORK/m.json' && python3 -I -c \"import json,sys; s=json.dumps(json.load(open('$WORK/m.json'))); sys.exit(0 if '$EDA2' in s and '$RUN2' in s else 1)\""
  then_ recorder "then both steps' files are there, one commit per step" sh -c "cd '$B' && n=\$(git rev-list --count HEAD) && $R checkout '$EDA2' '$RUN2' --take data/derived/pk_obs.csv >/dev/null && [ \$(( \$(git rev-list --count HEAD) - n )) -ge 2 ] && test -f models/run2.lst"
  end_
fi

if wanted T25; then begin T25 "record it as a version of mine"
  fresh_b; person user-b
  mkdir -p "$B/figures/b"; printf 'echo mine > figures/b/fig.txt\n' > "$B/R/fig_b.R"
  FB=$(pub "$B" "sh R/fig_b.R" --in R/fig_b.R --out figures/b/fig.txt 2>/dev/null)
  then_ core "user-b's figure step is a foton" test -n "$FB"
  then_ recorder "checkout QC --as-version-of <user-b's figure step> exits 0" runs "$B" $R checkout "$QC" --as-version-of "$FB"
  then_ "recorder (K3: corpus)" "the brought step is recorded as a version of user-b's: its record, signed by user-b, is based on user-b's step" sh -c "cd '$B' && $R story figures/qc/qc.csv --json > '$WORK/s25.json' && python3 -I -c \"import json,sys; m=[x for x in json.load(open('$WORK/s25.json'))['steps'] if x.get('role')=='made']; sys.exit(0 if m and any('$FB' in str(b) for b in m[0].get('basedOn') or []) else 1)\""
  B25=$(python3 -I -c "import json; m=[x for x in json.load(open('$WORK/s25.json'))['steps'] if x.get('role')=='made']; print(m[0]['id'] if m else '')" 2>/dev/null)
  then_ "recorder (K3: corpus)" "that based-on is signed into the record (as T33)" based_on "$B" "$B25" "$FB"
  then_ recorder "where a based-on exists already the option is refused" refuses "$B" $R checkout "$EDA2" --as-version-of "$EDA1"
  end_
fi

if wanted T26; then begin T26 "leave kton (git only)"
  fresh_a
  then_ core "delete .kton: git status works, no tracked file but .kton's is missing" sh -c "cd '$AA' && rm -rf .kton && git status --porcelain | grep -v '^ D .kton/' | grep -v '^?? ' | grep -q . && exit 1 || true"
  then_ core "the results are on the branch" sh -c "cd '$AA' && git ls-files | grep -q models/run2.lst && git ls-files | grep -q figures/eda/ids.txt"
  then_ "recorder (#671)" "the descriptions are in commit messages" sh -c "cd '$AA' && git log --format=%B | grep -q 'nmfe75 models/run2.mod'"
  then_ core "the scripts rerun without kton" sh -c "cd '$AA' && env -u LD_PRELOAD sh R/02_qc.R && test -f figures/qc/qc.csv"
  end_
fi

if wanted T27; then begin T27 "record this folder"
  person user-a; F27="$WORK/f27"; rm -rf "$F27"; mkdir -p "$F27/data/raw"; git init -q --bare -b main "$WORK/f27.git"; ( cd "$F27" && git init -q -b main && git remote add origin "$WORK/f27.git" && printf 'data/raw/\n' > .gitignore && echo 'a,b' > data/raw/x.csv && printf 'wc -l data/raw/x.csv > n.txt\n' > count.sh && git add .gitignore count.sh && git commit -qm init && git push -q -u origin main && "$COCKPIT" init >/dev/null 2>&1 ) >/dev/null 2>&1
  then_ recorder "record on exits 0" runs "$F27" $R record on
  then_ shim "the script reading data/raw/x.csv runs under the shim" traced "$F27" "sh count.sh"
  then_ recorder "it is recorded, x.csv known by hash" sh -c "cd '$F27' && $R check-in n.txt --json > '$WORK/c.json' && grep -q \$(sha256sum data/raw/x.csv | cut -c1-64) '$WORK/c.json'"
  then_ recorder "check-in never commits x.csv" sh -c "cd '$F27' && $R check-in n.txt --describe 'count.sh=count' >/dev/null && ! git ls-files | grep -q x.csv"
  ( cd "$F27" && echo 'c,d' > data/y.csv && printf 'wc -c data/y.csv > y.txt\n' > county.sh )
  then_ shim "a script reading data/y.csv, which git does not ignore, runs under the shim" traced "$F27" "sh county.sh"
  then_ recorder "check-in --hash-only never commits y.csv, and the step is checked in" sh -c "cd '$F27' && $R check-in y.txt --hash-only data/y.csv >/dev/null && git ls-files | grep -q '^y.txt' && ! git ls-files | grep -q y.csv"
  then_ recorder "record off: nothing in the folder changes" sh -c "cd '$F27' && s=\$(git status --porcelain) && $R record off >/dev/null && [ \"\$(git status --porcelain)\" = \"\$s\" ]"
  then_ recorder "after record off, a new run is not recorded" sh -c "cd '$F27' && printf 'wc -c data/raw/x.csv > m.txt\n' > count2.sh && KTON_TRACE_LOG='$F27/.kton/local/trace.tsv' KTON_TRACE_HASH='$F27' LD_PRELOAD='$SHIM' sh count2.sh; ! $R check-in m.txt --json 2>/dev/null | grep -q count2.sh"
  end_
fi

if wanted T28; then begin T28 "add a note later"
  fresh_a
  then_ recorder "user-a adds a note on run2, signed" sh -c "cd '$AA' && $R note '$RUN2' 'first look: fine' >/dev/null && $R story models/run2.lst | grep -q 'first look: fine'"
  then_ recorder "user-a edits it before any review" runs "$AA" $R note "$RUN2" --edit "first look: fine, OFV ok"
  ( cd "$AA" && git push -q origin HEAD:user-a ) >/dev/null 2>&1
  fresh_b; person user-b
  then_ core "user-b reviews run2 from their checkout (a review statement, user-b's key)" sh -c "cd '$B' && $COCKPIT say reviews '$RUN2' value='checked' >/dev/null && git push -q"
  person user-a
  # user-a trusts user-b's key (T19: an untrusted key's claims are left out)
  then_ recorder "user-a's folder sees user-b's review" sh -c "cd '$AA' && $COCKPIT federation add user-b '$B' >/dev/null 2>&1; $COCKPIT trust add user-b '$B' --yes >/dev/null 2>&1; $R story models/run2.lst | grep -qi 'review'"
  then_ recorder "after user-b's review, user-a's edit is refused" refuses "$AA" $R note "$RUN2" --edit "changed"
  then_ recorder "a new note is added instead, the earlier stays" sh -c "cd '$AA' && $R note '$RUN2' 'second look' >/dev/null && $R story models/run2.lst > '$WORK/s28' && grep -q 'second look' '$WORK/s28' && grep -q 'first look: fine, OFV ok' '$WORK/s28'"
  end_
fi

if wanted T29; then begin T29 "find a story by content"
  fresh_b; E29="$WORK/e29"; rm -rf "$E29"; mkdir -p "$E29"; cp "$A/figures/eda/ids.txt" "$E29/ids.txt" 2>/dev/null
  # the folder gets an origin: cockpit init in a repository without one writes a repo.remote the git backend refuses
  ( cd "$E29" && git init -q && git remote add origin "$WORK/e29.git" && "$COCKPIT" init >/dev/null 2>&1; "$COCKPIT" federation add user-a "$A" >/dev/null 2>&1; "$COCKPIT" trust add user-a "$A" --yes >/dev/null 2>&1 ) >/dev/null 2>&1
  then_ recorder "story of the file in an empty folder federated to user-a finds EDA by its hash" sh -c "cd '$E29' && $R story ids.txt --json | grep -q '$EDA2\|$EDA1'"
  then_ recorder "a changed byte finds nothing and says so" sh -c "echo x >> '$E29/ids.txt' && cd '$E29' && $R story '$E29/ids.txt' > '$WORK/s29' 2>&1; ! grep -q '$EDA1\|$EDA2' '$WORK/s29' && grep -qi 'no step\|not known\|nothing' '$WORK/s29'"
  end_
fi

if wanted T30; then begin T30 "hand over for review: refused on git, with the git way"
  fresh_a
  then_ recorder "review --hand-over run1 is refused on git" refuses "$AA" $R review --hand-over "$RUN1"
  then_ recorder "it names the git way (the review into main)" sh -c "grep -qi 'main' '$WORK/out' && grep -qi 'review' '$WORK/out'"
  end_
fi

if wanted T31; then begin T31 "a step made by an assistant"
  fresh_a
  then_ shim "a script run by an assistant session runs under the shim" traced "$AA" "KTON_AGENT=assistant sh R/02_qc.R"
  then_ recorder "the step is marked agent of user-a, waiting for user-a" sh -c "cd '$AA' && $R check-in figures/qc/qc.csv --json > '$WORK/c31.json' && grep -q 'agent of user-a' '$WORK/c31.json' && grep -q 'waiting for user-a' '$WORK/c31.json'"
  end_
fi

if wanted T32; then begin T32 "restore from a failure"
  fresh_b
  then_ "recorder (core K1a)" "checkout run2, then remove EDA" sh -c "cd '$B' && $R checkout '$RUN2' >/dev/null && $R checkout --remove '$EDA1' >/dev/null"
  then_ shim "the rerun fails on the missing dataset" sh -c "! ( cd '$B' && KTON_TRACE_LOG='$B/.kton/local/trace.tsv' KTON_TRACE_HASH='$B' LD_PRELOAD='$SHIM' nmfe75 models/run2.mod models/run2.lst )"
  then_ recorder "status --json shows missing pk_obs.csv made by EDA with the restore command" sh -c "cd '$B' && $R status --json > '$WORK/st.json' && python3 -I -c \"import json,sys; s=json.dumps(json.load(open('$WORK/st.json'))); sys.exit(0 if 'missing' in s and 'pk_obs.csv' in s and '$EDA1' in s and 'restore' in s else 1)\""
  then_ recorder "restore pk_obs.csv brings it and EDA's other outputs" sh -c "cd '$B' && $R restore data/derived/pk_obs.csv >/dev/null && test -f data/derived/pk_obs.csv -a -f figures/eda/ids.txt"
  end_
fi

if wanted T33; then begin T33 "base on"
  fresh_b
  then_ "recorder (#694)" "base-on run2 exits 0" runs "$B" $R base-on "$RUN2"
  then_ recorder "only what run2 read came, not its outputs" sh -c "test -f '$B/models/run2.mod' -a -f '$B/data/derived/pk_obs.csv' -a ! -e '$B/models/run2.lst'"
  person user-b
  sed -i 's/IIV on V/IIV on V and CL/' "$B/models/run2.mod"
  B33=$(pub "$B" "nmfe75 models/run2.mod models/run2.lst" --in models/run2.mod --in data/derived/pk_obs.csv --out models/run2.lst --out models/run2.ext 2>/dev/null)
  then_ "recorder (K3: corpus)" "user-b's rerun is based on run2, signed by user-b" based_on "$B" "$B33" "$RUN2"
  end_
fi

if wanted T34; then begin T34 "a working set"
  fresh_b
  then_ recorder "set add run2 and EDA v2 --with-story, then set checkout: a clash between them is said first" sh -c "cd '$B' && $R set add mine '$RUN2' '$EDA2' --with-story >/dev/null && ! $R set checkout mine > '$WORK/out' 2>&1 && grep -q pk_obs.csv '$WORK/out'"
  end_
fi

if wanted T35; then begin T35 "switch working sets"
  fresh_b
  then_ recorder "two sets; switching away and back keeps a run made on the first" sh -c "cd '$B' && $R set add one '$RUN1' >/dev/null && $R set add two '$QC' >/dev/null && $R set checkout one >/dev/null && echo r > mine.txt && $R set checkout two >/dev/null && $R set checkout one >/dev/null && test -f mine.txt"
  end_
fi

if wanted T37; then begin T37 "a reproduction that differs is signed too (MH 15.12.)"
  fresh_a
  # a signed rerun runs where cockpit run runs: the host executor here, as recordermod's reprosign test
  python3 -I - "$AA/.kton/cockpit.config.json" <<'PY2'
import json, sys
p = sys.argv[1]; j = json.load(open(p))
j.setdefault("execution", {}).update({"executor": "host", "options": {"name": "acceptance-host"}, "network": True})
json.dump(j, open(p, "w"), indent=2)
PY2
  ( cd "$AA" && git commit -qam "run reproductions on the host" ) >/dev/null 2>&1
  printf 'mkdir -p figures/t\ndate +%%s%%N > figures/t/stamp.txt\n' > "$AA/R/stamp.R"
  ST=$(pub "$AA" "sh R/stamp.R" --in R/stamp.R --out figures/t/stamp.txt 2>/dev/null)
  then_ core "a step whose rerun gives other bytes is a foton" test -n "$ST"
  then_ recorder "reproduce --sign --json runs and says differs" sh -c "cd '$AA' && $R reproduce '$ST' --into '$WORK/r37' --sign --json > '$WORK/r37.json' && python3 -I -c \"import json,sys; j=json.load(open('$WORK/r37.json')); sys.exit(0 if any(s.get('result')=='differs' for s in j.get('steps',[])) else 1)\""
  then_ "recorder (--sign tries differing steps; differs admitted)" "a differs claim is committed, naming the step (ADR-037 section 4)" differs_committed "$AA" "$ST"
  then_ "recorder (--sign tries differing steps; differs admitted)" "the claim names the differing step and its files" differs_committed "$AA" "$ST" figures/t/stamp.txt
  then_ recorder "the story of stamp.txt shows the reproduction, differs, by user-a" sh -c "cd '$AA' && $R story figures/t/stamp.txt > '$WORK/s37' && grep -qi 'reproduc' '$WORK/s37' && grep -qi 'differs' '$WORK/s37' && grep -q 'user-a' '$WORK/s37'"
  end_
fi

if wanted T36; then begin T36 "doctor"
  fresh_a
  ( cd "$AA" && find . -path ./.git -prune -o -type f -print0 | sort -z | xargs -0 sha256sum ) > "$WORK/before" 2>/dev/null
  then_ "recorder (doctor)" "doctor --json answers" sh -c "cd '$AA' && $R doctor --json > '$WORK/doc.json'"
  then_ recorder "one answer line and a row per layer with its state and reason" json "$WORK/doc.json" "isinstance(j.get('answer'),str) and {'L1','L2','L3','L4'} <= {c.get('area') for c in j.get('checks',[])} and all(c.get('verdict') and c.get('reason') for c in j['checks'])"
  then_ recorder "no file in the folder changed" sh -c "cd '$AA' && find . -path ./.git -prune -o -type f -print0 | sort -z | xargs -0 sha256sum | diff -q - '$WORK/before' >/dev/null"
  end_
fi
}

# ---------------------------------------------------------------- summary
{
  echo "# Recorder check-out: acceptance results"
  echo
  echo "Made by \`acceptance/recorder-checkout/run.sh\` ($BACKEND backend) from \`$(cd "$REPO" && git rev-parse --short HEAD)\`."
  echo "A case fails at the first Then that does not hold; **owner** says who builds what it needs:"
  echo "recorder = the recorder module (cockpit-runtime), with the core API it needs from kton-cockpit in brackets:"
  echo "K1a fetch and verify a foton's files, K1b an exported foton detail, K2a the working-tree status per path,"
  echo "K3 based-on signed into the new foton's corpus (decided 09.12.), K4 other branches' nekton (#549);"
  echo "core = cockpit today; shim = the recorder's shim. The improve variants need an improve server (README.md)."
  echo
  echo "| case | backend | result | first Then that failed | owner |"
  echo "|---|---|---|---|---|"
  while IFS=$'\t' read -r c b v w o; do echo "| $c | $b | $v | $w | $o |"; done < "$WORK/results.tsv"
} > "$RESULTS"
echo; cat "$RESULTS"
grep -q $'\tFAIL\t' "$WORK/results.tsv" && exit 1 || exit 0
