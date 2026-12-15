# The improve variant of the recorder check-out cases; sourced by run.sh with BACKEND=improve.
# The same scenarios over the improve steps store: user-a publishes the pipeline as improve steps, user-b sets up
# the same root, rebuilds records only (rebuild --no-files) and checks out with `cockpit-improve recorder`.
#
# Everything about the server comes from the environment, nothing from this repository (README.md):
#   IMPROVE_URL               the repository API root
#   IMPROVE_PARENT            an existing folder; each run creates a fresh root below it
#   IMPROVE_USER_A_TOKEN_FILE improve-login token files, one per person; each is used by one process at a time
#   IMPROVE_USER_B_TOKEN_FILE
#   IMPROVE_CLI               the improve CLI (imp.sh)
#   IMPROVE_TOOLS             repo.improve.tools as JSON: Rscript and nmfe75 mapped to run-server tools
#                             (T11 runs real NONMEM on the nmfe75 tool: bind its dataset variable to $DATA if it has one)
#   COCKPIT_IMPROVE           the cockpit-improve binary (with the recorder module linked)
# The run's root stays in improve afterwards (deleting it is the server owner's).

improve_ready() {
  local v missing=""
  for v in IMPROVE_URL IMPROVE_PARENT IMPROVE_USER_A_TOKEN_FILE IMPROVE_USER_B_TOKEN_FILE IMPROVE_CLI IMPROVE_TOOLS COCKPIT_IMPROVE; do
    [ -n "${!v:-}" ] || missing="$missing $v"
  done
  [ -z "$missing" ] || { echo "not set:$missing"; return 1; }
  [ -x "$COCKPIT_IMPROVE" ] || { echo "COCKPIT_IMPROVE is not an executable"; return 1; }
  "$COCKPIT_IMPROVE" recorder help >/dev/null 2>&1 || { echo "COCKPIT_IMPROVE has no recorder module"; return 1; }
  command -v Rscript >/dev/null || { echo "no Rscript on the PATH"; return 1; }
}

IROOT="${IMPROVE_PARENT:-}"; IROOT="${IROOT%/}/checkout-acceptance-$(date -u +%Y%m%dT%H%M%SZ)"
# as-user-a / as-user-b <cockpit-improve args...>: cockpit-improve as that person (their token file and key
# folder); commands on the PATH, so the cases' sh -c lines can use them too
for u in user-a user-b; do
  case $u in user-a) tf=${IMPROVE_USER_A_TOKEN_FILE:-} ;; user-b) tf=${IMPROVE_USER_B_TOKEN_FILE:-} ;; esac
  mkdir -p "$WORK/keys-$u"
  printf '#!/bin/sh\nIMPROVE_TOKEN_FILE=%s KTON_KEYS=%s exec %s "$@"\n' "'$tf'" "'$WORK/keys-$u'" "'${COCKPIT_IMPROVE:-cockpit-improve}'" > "$WORK/bin/as-$u"
  chmod +x "$WORK/bin/as-$u"
