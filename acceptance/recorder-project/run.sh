#!/usr/bin/env bash
# Whole-project acceptance of the recorder, command line first (ui-design 14.12., MH: the command line solid end
# to end before the extension takes on check-out). A synthetic project (gen.sh, from a seed) is worked through
# start to finish by one or two people with cockpit verbs; after every step check.py checks the invariants
# I-1..I-8. Each project step is one row in results/RESULTS.md: PASS, or FAIL with the first Then that did not
# hold, who builds it, and the single-act case T1-T19 (acceptance/recorder-checkout) it maps to.
#
#   acceptance/recorder-project/run.sh [P1 P2 P6]     the git backend; no network
#   SEED=7 acceptance/recorder-project/run.sh          another project of the same shape
#
# Needs go, git, python3, sh, awk; gcc for the static binary (P1.6 is skipped without it).
# Writes only below .work/ here, and results/RESULTS.md. Synthetic people: user-a, user-b, user-c.
set -uo pipefail
HERE="$(cd "$(dirname "$0")" && pwd)"
REPO="$(cd "$HERE/../.." && pwd)"
WORK="$HERE/.work"
RESULTS="$HERE/results/RESULTS.md"
SEED="${SEED:-1}"
ONLY=" $* "

rm -rf "$WORK"; mkdir -p "$WORK/bin" "$HERE/results"
( cd "$REPO/recorder" && go build -o "$WORK/bin/cockpit" ./presets/recorder/cockpit ) || { echo "build failed" >&2; exit 2; }
COCKPIT="$WORK/bin/cockpit"
R="$COCKPIT recorder"
export PATH="$WORK/bin:$PATH" GIT_CONFIG_NOSYSTEM=1

# The fake NONMEM: nmfe75 <model.mod> <out.lst>, reading $DATA relative to where it runs, the project root
# (as real NONMEM does, and the improve backend binds it). The objective value is a function
# of the model's and the data's bytes, so a rerun on the same inputs gives the same .lst and .ext.
cat > "$WORK/bin/nmfe75" <<'SH'
#!/bin/sh
mod=$1; lst=$2; dir=$(dirname "$mod"); base=$(basename "$mod" .mod)
data=$(sed -n 's/^\$DATA[[:space:]]*\([^[:space:]]*\).*/\1/p' "$mod")
[ -r "$data" ] || { echo "nmfe75: cannot open $data" >&2; exit 1; }
ofv=$(cat "$mod" "$data" | cksum | awk '{printf "%d.%03d", $1 % 1000, $2 % 1000}')
{ echo "model $base"; echo "data $data"; echo "OBJECTIVE FUNCTION VALUE: $ofv"; } > "$lst"
printf 'ITERATION OBJ\n0 %s\n' "$ofv" > "$dir/$base.ext"
SH
chmod +x "$WORK/bin/nmfe75"

# ---------------------------------------------------------------- report
: > "$WORK/results.tsv"
STEP="" FAILED="" WHY="" OWNER="" TCASE=""
begin() { STEP=$1; TCASE=$3; FAILED=""; WHY=""; OWNER=""; printf '\n=== %s: %s  (%s)\n' "$1" "$2" "$3"; }
then_() {
  local owner=$1 what=$2; shift 2
  [ -n "$FAILED" ] && { printf '   - (not checked) %s\n' "$what"; return 0; }
  if ( "$@" ) >"$WORK/then.out" 2>&1; then printf '   + %s\n' "$what"
  else FAILED=1; WHY=$what; OWNER=$owner; printf '   x %s  [%s]\n' "$what" "$owner"; sed 's/^/     | /' "$WORK/then.out" | head -8; fi
}
# inv <dir> [check.py options]: the invariants after a step; a failure names the invariant
inv() {
  local d=$1; shift
  [ -n "$FAILED" ] && { printf '   - (not checked) invariants\n'; return 0; }
  if ( cd "$d" && python3 -I "$HERE/check.py" "$d" --cockpit "$COCKPIT" "$@" ) >"$WORK/inv.out" 2>&1; then
    printf '   + invariants: %s\n' "$(grep -o '^ok *I-[0-9]' "$WORK/inv.out" | awk '{print $2}' | sort -u | paste -sd ' ')"
  else
    local first; first=$(grep -m1 '^FAIL' "$WORK/inv.out")
    FAILED=1; WHY="invariant ${first#FAIL }"; OWNER="recorder (${first:5:3})"
    printf '   x %s  [%s]\n' "$WHY" "$OWNER"; grep '^FAIL' "$WORK/inv.out" | sed 's/^/     | /' | head -6
  fi
}
end_() {
  local v=PASS; [ -n "$FAILED" ] && v=FAIL
  printf '%s\t%s\t%s\t%s\t%s\n' "$STEP" "$v" "$WHY" "$OWNER" "$TCASE" >> "$WORK/results.tsv"
}
skip() { printf '\n=== %s: SKIP %s\n' "$1" "$2"; printf '%s\tSKIP\t%s\t\t%s\n' "$1" "$2" "$3" >> "$WORK/results.tsv"; }
wanted() { [ "$ONLY" = "  " ] || [[ "$ONLY" == *" $1 "* ]]; }
json() { python3 -I -c 'import json,sys; j=json.load(open(sys.argv[1])); sys.exit(0 if eval(sys.argv[2]) else 1)' "$1" "$2"; }
refuses() { local d=$1; shift; if ( cd "$d" && "$@" ) >"$WORK/out" 2>&1; then echo "exit 0, expected a refusal"; cat "$WORK/out"; return 1; fi; }
says() { grep -q -- "$1" "$WORK/out" || { echo "output does not say: $1"; cat "$WORK/out"; return 1; }; }
snap() { python3 -I "$HERE/check.py" "$1" --take-snapshot "$WORK/snap"; }