done
printf '#!/bin/sh\nu=$1; shift; exec "as-$u" "$@"\n' > "$WORK/bin/ci"; chmod +x "$WORK/bin/ci" # ci <user> <args...>
settings() {
  python3 -I -c 'import json,sys; print(json.dumps({"steps": "per-foton", "tree": "pk", "cli": sys.argv[1], "tools": json.loads(sys.argv[2])}))' \
    "$IMPROVE_CLI" "$IMPROVE_TOOLS"
}
setup_dir() { # setup_dir <user> <dir>: a working directory of the run's root
  ci "$1" setup --server "$IMPROVE_URL" --root "$IROOT" --dir "$2" --improve "$(settings)" >"$WORK/setup.out" 2>&1 || { cat "$WORK/setup.out" >&2; return 1; }
}
# ipub <user> <dir> <command> <inputs,comma> <outputs,comma>: run the step there, then publish it; prints the foton id
ipub() {
  local u=$1 d=$2 cmd=$3 ins=$4 outs=$5
  ( cd "$d" && sh -c "$cmd" ) >"$WORK/run.out" 2>&1 || { cat "$WORK/run.out" >&2; return 1; }
  local draft
  draft=$(python3 -I -c 'import json,sys; print(json.dumps({"cmd": sys.argv[1], "inputs": sys.argv[2].split(","), "outputs": sys.argv[3].split(",")}))' "$cmd" "$ins" "$outs")
  ( cd "$d" && ci "$u" publish "$draft" ) >"$WORK/pub.out" 2>&1 || { cat "$WORK/pub.out" >&2; return 1; }
  # steps.json holds this call's steps only: keep every foton -> step pair the calls pushed
  python3 -I - "$d/.kton/local/improve/steps.json" >> "$WORK/steps.tsv" <<'PY'
import json, sys
try:
    steps = json.load(open(sys.argv[1]))
except Exception:
    steps = []
for s in steps:
    if s.get("foton") and s.get("entity") and s.get("state") == "pushed":
        print(s["foton"] + "\t" + s["entity"].split(":")[-1])
PY
  python3 -I -c 'import json,re,sys; t=open(sys.argv[1]).read(); m=re.search(r"\"fotonId\": *\"(sha256:[0-9a-f]{64})\"", t); print(m.group(1) if m else "")' "$WORK/pub.out"
}
# step_of <dir> <foton>: the improve step (ST-n) the foton was pushed as (any person's publish; dir is unused)
step_of() { [ -n "$2" ] && awk -F'\t' -v f="$2" '$1==f{s=$2} END{if(s)print s}' "$WORK/steps.tsv" 2>/dev/null; }
# parent_is <dir> <user> <step> <parent step|(root)>: the improve tree hangs step under parent
parent_is() {
  [ -n "$3" ] && [ -n "$4" ] || { echo "parent_is: a step is missing (the publish before failed)"; return 1; }
  ( cd "$1" && ci "$2" tree ) >"$WORK/tree.out" 2>&1 || { cat "$WORK/tree.out"; return 1; }
  grep -q "^$3 *under $4 " "$WORK/tree.out" || { echo "$3 is not under $4:"; cat "$WORK/tree.out"; return 1; }
}
# descends <dir> <user> <step> <ancestor>: walking up the improve tree from step reaches ancestor. The cases share
# one root, so a later case's step may hang under a version an earlier case added (improve's rule: the latest
# version of what it derives from).
descends() {
  [ -n "$3" ] && [ -n "$4" ] || { echo "descends: a step is missing (the publish before failed)"; return 1; }
  ( cd "$1" && ci "$2" tree ) >"$WORK/tree.out" 2>&1 || { cat "$WORK/tree.out"; return 1; }
  python3 -I - "$WORK/tree.out" "$3" "$4" <<'PY' || { echo "$3 does not descend from $4:"; cat "$WORK/tree.out"; return 1; }
import re, sys
up = {}
for line in open(sys.argv[1]):
    m = re.match(r"^(ST-\d+)\s+under\s+(\S+)", line)
    if m:
        up[m.group(1)] = m.group(2)
s, seen = up.get(sys.argv[2]), set()
while s and s not in seen:
    if s == sys.argv[3]:
        sys.exit(0)
    seen.add(s); s = up.get(s)
sys.exit(1)
PY
}
# snapshot <dir>: the hashes of every file outside .kton/, to see that nothing was written
snapshot() { ( cd "$1" && find . -path ./.kton -prune -o -type f -print0 | sort -z | xargs -0 -r sha256sum ); }
untouched() { [ "$(snapshot "$1")" = "$(cat "$WORK/snap")" ] || { echo "files changed:"; diff <(cat "$WORK/snap") <(snapshot "$1") | head; return 1; }; }
manifest_has() { # manifest_has <dir> <python expression over L, the manifest lines>
  python3 -I -c 'import json,sys; L=[json.loads(x) for x in open(sys.argv[1]) if x.strip()]; sys.exit(0 if eval(sys.argv[2]) else 1)' "$1/.kton/local/checkouts.json" "$2"
}

world_improve() { # the published pipeline of user-a, as improve steps: QC, EDA v1, run1, run2, EDA v2
  # (improve's steps run from the project root, so $DATA names the dataset from there)
  A="$WORK/a"; : > "$WORK/steps.tsv"
  setup_dir user-a "$A" || return 1
  # the story's words (T17): the project holds the describes and rationale templates (as cockpit init writes them)
  # and admits them
  ( t="$WORK/init-templates" && mkdir -p "$t" && cd "$t" && git init -q && "$COCKPIT" init >/dev/null 2>&1 \
    && cp .kton/templates/describes.json .kton/templates/rationale.json "$A/.kton/templates/" ) || { echo "templates: cockpit init failed" >&2; return 1; }
  ( cd "$A" && ci user-a reconfigure claims.allowedTemplates '["describes","rationale"]' ) >"$WORK/setup.out" 2>&1 || { cat "$WORK/setup.out" >&2; return 1; }
  # trees per output folder (M3): user-a maps them once; user-b's folder learns them on rebuild
  ( cd "$A" && ci user-a tree map figures/qc pk-qc && ci user-a tree map figures/eda pk-eda \
      && ci user-a tree map data/derived pk-eda && ci user-a tree map models pk-models ) >"$WORK/setup.out" 2>&1 \
    || { cat "$WORK/setup.out" >&2; return 1; }
  ( cd "$A" && mkdir -p data/raw R models && printf 'ID,TIME,DV\n1,0,0\n1,1,5\n1,2,3\n2,0,0\n2,1,7\n' > data/raw/pk_analysis.csv \
    && cat > R/02_qc.R <<'R' && cat > R/03_eda.R <<'R' && cat > models/run1.mod <<'NM' && cat > models/run2.mod <<'NM'
d <- read.csv("data/raw/pk_analysis.csv")
dir.create("figures/qc", recursive = TRUE, showWarnings = FALSE)
writeLines(paste0("rows,", nrow(d)), "figures/qc/qc.csv")
R
d <- read.csv("data/raw/pk_analysis.csv")
dir.create("figures/eda", recursive = TRUE, showWarnings = FALSE)
dir.create("data/derived", recursive = TRUE, showWarnings = FALSE)
writeLines(as.character(unique(d$ID)), "figures/eda/ids.txt")
writeLines(as.character(max(d$DV)), "figures/eda/cmax.txt")
writeLines(as.character(nrow(d)), "figures/eda/n.txt")
write.csv(d[d$TIME > 0, ], "data/derived/pk_obs.csv", row.names = FALSE)
R
$PROBLEM base model
$DATA data/derived/pk_obs.csv
NM
; based_on: run1
$PROBLEM run1 with IIV on V
$DATA data/derived/pk_obs.csv
NM
  ) || return 1
  local eda_out=figures/eda/ids.txt,figures/eda/cmax.txt,figures/eda/n.txt,data/derived/pk_obs.csv
  QC=$(ipub user-a "$A" "Rscript R/02_qc.R" data/raw/pk_analysis.csv,R/02_qc.R figures/qc/qc.csv) || return 1
  EDA1=$(ipub user-a "$A" "Rscript R/03_eda.R" data/raw/pk_analysis.csv,R/03_eda.R "$eda_out") || return 1
  RUN1=$(ipub user-a "$A" "nmfe75 models/run1.mod models/run1.lst" models/run1.mod,data/derived/pk_obs.csv models/run1.lst,models/run1.ext) || return 1
  RUN2=$(ipub user-a "$A" "nmfe75 models/run2.mod models/run2.lst" models/run2.mod,data/derived/pk_obs.csv models/run2.lst,models/run2.ext) || return 1
  AT2="$WORK/at-run2"
  ( cd "$A" && for f in models/run2.mod models/run2.lst data/derived/pk_obs.csv figures/eda/ids.txt; do
      mkdir -p "$AT2/$(dirname "$f")" && cp "$f" "$AT2/$f"; done ) || return 1
  # EDA v2: the script changes (late samples only, ids sorted), so v1's and v2's outputs differ
  ( cd "$A" && sed -i 's/unique(d\$ID)/sort(unique(d$ID), decreasing = TRUE)/; s/d\$TIME > 0/d$TIME > 1/' R/03_eda.R ) || return 1
  EDA2=$(ipub user-a "$A" "Rscript R/03_eda.R" data/raw/pk_analysis.csv,R/03_eda.R "$eda_out") || return 1
  echo "world (improve, $IROOT): QC $QC EDA1 $EDA1 RUN1 $RUN1 RUN2 $RUN2 EDA2 $EDA2"
  [ -n "$QC" ] && [ -n "$EDA1" ] && [ -n "$RUN1" ] && [ -n "$RUN2" ] && [ -n "$EDA2" ]
}
fresh_bi() { # fresh_bi: a fresh working directory of user-b on the same root, records rebuilt without files
  B="$WORK/b-$CASE"; rm -rf "$B"
  setup_dir user-b "$B" && ( cd "$B" && ci user-b rebuild --no-files ) >"$WORK/rebuild.out" 2>&1 || cat "$WORK/rebuild.out" >&2
}
RI="ci user-b recorder"