# ---------------------------------------------------------------- people, checkouts, publishing
ORIGIN="$WORK/origin.git"
person() {
  export HOME="$WORK/home-$1" GIT_AUTHOR_NAME=$1 GIT_AUTHOR_EMAIL=$1@example.invalid GIT_COMMITTER_NAME=$1 GIT_COMMITTER_EMAIL=$1@example.invalid
  mkdir -p "$HOME"
}
clone_for() { # clone_for <user> <dir>: a clone of origin on the user's own branch, with the user's key
  local u=$1 d=$2
  person "$u"
  git clone -q "$ORIGIN" "$d" && ( cd "$d" && git checkout -q -B "$u" && { "$COCKPIT" keygen "$u" >/dev/null 2>&1 || true; } \
    && git add .kton/keys && git commit -q -m "keys of $u" && git push -q -u origin "$u" ) >/dev/null 2>&1
}
reads_a() { # reads_a <dir> [untrusted]: the checkout reads user-a's branch (a git source naming it) and trusts user-a
  local d=$1
  python3 -I - "$d/.kton/cockpit.config.json" "$ORIGIN" <<'PY'
import json, sys
p, origin = sys.argv[1], sys.argv[2]
j = json.load(open(p))
j.setdefault("federation", {})["sources"] = [{"name": "user-a", "remote": origin, "branch": "user-a"}]
open(p, "w").write(json.dumps(j, indent=2) + "\n")
PY
  if [ "${2:-}" != untrusted ]; then ( cd "$d" && "$COCKPIT" trust add user-a "$A" --yes >/dev/null 2>&1 ); fi
  ( cd "$d" && git add .kton/cockpit.config.json && { [ ! -d .kton/keys/user-a ] || git add .kton/keys/user-a; } && git commit -qm "read user-a's branch" && git push -q ) >/dev/null 2>&1
}
pub() { # pub <dir> <command> --in ... --out ...: run the step, then publish it; prints the foton id
  local d=$1 cmd=$2; shift 2
  ( cd "$d" && sh -c "$cmd" && "$COCKPIT" publish "$@" -- $cmd ) > "$WORK/pub.out" 2>&1 || { cat "$WORK/pub.out" >&2; return 1; }
  sed -n 's/^record *\(sha256:[0-9a-f]*\).*/\1/p' "$WORK/pub.out" | head -1
}
published() { [ -n "$1" ] || { echo "the publish gave no foton id"; return 1; }; }
push_a() { ( cd "$A" && git push -q origin user-a ) >/dev/null 2>&1; }

# Every path a step of the project produces (I-2: an input among them must name the version it read).
PRODUCED="data/derived/pk.csv figures/qc/qc.csv figures/eda/summary.csv figures/eda/extra.csv
  models/run1.lst models/run1.ext models/run2.lst models/run2.ext models/run3.lst models/run3.ext models/run10.lst
  models/run10.ext models/run11.lst models/run11.ext models/run20.lst models/run20.ext figures/vpc/vpc.csv
  tables/compare.csv report/report.html tables/static.txt"