cases_improve() {
IMP="kton-cockpit-improve"
if wanted T1; then begin T1 "first publish"
  then_ "$IMP" "QC and EDA are improve steps of user-a's" sh -c "test -n '$(step_of "$A" "$QC")' -a -n '$(step_of "$A" "$EDA1")'"
  then_ recorder "the recorder module is there: cockpit-improve recorder answers" runs "$A" ci user-a recorder help
  then_ recorder "story of QC's output names QC's foton (EDA's outputs are v2's by now)" sh -c "cd '$A' && as-user-a recorder story figures/qc/qc.csv --json > '$WORK/s.json' && grep -q '$QC' '$WORK/s.json'"
  end_
fi

if wanted T2; then begin T2 "trees per output folder"
  fresh_bi
  then_ recorder "checkout QC and EDA" sh -c "cd '$B' && as-user-b recorder checkout '$QC' >/dev/null && ci user-b recorder checkout '$EDA1' >/dev/null"
  then_ "$IMP (C6, M3)" "QC and EDA went to different trees, named for their output folders" manifest_has "$B" "len({l['tree'] for l in L if l['path'] in ('figures/qc/qc.csv','figures/eda/ids.txt')} - {''}) == 2"
  end_
fi

if wanted T3; then begin T3 "a new version, based on the earlier foton"
  then_ core "EDA v2 is a new foton" test -n "$EDA2" -a "$EDA2" != "$EDA1"
  then_ "$IMP" "EDA v2's step hangs under EDA v1's (a version)" parent_is "$A" user-a "$(step_of "$A" "$EDA2")" "$(step_of "$A" "$EDA1")"
  then_ recorder "story of R/03_eda.R --json says based on EDA v1" sh -c "cd '$A' && as-user-a recorder story R/03_eda.R --json > '$WORK/s.json' && grep -q '$EDA1' '$WORK/s.json'"
  end_
fi

if wanted T4; then begin T4 "NONMEM: run2 derived from run1"
  then_ core "run1 and run2 are fotons" test -n "$RUN1" -a -n "$RUN2"
  then_ "$IMP" "run2's step hangs under run1's (from '; based_on: run1')" parent_is "$A" user-a "$(step_of "$A" "$RUN2")" "$(step_of "$A" "$RUN1")"
  then_ "$IMP" "run1 is a root step" parent_is "$A" user-a "$(step_of "$A" "$RUN1")" "(root)"
  then_ recorder "story of models/run2.lst --json names run1 as based-on" sh -c "cd '$A' && as-user-a recorder story models/run2.lst --json > '$WORK/s.json' && grep -q '$RUN1' '$WORK/s.json'"
  end_
fi

if wanted T5; then begin T5 "check out run2 with its outputs"
  fresh_bi
  then_ "recorder ($IMP: Resolver, locators)" "checkout run2 by user-a's foton: exit 0" runs "$B" $RI checkout "$RUN2"
  then_ recorder "run2's inputs and outputs are at their paths, same bytes as user-a's" sh -c "cmp '$AT2/models/run2.mod' '$B/models/run2.mod' && cmp '$AT2/models/run2.lst' '$B/models/run2.lst' && cmp '$AT2/data/derived/pk_obs.csv' '$B/data/derived/pk_obs.csv'"
  then_ recorder "the steps run2 rests on came too: EDA's outputs" sh -c "cmp '$AT2/figures/eda/ids.txt' '$B/figures/eda/ids.txt'"
  then_ recorder "the manifest has a line per file: path, step (an improve step), version, hash, when, tree, call" manifest_has "$B" "L and all(all(k in l for k in ('path','step','version','hash','when','tree','call')) for l in L) and any(l['path']=='models/run2.lst' and l['step'].startswith('ST-') and l['tree'] and l['call'].startswith('nmfe75') for l in L)"
  then_ recorder "checkout --list --json names run2.lst" sh -c "cd '$B' && as-user-b recorder checkout --list --json | grep -q 'models/run2.lst'"
  end_
fi

if wanted T6; then begin T6 "check out inputs only: a changed rerun is a child"
  fresh_bi
  then_ recorder "checkout --inputs-only: exit 0" runs "$B" $RI checkout "$RUN2" --inputs-only
  then_ recorder "the model and its data are here" sh -c "test -f '$B/models/run2.mod' -a -f '$B/data/derived/pk_obs.csv'"
  then_ recorder "run2's outputs are not here" absent "$B/models/run2.lst"
  # a changed rerun (an unchanged one is the same foton, so the same step: a reproduction, not a child)
  echo '$EST MAXEVAL=0' >> "$B/models/run2.mod"
  CHILD=$(ipub user-b "$B" "nmfe75 models/run2.mod models/run2.lst" models/run2.mod,data/derived/pk_obs.csv models/run2.lst,models/run2.ext 2>/dev/null)
  then_ core "the new run is a foton" test -n "$CHILD"
  then_ "$IMP (C1)" "the new run's step descends from run2's" descends "$B" user-b "$(step_of "$B" "$CHILD")" "$(step_of "$A" "$RUN2")"
  end_
fi

if wanted T7; then begin T7 "clash: EDA v2 here, run2 used v1"
  fresh_bi
  ( cd "$B" && $RI checkout "$EDA2" ) >/dev/null 2>&1
  snapshot "$B" > "$WORK/snap"
  then_ recorder "with EDA v2 here, checkout run2 with no choice exits non-zero" refuses "$B" $RI checkout "$RUN2"
  then_ recorder "it lists R/03_eda.R with --take/--keep" sh -c "grep -q 'R/03_eda.R' '$WORK/out' && grep -q -- '--take' '$WORK/out' && grep -q -- '--keep' '$WORK/out'"
  then_ recorder "nothing was written" untouched "$B"
  then_ recorder "--keep R/03_eda.R: run2 comes, EDA stays v2" sh -c "cd '$B' && as-user-b recorder checkout '$RUN2' --keep R/03_eda.R >/dev/null && grep -q 'decreasing' R/03_eda.R && test -f models/run2.lst"
  then_ recorder "the story of run2 names EDA v1 (used) and EDA v2 (here)" sh -c "cd '$B' && as-user-b recorder story models/run2.lst --json > '$WORK/s.json' && grep -q '$EDA1' '$WORK/s.json' && grep -q '$EDA2' '$WORK/s.json'"
  end_
fi

if wanted T8; then begin T8 "publish first"
  fresh_bi
  ( cd "$B" && $RI checkout "$EDA1" && echo '# local edit, not published' >> R/03_eda.R ) >/dev/null 2>&1
  then_ "recorder ($IMP: Status)" "checkout --take R/03_eda.R over an unpublished change is refused" refuses "$B" $RI checkout "$RUN2" --take R/03_eda.R
  then_ "recorder ($IMP: Status)" "it says: publish first" says "publish first"
  then_ recorder "the local change is still there" grep -q '# local edit, not published' "$B/R/03_eda.R"
  end_
fi

if wanted T9; then begin T9 "derived across folders"
  fresh_bi
  then_ recorder "checkout run2" runs "$B" $RI checkout "$RUN2"
  mkdir -p "$B/models/iiv/run3"
  printf '; based_on: run2\n$PROBLEM run3\n$DATA data/derived/pk_obs.csv\n' > "$B/models/iiv/run3/run3.mod"
  RUN3=$(ipub user-b "$B" "nmfe75 models/iiv/run3/run3.mod models/iiv/run3/run3.lst" models/iiv/run3/run3.mod,data/derived/pk_obs.csv models/iiv/run3/run3.lst,models/iiv/run3/run3.ext 2>/dev/null)
  then_ core "run3 is a foton" test -n "$RUN3"
  then_ "$IMP (C1, M2)" "run3's step descends from run2's (user-a's)" descends "$B" user-b "$(step_of "$B" "$RUN3")" "$(step_of "$A" "$RUN2")"
  end_
fi

if wanted T10; then begin T10 "in-place edit of a checked-out model"
  fresh_bi
  then_ recorder "checkout run2" runs "$B" $RI checkout "$RUN2"
  ( cd "$B/models" && echo '$OMEGA 0.1' >> run2.mod ) 2>/dev/null
  V2=$(ipub user-b "$B" "nmfe75 models/run2.mod models/run2.lst" models/run2.mod,data/derived/pk_obs.csv models/run2.lst,models/run2.ext 2>/dev/null)
  then_ core "the rerun is a foton" test -n "$V2"
  then_ "$IMP (C1)" "the rerun's step descends from run2's (a new version of run2)" descends "$B" user-b "$(step_of "$B" "$V2")" "$(step_of "$A" "$RUN2")"
  then_ recorder "checkout --list moves models/run2.lst to the new version" sh -c "cd '$B' && as-user-b recorder checkout --list --json | grep -q '$V2'"
  end_
fi

# shim_run <user> <dir> <control stream>: NONMEM through the cockpit-improve nmfe75 shim (it runs on the run server's
# nmfe75 tool and plays the outputs back here); prints "<foton> <step>" of the run, from the shim's executed.json
shim_run() {
  local u=$1 d=$2 ctl=$3
  ( cd "$d" && ci "$u" nmfe75 "$ctl" "${ctl%.ctl}.lst" ) >"$WORK/shim.out" 2>&1 || { cat "$WORK/shim.out" >&2; return 1; }
  python3 -I - "$d/.kton/local/improve/executed.json" "$ctl" <<'PY'
import json, sys
runs = [r for r in json.load(open(sys.argv[1])) if sys.argv[2] in r.get("command", "")]
r = runs[-1] if runs else {}
print(r.get("fotonId", ""), (r.get("entity") or r.get("step") or "").split(":")[-1])
PY
}

if wanted T11; then begin T11 "the shim after a check-out"
  # a real NONMEM run (the shim runs on the run server's nmfe75 tool): a small dataset published by a data step,
  # then run1 through the shim by user-a
  ( cd "$A" && mkdir -p R models/t11 && cat > R/t11_data.R <<'R' && cat > models/t11/run1.ctl <<'NM'
dir.create("data/derived", recursive = TRUE, showWarnings = FALSE)
d <- expand.grid(TIME = c(0.5, 1, 2, 4, 8), ID = 1:4)
d$DV <- round(10 * exp(-(0.2 + 0.05 * d$ID) * d$TIME) * (1 + 0.03 * sin(7 * d$ID + d$TIME)), 4)
write.csv(d[, c("ID", "TIME", "DV")], "data/derived/t11.csv", row.names = FALSE, quote = FALSE)
R
$PROBLEM t11 base
$INPUT ID TIME DV
$DATA data/derived/t11.csv IGNORE=@
$PRED
 CL = THETA(1) * EXP(ETA(1))
 IPRED = 10 * EXP(-CL * TIME)
 Y = IPRED + EPS(1)
$THETA (0.01, 0.3, 5)
$OMEGA 0.1
$SIGMA 0.05
$ESTIMATION METHOD=1 MAXEVAL=999 PRINT=0 NOABORT
NM
  )
  T11DATA=$(ipub user-a "$A" "Rscript R/t11_data.R" R/t11_data.R data/derived/t11.csv)
  read -r T11RUN1 T11STEP1 <<<"$(shim_run user-a "$A" models/t11/run1.ctl)"
  then_ core "the data step and user-a's run1 (through the shim) are fotons" test -n "$T11DATA" -a -n "$T11RUN1" -a -n "$T11STEP1"
  fresh_bi
  then_ recorder "user-b checks out run1 with its dataset" runs "$B" $RI checkout "$T11RUN1"
  sed -i 's/^\$THETA (0.01, 0.3, 5)/$THETA (0.01, 0.5, 5)/' "$B/models/t11/run1.ctl"
  read -r T11V2 T11STEP2 <<<"$(shim_run user-b "$B" models/t11/run1.ctl)"
  then_ "$IMP (C4)" "the shim runs the changed run1: the checked-out dataset is not refused" test -n "$T11V2" -a -n "$T11STEP2"
  # the check-out brought user-a's listing: the changed run's own must replace it (kton-review #709 F1)
  then_ recorder "the changed run's listing came back (not user-a's)" sh -c "test -s '$B/models/t11/run1.lst' && ! cmp -s '$A/models/t11/run1.lst' '$B/models/t11/run1.lst'"
  then_ "$IMP (C3)" "the new run's step is a version of user-a's run1 (not a root)" descends "$B" user-b "$T11STEP2" "$T11STEP1"
  then_ "$IMP" "tree --check: every link and parent as recorded" sh -c "cd '$B' && as-user-b tree --check > '$WORK/check.out' 2>&1; grep -q ' 0 mismatch' '$WORK/check.out' || { cat '$WORK/check.out'; exit 1; }"
  end_
fi

if wanted T37; then begin T37 "a reproduction that differs (improve: the reproduce child step is the record)"
  # MH 15.12.: a reproduction is kept whatever its result. On improve it is a child step of the step, run on the
  # run server; the backend says no claim of its own about it (the child step is the record).
  ( cd "$A" && mkdir -p R && cat > R/stamp.R <<'R'
dir.create("figures/t", recursive = TRUE, showWarnings = FALSE)
writeLines(format(Sys.time(), "%Y-%m-%d %H:%M:%OS6"), "figures/t/stamp.txt")
R
  )
  ST=$(ipub user-a "$A" "Rscript R/stamp.R" R/stamp.R figures/t/stamp.txt)
  then_ core "a step whose rerun gives other bytes is a foton" test -n "$ST"
  then_ "$IMP" "reproduce --json runs it in a child step and says differs, naming the file" sh -c "cd '$A' && { as-user-a reproduce '$ST' --json > '$WORK/r37.json' || true; } && python3 -I -c \"import json,sys; s=[x for x in json.load(open('$WORK/r37.json'))['steps'] if x['foton']=='$ST']; sys.exit(0 if s and s[0]['state']=='differs' and s[0].get('reproduce') and any(o['path']=='figures/t/stamp.txt' and not o['same'] for o in s[0].get('outputs') or []) else 1)\" || { cat '$WORK/r37.json'; exit 1; }"
  then_ "$IMP" "no reproduces claim about it was said here (the child step is the record)" sh -c "cd '$A' && ! grep -rls '$ST' .kton/nekton 2>/dev/null | xargs -r grep -l 'reproduces' | grep -q ."
  then_ "recorder ($IMP: StoryReader, reproductions)" "the story of stamp.txt shows the reproduction and that it differs" sh -c "cd '$A' && as-user-a recorder story figures/t/stamp.txt > '$WORK/s37' && grep -qi 'reproduc' '$WORK/s37' && grep -qi 'differs' '$WORK/s37' || { cat '$WORK/s37'; exit 1; }"
  end_
fi

if wanted T12; then begin T12 "a newer version of what is checked out"
  fresh_bi
  then_ recorder "checkout run2" runs "$B" $RI checkout "$RUN2"
  ( cd "$A/models" && echo '$THETA 2' >> run2.mod ) 2>/dev/null
  RUN2V2=$(ipub user-a "$A" "nmfe75 models/run2.mod models/run2.lst" models/run2.mod,data/derived/pk_obs.csv models/run2.lst,models/run2.ext 2>/dev/null)
  ( cd "$B" && ci user-b rebuild --no-files ) >/dev/null 2>&1
  then_ core "user-a's run2 v2 is a foton" test -n "$RUN2V2"
  then_ recorder "checkout --list says newer: run2 has a version after the one here" sh -c "cd '$B' && as-user-b recorder checkout --list --json | grep -qi 'newer'"
  end_
fi

if wanted T13; then begin T13 "compare a file with the version a run used"
  fresh_bi
  ( cd "$B" && $RI checkout "$EDA2" ) >/dev/null 2>&1
  then_ recorder "compare R/03_eda.R <EDA v1> --json: exit 0" sh -c "cd '$B' && as-user-b recorder compare R/03_eda.R '$EDA1' --json > '$WORK/c.json'"
  then_ recorder "it holds the script diff" json "$WORK/c.json" "'diff' in json.dumps(j) and 'decreasing' in json.dumps(j)"
  then_ recorder "outputs same or differ, per file" json "$WORK/c.json" "'figures/eda/ids.txt' in json.dumps(j)"
  then_ recorder "and the environment" json "$WORK/c.json" "'environment' in json.dumps(j)"
  end_
fi

if wanted T14; then begin T14 "open a version read-only"
  fresh_bi
  ( cd "$B" && $RI checkout "$EDA2" ) >/dev/null 2>&1
  snapshot "$B" > "$WORK/snap"
  then_ recorder "open R/03_eda.R@<EDA v1> prints a path" sh -c "cd '$B' && as-user-b recorder open 'R/03_eda.R@$EDA1' > '$WORK/p' && test -s '$WORK/p'"
  then_ recorder "the copy is outside the folder, read-only, and is v1" sh -c "p=\$(tail -1 '$WORK/p'); case \"\$p\" in /*) ;; *) echo 'not an absolute path'; exit 1;; esac; p=\$(realpath \"\$p\"); case \"\$p\" in '$B'/*) exit 1;; esac; test ! -w \"\$p\" && ! grep -q 'decreasing' \"\$p\""
  then_ recorder "the folder is unchanged" untouched "$B"
  end_
fi

if wanted T15; then begin T15 "put back QC and EDA"
  fresh_bi
  then_ recorder "checkout QC and EDA" sh -c "cd '$B' && as-user-b recorder checkout '$QC' >/dev/null && ci user-b recorder checkout '$EDA1' >/dev/null"
  mkdir -p "$B/models/iiv/run3"
  printf '$PROBLEM run3\n$DATA data/derived/pk_obs.csv\n' > "$B/models/iiv/run3/run3.mod"
  RUN3=$(ipub user-b "$B" "nmfe75 models/iiv/run3/run3.mod models/iiv/run3/run3.lst" models/iiv/run3/run3.mod,data/derived/pk_obs.csv models/iiv/run3/run3.lst 2>/dev/null)
  then_ core "run3 is a foton" test -n "$RUN3"
  then_ recorder "checkout --remove <QC> --remove <EDA>: exit 0" runs "$B" $RI checkout --remove "$QC" --remove "$EDA1"
  then_ recorder "the warning names only the known read: pk_obs.csv read by run3" sh -c "grep -i warning '$WORK/out' > '$WORK/warn'; grep -q 'pk_obs.csv' '$WORK/warn' && grep -q 'run3' '$WORK/warn' && ! grep -q 'qc.csv' '$WORK/warn'"
  then_ recorder "QC's and EDA's files are gone" sh -c "test ! -e '$B/figures/qc/qc.csv' -a ! -e '$B/figures/eda/ids.txt' -a ! -e '$B/data/derived/pk_obs.csv'"
  then_ recorder "run3's own files stay" present "$B/models/iiv/run3/run3.lst"
  end_
fi

if wanted T16; then begin T16 "restore what a run read"
  fresh_bi
  then_ recorder "checkout run2, then put back EDA" sh -c "cd '$B' && as-user-b recorder checkout '$RUN2' >/dev/null && ci user-b recorder checkout --remove '$EDA1' >/dev/null"
  then_ recorder "restore run2 --json lists what run2 read, before writing" sh -c "cd '$B' && as-user-b recorder restore '$RUN2' --json > '$WORK/r.json'"
  then_ recorder "it offers the dataset with its producing step (EDA v1)" json "$WORK/r.json" "'data/derived/pk_obs.csv' in json.dumps(j) and '$EDA1' in json.dumps(j)"
  end_
fi

if wanted T17; then begin T17 "story fields"
  then_ "$IMP (C5)" "user-a says a description and a rationale of run2" sh -c "cd '$A' && as-user-a say describes '$RUN2' value='run1 with IIV on V' >/dev/null && ci user-a say rationale '$RUN2' value='IIV needed for V' >/dev/null"
  fresh_bi
  then_ "$IMP (C5)" "user-b's story of run2 reads them back from the improve step" sh -c "cd '$B' && as-user-b recorder checkout '$RUN2' >/dev/null; ci user-b recorder story models/run2.lst --json > '$WORK/s.json' && grep -q 'run1 with IIV on V' '$WORK/s.json' && grep -q 'IIV needed for V' '$WORK/s.json'"
  end_
fi

if wanted T18; then begin T18 "story across people"
  fresh_bi
  then_ recorder "checkout run2" runs "$B" $RI checkout "$RUN2"
  then_ "recorder ($IMP: based-on)" "user-b's story of run2 shows run1 (run2's based-on)" sh -c "cd '$B' && as-user-b recorder story models/run2.lst --json > '$WORK/s.json' && grep -q '$RUN1' '$WORK/s.json'"
  end_
fi

if wanted T19; then skip T19 "improve: user-b's records are rebuilt and signed here; who may read user-a's steps is improve's permission"; fi
}