nm() { # nm <dir> <run>: publish a NONMEM run
  pub "$1" "nmfe75 models/$2.mod models/$2.lst" --in "models/$2.mod" --in data/derived/pk.csv --out "models/$2.lst" --out "models/$2.ext"
}

# The improve variant (improve.sh): the same project over an improve server from the environment.
if [ "${BACKEND:-git}" = improve ]; then
  RESULTS="$HERE/results/RESULTS-improve.md"
  . "$HERE/improve.sh"
  if why=$(improve_ready); then
    world_project_improve || { echo "the improve project could not be set up" >&2; exit 2; }
    cases_project_improve
  else
    for p in P1 P2 P3 P4 P5 P6 P7; do wanted $p && skip $p "no improve server: $why" ""; done
  fi
  {
    echo "# Recorder whole-project results ($(date -u +%Y-%m-%d), improve, seed $SEED)"
    echo
    echo "From \`acceptance/recorder-project/run.sh\` (BACKEND=improve) on $(cd "$REPO" && git rev-parse --short=8 HEAD), root \`$IROOT\`."
    echo "One row per project step: the first Then that did not hold, who builds it, and the case it maps to."
    echo
    echo "| step | result | first Then that did not hold | owner | case |"
    echo "|---|---|---|---|---|"
    awk -F'\t' '{printf "| %s | %s | %s | %s | %s |\n", $1, $2, $3, $4, $5}' "$WORK/results.tsv"
    echo
    awk -F'\t' '{n[$2]++} END{printf "%d pass, %d fail, %d skip\n", n["PASS"], n["FAIL"], n["SKIP"]}' "$WORK/results.tsv"
  } > "$RESULTS"
  echo; tail -1 "$RESULTS"
  exit 0
fi

# The project, set up once: origin with the generated project on main, user-a on branch user-a.
person user-a
git init -q --bare -b main "$ORIGIN"
M="$WORK/main"
git clone -q "$ORIGIN" "$M" 2>/dev/null
( cd "$M" && git commit -q --allow-empty -m init && git push -q origin main && "$COCKPIT" init >/dev/null 2>&1 && "$COCKPIT" recorder record on >/dev/null \
  && sh "$HERE/gen.sh" . "$SEED" && git add -A && git commit -q -m "the project (seed $SEED)" && git push -q origin main ) >/dev/null 2>&1 \
  || { echo "the project could not be set up" >&2; exit 2; }
A="$WORK/a"; clone_for user-a "$A"

# base: what P2 and P6 rest on, published by user-a when P1 did not run (derive, run1, run2, run20)
base() {
  [ -n "${DERIVE:-}" ] || DERIVE=$(pub "$A" "sh R/01_derive.R" --in data/raw/pk.csv --in R/01_derive.R --out data/derived/pk.csv)
  [ -n "${RUN1:-}" ] || RUN1=$(nm "$A" run1)
  [ -n "${RUN2:-}" ] || RUN2=$(nm "$A" run2)
  [ -n "${RUN20:-}" ] || RUN20=$(nm "$A" run20)
  push_a
}

# ================================================================ P1: one analyst, start to finish
if wanted P1; then
begin P1.1 "derive the NONMEM dataset from the delivered data" T1
  DERIVE=$(pub "$A" "sh R/01_derive.R" --in data/raw/pk.csv --in R/01_derive.R --out data/derived/pk.csv)
  then_ core "the derive step is published" published "$DERIVE"
  inv "$A"
end_
begin P1.2 "QC, EDA in R, EDA in Python" T1
  QC=$(pub "$A" "sh R/02_qc.R" --in data/derived/pk.csv --in R/02_qc.R --out figures/qc/qc.csv)
  EDA=$(pub "$A" "sh R/03_eda.R" --in data/derived/pk.csv --in R/03_eda.R --out figures/eda/summary.csv)
  EDAPY=$(pub "$A" "python3 py/eda_extra.py" --in data/derived/pk.csv --in py/eda_extra.py --out figures/eda/extra.csv)
  then_ core "the three are published" sh -c "[ -n '$QC' ] && [ -n '$EDA' ] && [ -n '$EDAPY' ]"
  inv "$A" --story figures/eda/extra.csv --produced $PRODUCED
end_
begin P1.3 "run1, run2 (based on run1)" T4
  RUN1=$(nm "$A" run1); RUN2=$(nm "$A" run2)
  then_ core "both are published" sh -c "[ -n '$RUN1' ] && [ -n '$RUN2' ]"
  then_ "recorder (K3: corpus)" "the story of run2 says it is based on run1" sh -c "cd '$A' && $R story models/run2.lst --json > '$WORK/s.json'"
  then_ "recorder (K3: corpus)" "  (basedOn names run1)" json "$WORK/s.json" "'$RUN1' in json.dumps([s.get('basedOn') for s in j['steps']])"
  inv "$A" --story models/run2.lst --produced $PRODUCED
end_
begin P1.4 "run3, covariates run10/run11, IIV run20" T4
  RUN3=$(nm "$A" run3); RUN10=$(nm "$A" run10); RUN11=$(nm "$A" run11); RUN20=$(nm "$A" run20)
  then_ core "the four are published" sh -c "[ -n '$RUN3' ] && [ -n '$RUN10' ] && [ -n '$RUN11' ] && [ -n '$RUN20' ]"
  inv "$A" --story models/run11.lst --produced $PRODUCED
end_
begin P1.5 "VPC, the compare table, the report" T1
  VPC=$(pub "$A" "sh R/04_vpc.R" --in R/04_vpc.R --in data/derived/pk.csv --in models/run20.ext --out figures/vpc/vpc.csv)
  CMP=$(pub "$A" "sh R/05_compare.R" --in R/05_compare.R --in models/run1.ext --in models/run2.ext --in models/run3.ext \
    --in models/run10.ext --in models/run11.ext --in models/run20.ext --out tables/compare.csv)
  REP=$(pub "$A" "sh bin/quarto render report/report.qmd" --in report/report.qmd --in bin/quarto --in tables/compare.csv --in figures/vpc/vpc.csv --out report/report.html)
  push_a
  then_ core "the three are published" sh -c "[ -n '$VPC' ] && [ -n '$CMP' ] && [ -n '$REP' ]"
  inv "$A" --story report/report.html --produced $PRODUCED
end_
if [ -x "$A/bin/static_tool" ]; then
begin P1.6 "a static binary the shim cannot see, declared by hand (L4)" P5
  STATIC=$(pub "$A" "bin/static_tool" --in bin/static_tool --in data/derived/pk.csv --out tables/static.txt)
  push_a
  then_ core "it is published with what it read and wrote, as declared" published "$STATIC"
  then_ recorder "its story names the dataset with the derive step's version" sh -c "cd '$A' && $R story tables/static.txt --json > '$WORK/s.json'"
  then_ recorder "  (used is the derive step)" json "$WORK/s.json" "any(i.get('used')=='$DERIVE' for s in j['steps'] for i in s.get('inputs') or [])"
  inv "$A" --story tables/static.txt --produced $PRODUCED
end_
else skip P1.6 "no gcc -static here: the static binary is not built" P5
fi
begin P1.7 "a fresh clone checks out the report: every step it rests on comes, same bytes" T5
  A2="$WORK/a2"; git clone -q "$ORIGIN" "$A2" && ( cd "$A2" && git checkout -q -B user-a-2 origin/main ) >/dev/null 2>&1
  ( cd "$A2" && git rm -q -r --cached . >/dev/null; git checkout -q main -- . 2>/dev/null; true )
  reads_a "$A2"
  then_ recorder "checkout of the report writes the whole chain" sh -c "cd '$A2' && $R checkout '$REP' > '$WORK/out' 2>&1 || { cat '$WORK/out'; exit 1; }"
  then_ recorder "every produced file is there with user-a's bytes" sh -c "cd '$A2' && for f in data/derived/pk.csv models/run20.ext tables/compare.csv figures/vpc/vpc.csv report/report.html; do cmp -s \"\$f\" '$A'/\"\$f\" || { echo \"\$f differs or missing\"; exit 1; }; done"
  inv "$A2" --story report/report.html --produced $PRODUCED
end_
begin P1.8 "reproduce the report bottom-up from the fresh clone, same hashes" "reproduce (MH 14.12.)"
  then_ "recorder (reproduce)" "cockpit recorder reproduce <report> --into DIR: every step same bytes" sh -c "cd '$A2' && $R reproduce '$REP' --into '$WORK/repro' --json > '$WORK/r.json'"
  then_ recorder "  (every step: same bytes)" json "$WORK/r.json" "all(s.get('result')=='same' for s in j.get('steps',[])) and j.get('steps')"
end_
fi

# ================================================================ P2: two analysts, handover, parallel work, clash
if wanted P2; then
base
begin P2.1 "handover: user-b checks out user-a's run2" T5
  B="$WORK/b"; clone_for user-b "$B"; reads_a "$B"
  then_ recorder "checkout run2 brings it and the derive step" sh -c "cd '$B' && $R checkout '$RUN2' > '$WORK/out' 2>&1 || { cat '$WORK/out'; exit 1; }"
  then_ recorder "run2's files and the dataset are user-a's bytes" sh -c "cd '$B' && cmp -s models/run2.lst '$A/models/run2.lst' && cmp -s data/derived/pk.csv '$A/data/derived/pk.csv'"
  inv "$B" --story models/run2.lst --produced $PRODUCED
end_
begin P2.2 "user-b reads user-a's story of run2: the publisher's ids" T18
  then_ recorder "story names run2 and the derive step by user-a's ids" sh -c "cd '$B' && $R story models/run2.lst --json > '$WORK/s.json'"
  then_ recorder "  (both ids in the story)" sh -c "grep -q '$RUN2' '$WORK/s.json' && grep -q '${DERIVE:-none}' '$WORK/s.json'"
  inv "$B"
end_
begin P2.3 "parallel: user-a revises the derivation and reruns run2; user-b tries a variant of run2" T3
  # v2 rounds DV to one decimal: a new dataset, so run2 v2 and its outputs differ from v1's
  ( cd "$A" && sed -i 's/","\$3","/","int(\$3*10)\/10","/' R/01_derive.R && grep -q 'int(' R/01_derive.R )
  DERIVE2=$(pub "$A" "sh R/01_derive.R" --in data/raw/pk.csv --in R/01_derive.R --out data/derived/pk.csv)
  RUN2V2=$(nm "$A" run2); push_a
  ( cd "$B" && printf '; based_on: run2\n$PROBLEM run2b\n$DATA data/derived/pk.csv\n$THETA 2\n' > models/run2b.mod )
  RUN2B=$(nm "$B" run2b); ( cd "$B" && git push -q ) >/dev/null 2>&1
  then_ core "user-a's derive v2 and run2 v2, user-b's run2b are published" sh -c "[ -n '$DERIVE2' ] && [ -n '$RUN2V2' ] && [ -n '$RUN2B' ]"
  inv "$A"; inv "$B"
end_
begin P2.4 "user-b checks out run2 v2: the dataset clashes, refused, nothing changes" T7
  snap "$B"
  then_ recorder "checkout of run2 v2 with no choice is refused" refuses "$B" $R checkout "$RUN2V2"
  then_ recorder "it names the dataset with --take and --keep" sh -c "grep -q 'data/derived/pk.csv' '$WORK/out' && grep -q -- '--keep' '$WORK/out'"
  inv "$B" --snapshot "$WORK/snap"
end_
begin P2.5 "user-b keeps the dataset and takes run2 v2's outputs: run2 v2 comes, the dataset stays" T7
  then_ recorder "checkout --keep data/derived/pk.csv --take models/run2.lst" sh -c "cd '$B' && $R checkout '$RUN2V2' --keep data/derived/pk.csv --take models/run2.lst > '$WORK/out' 2>&1 || { cat '$WORK/out'; exit 1; }"
  then_ recorder "run2.lst is v2's, the dataset is still v1's" sh -c "cd '$B' && cmp -s models/run2.lst '$A/models/run2.lst' && ! cmp -s data/derived/pk.csv '$A/data/derived/pk.csv'"
  inv "$B"
end_
begin P2.6 "user-b's list: run2 here is v2, from user-a" T12
  then_ recorder "checkout --list --json names run2.lst with v2" sh -c "cd '$B' && $R checkout --list --json > '$WORK/l.json'"
  then_ recorder "  (models/run2.lst: version run2 v2)" json "$WORK/l.json" "any(f['path']=='models/run2.lst' and f['version']=='$RUN2V2' for f in j['files'])"
  inv "$B"
end_
fi

# ================================================================ P6: break and repair
if wanted P6; then
base
C="$WORK/c"; clone_for user-b "$C" 2>/dev/null; ( cd "$C" && git checkout -q -B user-b-repair && git push -q -u origin user-b-repair ) >/dev/null 2>&1; reads_a "$C"
begin P6.1 "put back: a check-out removed leaves the tree as before it" T14
  PRE=$(cd "$C" && git rev-parse HEAD)
  then_ recorder "checkout run1" sh -c "cd '$C' && $R checkout '$RUN1' > '$WORK/out' 2>&1 || { cat '$WORK/out'; exit 1; }"
  then_ recorder "checkout --remove run1" sh -c "cd '$C' && $R checkout --remove '$RUN1' > '$WORK/out' 2>&1 || { cat '$WORK/out'; exit 1; }"
  then_ recorder "the tracked files are as before the check-out" sh -c "cd '$C' && git diff --quiet '$PRE' HEAD -- . ':!.kton/local' || git diff --stat '$PRE' HEAD"
  inv "$C"
end_
begin P6.2 "restore: run2's dataset deleted, restore brings it back as run2 read it" T16
  ( cd "$C" && $R checkout "$RUN2" >/dev/null 2>&1 && git rm -q data/derived/pk.csv && git commit -q -m "dataset deleted" ) >/dev/null 2>&1
  then_ recorder "restore run2 --json offers the dataset" sh -c "cd '$C' && $R restore '$RUN2' --json > '$WORK/r.json'"
  then_ recorder "  (data/derived/pk.csv, missing)" json "$WORK/r.json" "any(b['path']=='data/derived/pk.csv' and b['here']=='missing' for b in j['bring'])"
  then_ recorder "restore run2 brings it back" sh -c "cd '$C' && $R restore '$RUN2' > '$WORK/out' 2>&1 || { cat '$WORK/out'; exit 1; }"
  then_ recorder "  (same bytes as run2 read)" sh -c "cd '$C' && h=sha256:\$(sha256sum data/derived/pk.csv | cut -c1-64) && python3 -I -c \"import json,sys; j=json.load(open('$WORK/r.json')); sys.exit(0 if any(b['hash']=='\$h' for b in j['bring']) else 1)\""
  inv "$C"
end_
begin P6.3 "an interrupted check-out is never half: undone, the tree byte-identical" T13
  # run20's own files are written first; then the derive step's dataset meets a directory where it must write
  ( cd "$C" && rm -f models/run20.lst models/run20.ext data/derived/pk.csv && mkdir data/derived/pk.csv )
  snap "$C"
  then_ recorder "checkout run20 fails" refuses "$C" $R checkout "$RUN20"
  then_ recorder "it says it is undone" says "undone"
  inv "$C" --snapshot "$WORK/snap" --no-clean
  ( cd "$C" && rmdir data/derived/pk.csv && git checkout -q -- . ) 2>/dev/null
end_
begin P6.4 "publish first: taking over an unpublished change is refused" T8
  ( cd "$C" && printf '\n; my change\n' >> models/run2.mod )
  snap "$C"
  then_ recorder "checkout run2 --take models/run2.mod over the unpublished change is refused" refuses "$C" $R checkout "$RUN2" --take models/run2.mod
  then_ recorder "it says: publish first" says "publish first"
  inv "$C" --snapshot "$WORK/snap" --no-clean
  ( cd "$C" && git checkout -q -- models/run2.mod )
end_
begin P6.5 "an untrusted signer stops the check-out, nothing written" T19
  U="$WORK/u"; clone_for user-c "$U"; reads_a "$U" untrusted
  snap "$U"
  then_ recorder "checkout run2 by user-c, who trusts nobody, is refused" refuses "$U" $R checkout "$RUN2"
  then_ recorder "it names the trust command" says "trust"
  inv "$U" --snapshot "$WORK/snap"
end_
fi

# ---------------------------------------------------------------- results
{
  echo "# Recorder whole-project results ($(date -u +%Y-%m-%d), git, seed $SEED)"
  echo
  echo "From \`acceptance/recorder-project/run.sh\` on $(cd "$REPO" && git rev-parse --short=8 HEAD). One row per project step: the first Then"
  echo "that did not hold, who builds it, and the single-act case (acceptance/recorder-checkout) it maps to."
  echo
  echo "| step | result | first Then that did not hold | owner | case |"
  echo "|---|---|---|---|---|"
  awk -F'\t' '{printf "| %s | %s | %s | %s | %s |\n", $1, $2, $3, $4, $5}' "$WORK/results.tsv"
  echo
  awk -F'\t' '{n[$2]++} END{printf "%d pass, %d fail, %d skip\n", n["PASS"], n["FAIL"], n["SKIP"]}' "$WORK/results.tsv"
} > "$RESULTS"
echo; tail -1 "$RESULTS"
