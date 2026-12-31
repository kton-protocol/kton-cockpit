# The improve variant of the recorder check-out cases; sourced by run.sh with BACKEND=improve.
# The same scenarios over the improve steps store: user-a publishes the pipeline as improve steps, user-b sets up
# the same root, rebuilds records only (cockpit improve rebuild --no-files) and checks out with `cockpit recorder`.
#
# Everything about the server comes from the environment, nothing from this repository (README.md):
#   IMPROVE_URL               the repository API root
#   IMPROVE_PARENT            an existing folder; each run creates a fresh root below it
#   IMPROVE_USER_A_TOKEN_FILE improve-login token files, one per person; each is used by one process at a time
#   IMPROVE_USER_B_TOKEN_FILE
#   IMPROVE_CLI               the improve CLI (imp.sh)
#   IMPROVE_TOOLS             repo.improve.tools as JSON: Rscript and nmfe75 mapped to run-server tools
#                             (T11 runs real NONMEM on the nmfe75 tool: bind its dataset variable to $DATA if it has one)
#   IMPROVE_COCKPIT           optional: a cockpit with the recorder and improve modules; else one is built (below)
#   IMPROVE_MODULE            optional: the improve module to build it with (default improvemod@main)
# The run's root stays in improve afterwards (deleting it is the server owner's).

# improve_cockpit: the one cockpit the cases run, with the recorder and the improve module; core verbs plainly
# (cockpit publish, say, recorder), the module's as cockpit improve <verb>. IMPROVE_COCKPIT when given (a build of
# your own), else built here as the release builds it: buildgen, the recorder preset, --with improve=IMPROVE_MODULE
# (default kton-cockpit-improve's improvemod@main), as recorded-flow/run.sh does.
ICOCKPIT="$WORK/bin/cockpit-with-improve"
improve_cockpit() {
  if [ -n "${IMPROVE_COCKPIT:-}" ]; then
    [ -x "$IMPROVE_COCKPIT" ] || { echo "IMPROVE_COCKPIT is not an executable"; return 1; }
    cp "$IMPROVE_COCKPIT" "$ICOCKPIT"
  else
    # the improve module is a private repository: Go fetches it directly, with the git credentials of whoever runs this
    local gp; gp=$(go env GOPRIVATE); case ",$gp," in *github.com/gitmick/*) ;; *) gp="${gp:+$gp,}github.com/gitmick/*" ;; esac
    ( cd "$REPO" && GOPRIVATE="$gp" GOWORK=off go run ./cmd/buildgen --preset recorder \
        --with "improve=${IMPROVE_MODULE:-github.com/gitmick/kton-cockpit-improve/improvemod@main}" --from . -o "$ICOCKPIT" ) \
      >"$WORK/build-improve.out" 2>&1 || { echo "the cockpit with the improve module does not build: $(tail -3 "$WORK/build-improve.out")"; return 1; }
  fi
  "$ICOCKPIT" recorder help 2>/dev/null | grep -q '^cockpit recorder ' || { echo "the cockpit has no recorder module"; return 1; }
  "$ICOCKPIT" improve help 2>/dev/null | grep -q '^cockpit improve ' || { echo "the cockpit has no improve module"; return 1; }
}

improve_ready() {
  local v missing=""
  for v in IMPROVE_URL IMPROVE_PARENT IMPROVE_USER_A_TOKEN_FILE IMPROVE_USER_B_TOKEN_FILE IMPROVE_CLI IMPROVE_TOOLS; do
    [ -n "${!v:-}" ] || missing="$missing $v"
  done
  [ -z "$missing" ] || { echo "not set:$missing"; return 1; }
  improve_cockpit || return 1
  command -v Rscript >/dev/null || { echo "no Rscript on the PATH"; return 1; }
}

IROOT="${IMPROVE_PARENT:-}"; IROOT="${IROOT%/}/checkout-acceptance-$(date -u +%Y%m%dT%H%M%SZ)"
# as-user-a / as-user-b <cockpit args...>: the cockpit with the improve module as that person (their token file and key
# folder); commands on the PATH, so the cases' sh -c lines can use them too
for u in user-a user-b; do
  case $u in user-a) tf=${IMPROVE_USER_A_TOKEN_FILE:-} ;; user-b) tf=${IMPROVE_USER_B_TOKEN_FILE:-} ;; esac
  mkdir -p "$WORK/keys-$u"
  printf '#!/bin/sh\nIMPROVE_TOKEN_FILE=%s KTON_KEYS=%s exec %s "$@"\n' "'$tf'" "'$WORK/keys-$u'" "'$ICOCKPIT'" > "$WORK/bin/as-$u"
  chmod +x "$WORK/bin/as-$u"
done
printf '#!/bin/sh\nu=$1; shift; exec "as-$u" "$@"\n' > "$WORK/bin/ci"; chmod +x "$WORK/bin/ci" # ci <user> <args...>

# user-b's improve user name: the reviewer a hand-over names (--to); a review nobody is invited to is refused
bname() { ci user-b improve whoami --server "$IMPROVE_URL" --json 2>/dev/null | python3 -I -c 'import json,sys; print(json.load(sys.stdin).get("user",""))' 2>/dev/null; }
settings() {
  python3 -I -c 'import json,sys; print(json.dumps({"steps": "per-foton", "tree": "pk", "cli": sys.argv[1], "tools": json.loads(sys.argv[2])}))' \
    "$IMPROVE_CLI" "$IMPROVE_TOOLS"
}
setup_dir() { # setup_dir <user> <dir>: a working directory of the run's root, the recorder on there (its templates
  # written and admitted, as the git variant's record on: describes, rationale, note, reviews, based-on, differs)
  { ci "$1" improve setup --server "$IMPROVE_URL" --root "$IROOT" --dir "$2" --improve "$(settings)" \
      && ( cd "$2" && ci "$1" recorder record on ); } >"$WORK/setup.out" 2>&1 || { cat "$WORK/setup.out" >&2; return 1; }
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
  ( cd "$1" && ci "$2" improve tree ) >"$WORK/tree.out" 2>&1 || { cat "$WORK/tree.out"; return 1; }
  grep -q "^$3 *under $4 " "$WORK/tree.out" || { echo "$3 is not under $4:"; cat "$WORK/tree.out"; return 1; }
}
# descends <dir> <user> <step> <ancestor>: walking up the improve tree from step reaches ancestor. The cases share
# one root, so a later case's step may hang under a version an earlier case added (improve's rule: the latest
# version of what it derives from).
descends() {
  [ -n "$3" ] && [ -n "$4" ] || { echo "descends: a step is missing (the publish before failed)"; return 1; }
  ( cd "$1" && ci "$2" improve tree ) >"$WORK/tree.out" 2>&1 || { cat "$WORK/tree.out"; return 1; }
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
  # the story's words (T17) and notes (T28): every folder holds the recorder's templates and admits them (setup_dir)
  # trees per output folder (M3): user-a maps them once; user-b's folder learns them on rebuild
  ( cd "$A" && ci user-a improve tree map figures/qc pk-qc && ci user-a improve tree map figures/eda pk-eda \
      && ci user-a improve tree map data/derived pk-eda && ci user-a improve tree map models pk-models ) >"$WORK/setup.out" 2>&1 \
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
  setup_dir user-b "$B" && ( cd "$B" && ci user-b improve rebuild --no-files ) >"$WORK/rebuild.out" 2>&1 || cat "$WORK/rebuild.out" >&2
}
RI="ci user-b recorder"

cases_improve() {
IMP="kton-cockpit-improve"
if wanted T1; then begin T1 "first publish"
  then_ "$IMP" "QC and EDA are improve steps of user-a's" sh -c "test -n '$(step_of "$A" "$QC")' -a -n '$(step_of "$A" "$EDA1")'"
  then_ recorder "the recorder module is there: cockpit recorder answers" runs "$A" ci user-a recorder help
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

# shim_run <user> <dir> <control stream>: NONMEM through the cockpit improve nmfe75 shim (it runs on the run server's
# nmfe75 tool and plays the outputs back here); prints "<foton> <step>" of the run, from the shim's executed.json
shim_run() {
  local u=$1 d=$2 ctl=$3
  ( cd "$d" && ci "$u" improve nmfe75 "$ctl" "${ctl%.ctl}.lst" ) >"$WORK/shim.out" 2>&1 || { cat "$WORK/shim.out" >&2; return 1; }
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
  then_ "$IMP" "tree --check: every link and parent as recorded" sh -c "cd '$B' && as-user-b improve tree --check > '$WORK/check.out' 2>&1; grep -q ' 0 mismatch' '$WORK/check.out' || { cat '$WORK/check.out'; exit 1; }"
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
  then_ "$IMP" "reproduce --json runs it in a child step and says differs, naming the file" sh -c "cd '$A' && { as-user-a improve reproduce '$ST' --json > '$WORK/r37.json' || true; } && python3 -I -c \"import json,sys; s=[x for x in json.load(open('$WORK/r37.json'))['steps'] if x['foton']=='$ST']; sys.exit(0 if s and s[0]['state']=='differs' and s[0].get('reproduce') and any(o['path']=='figures/t/stamp.txt' and not o['same'] for o in s[0].get('outputs') or []) else 1)\" || { cat '$WORK/r37.json'; exit 1; }"
  then_ "$IMP" "no reproduces claim about it was said here (the child step is the record)" sh -c "cd '$A' && ! grep -rls '$ST' .kton/nekton 2>/dev/null | xargs -r grep -l 'reproduces' | grep -q ."
  then_ "recorder ($IMP: StoryReader, reproductions)" "the story of stamp.txt shows the reproduction and that it differs" sh -c "cd '$A' && as-user-a recorder story figures/t/stamp.txt > '$WORK/s37' && grep -qi 'reproduc' '$WORK/s37' && grep -qi 'differs' '$WORK/s37' || { cat '$WORK/s37'; exit 1; }"
  end_
fi

if wanted T12; then begin T12 "a newer version of what is checked out"
  fresh_bi
  then_ recorder "checkout run2" runs "$B" $RI checkout "$RUN2"
  ( cd "$A/models" && echo '$THETA 2' >> run2.mod ) 2>/dev/null
  RUN2V2=$(ipub user-a "$A" "nmfe75 models/run2.mod models/run2.lst" models/run2.mod,data/derived/pk_obs.csv models/run2.lst,models/run2.ext 2>/dev/null)
  ( cd "$B" && ci user-b improve rebuild --no-files ) >/dev/null 2>&1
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
# ---- T20-T36 on improve (MH 16.12.: complete coverage). Where git checks a commit or a branch, improve checks the
# improve steps (tree), their texts (story) and the check-out manifest. A case fails at the first Then that does not
# hold; owner names who builds it (my coverage column: Improve_side_recorder_proposals.md, ui-design COVERAGE.md).
RA="ci user-a recorder"
# traced <dir> <command>: run a command in dir under the shim, into the folder's trace log (as run.sh's own, which
# is defined after the improve cases run)
traced() { [ -n "$SHIM" ] || { echo "no shim (gcc)"; return 1; }
  ( cd "$1" && mkdir -p .kton/local && KTON_TRACE_LOG="$1/.kton/local/trace.tsv" KTON_TRACE_HASH="$1" LD_PRELOAD="$SHIM" sh -c "$2" ); }
# improve_raw <folder path>: improve's own listing of a folder, through its REST API and nothing of kton: one
# line per step ("step <path>") and per file ("file <path> <sha256>": sha256Hash, or fileHash where 4.4.6 lists it
# so), sorted. The token file is only read.
improve_raw() {
  python3 -I - "$IMPROVE_URL" "$IMPROVE_USER_A_TOKEN_FILE" "$1" <<'PY'
import json, sys, urllib.parse, urllib.request
base, tokfile, root = sys.argv[1].rstrip("/"), sys.argv[2], sys.argv[3]
if not base.endswith("/v1"):
    base += "/v1"  # the API root names no version; the client appends it
t = json.load(open(tokfile)); tok = t.get("accessToken") or t.get("access_token")
def get(path, q=None):
    url = base + path + ("?" + urllib.parse.urlencode(q) if q else "")
    req = urllib.request.Request(url, headers={"Authorization": "Bearer " + tok, "Accept": "application/json"})
    with urllib.request.urlopen(req, timeout=60) as r:
        return json.load(r)
out = []
def walk(r, here):
    kind = (r.get("nodeType") or "").lower()
    if "step" in kind:
        out.append("step " + here)
    elif "file" in kind:
        out.append("file %s %s" % (here, (r.get("sha256Hash") or r.get("fileHash") or "").lower()))
    if r.get("hasChildrenIncludingFiles") or r.get("hasChildren") or "folder" in kind or "tree" in kind:
        for c in get("/resources/" + urllib.parse.quote(r["resourceId"], safe="") + "/resources"):
            walk(c, c.get("path") or (here.rstrip("/") + "/" + c.get("name", "")))
walk(get("/resources/path", {"path": root}), root)
print("\n".join(sorted(out)))
PY
}
fresh_ai() { # fresh_ai: a fresh working directory of user-a on the same root, records and files rebuilt
  AA="$WORK/a-$CASE"; rm -rf "$AA"
  setup_dir user-a "$AA" && ( cd "$AA" && ci user-a improve rebuild ) >"$WORK/rebuild.out" 2>&1 || cat "$WORK/rebuild.out" >&2
}
steps_in() { ( cd "$1" && ci "$2" improve tree ) 2>/dev/null | grep -c '^ST-'; } # steps_in <dir> <user>: improve steps in the root
# report_from_run1_r <dir>: two unpublished R steps on run1's output: a figure, then report.html from it
report_from_run1_r() {
  mkdir -p "$1/R" && cat > "$1/R/04_gof.R" <<'R' && cat > "$1/R/05_report.R" <<'R' && traced "$1" "Rscript R/04_gof.R" && traced "$1" "Rscript R/05_report.R"
dir.create("figures/run1", recursive = TRUE, showWarnings = FALSE)
writeLines(as.character(length(readLines("models/run1.lst"))), "figures/run1/gof.txt")
R
writeLines(c(readLines("figures/run1/gof.txt"), readLines("figures/qc/qc.csv")), "report.html")
R
}

if wanted T20; then begin T20 "check in a result"
  fresh_ai; report_from_run1_r "$AA" >/dev/null 2>&1
  then_ recorder "the two steps ran under the shim" present "$AA/report.html"
  then_ recorder "check-in report.html --json answers" sh -c "cd '$AA' && $RA check-in report.html --json > '$WORK/ci.json'"
  then_ recorder "it lists the 2 unpublished steps, each with its command, inputs and outputs" json "$WORK/ci.json" "len([s for s in j.get('new',[]) if s.get('command') and s.get('inputs') and s.get('outputs')])==2"
  then_ recorder "run1 and QC are listed as already checked in" json "$WORK/ci.json" "'$RUN1' in json.dumps(j.get('checkedIn',j)) and '$QC' in json.dumps(j.get('checkedIn',j))"
  then_ recorder "other changed files are listed as not part of it" sh -c "cd '$AA' && echo x > other.txt && $RA check-in report.html --json > '$WORK/ci2.json' && python3 -I -c \"import json,sys; j=json.load(open('$WORK/ci2.json')); sys.exit(0 if 'other.txt' in json.dumps(j.get('notPart',[])) else 1)\""
  n20=$(steps_in "$AA" user-a)
  then_ "recorder ($IMP: publish)" "with descriptions: one improve step per step, under user-a" sh -c "cd '$AA' && rm -f other.txt && $RA check-in report.html --describe 'R/04_gof.R=goodness of fit of run1' --describe 'R/05_report.R=the report' >/dev/null && [ \$(( \$(ci user-a improve tree | grep -c '^ST-') - $n20 )) -ge 2 ]"
  G20=$(cd "$AA" && $RA story figures/run1/gof.txt --json 2>/dev/null | python3 -I -c 'import json,sys; s=[x for x in json.load(sys.stdin)["steps"] if x.get("role")=="made"]; print(s[0]["id"] if s else "")' 2>/dev/null)
  fresh_bi
  then_ "$IMP (C5)" "the description is on the improve step: a second person's story reads it" sh -c "test -n '$G20' && cd '$B' && $RI checkout '$G20' >/dev/null && $RI story figures/run1/gof.txt --json | grep -q 'goodness of fit of run1'"
  end_
fi

if wanted T21; then begin T21 "a draft from an assistant is not signed"
  fresh_ai; report_from_run1_r "$AA" >/dev/null 2>&1
  snapshot "$AA" > "$WORK/snap"; n21=$(steps_in "$AA" user-a)
  then_ recorder "the MCP draft (kton_note) for the gof step is stored, marked as drafted" sh -c "cd '$AA' && $RA note R/04_gof.R --draft --description 'drafted: gof of run1' --json > '$WORK/d.json' && python3 -I -c \"import json,sys; j=json.load(open('$WORK/d.json')); sys.exit(0 if j.get('drafted') else 1)\""
  then_ "recorder ($IMP)" "nothing reaches improve by the draft: no new step, the folder as before" sh -c "[ \$(cd '$AA' && ci user-a improve tree | grep -c '^ST-') -eq $n21 ] && [ \"\$(cd '$AA' && find . -path ./.kton -prune -o -type f -print0 | sort -z | xargs -0 -r sha256sum)\" = \"\$(cat '$WORK/snap')\" ]"
  then_ recorder "check-in without confirming the drafted field refuses and names it" refuses "$AA" $RA check-in report.html --describe 'R/05_report.R=the report'
  then_ recorder "it names the unreviewed field" says "unreviewed"
  then_ "recorder ($IMP)" "after confirming, the steps are in improve, the draft's text on the gof step" sh -c "cd '$AA' && $RA check-in report.html --confirm-drafts --describe 'R/05_report.R=the report' >/dev/null && [ \$(ci user-a improve tree | grep -c '^ST-') -ge \$(( $n21 + 2 )) ] && $RA story figures/run1/gof.txt --json | grep -q 'drafted: gof of run1'"
  end_
fi

if wanted T22; then begin T22 "select a version"
  fresh_bi
  then_ recorder "checkout EDA v2" runs "$B" $RI checkout "$EDA2" --take R/03_eda.R
  then_ recorder "select EDA@v1 exits 0" runs "$B" $RI select "$EDA1"
  then_ recorder "EDA's outputs and script are at v1's bytes" sh -c "cd '$B' && ! grep -q 'decreasing' R/03_eda.R && cmp -s figures/eda/ids.txt '$AT2/figures/eda/ids.txt' && cmp -s data/derived/pk_obs.csv '$AT2/data/derived/pk_obs.csv'"
  then_ recorder "checkout --list says EDA v1" sh -c "cd '$B' && $RI checkout --list --json | grep -q '$EDA1'"
  s22=$(step_of "$A" "$EDA1")
  then_ recorder "the manifest names EDA v1's improve step" sh -c "test -n '$s22' || { echo 'no improve step for EDA v1'; exit 1; }"
  then_ recorder "  (in the manifest)" manifest_has "$B" "any(l.get('step','').endswith('$s22') for l in L)"
  then_ recorder "select EDA v2 gives back v2's bytes" sh -c "cd '$B' && $RI select '$EDA2' >/dev/null && grep -q 'decreasing' R/03_eda.R"
  end_
fi

if wanted T23; then begin T23 "inputs changed after select"
  fresh_bi
  then_ recorder "checkout run1 (made from EDA v1's dataset), then EDA v2" sh -c "cd '$B' && $RI checkout '$RUN1' >/dev/null && $RI checkout '$EDA2' --take data/derived/pk_obs.csv --take R/03_eda.R --take figures/eda/ids.txt --take figures/eda/cmax.txt --take figures/eda/n.txt >/dev/null"
  then_ recorder "select EDA v1 stops: run1's inputs would change; it says so" refuses "$B" $RI select "$EDA1"
  then_ recorder "the refusal names run1 and the three choices" sh -c "{ grep -q '$RUN1' '$WORK/out' || grep -q run1 '$WORK/out'; } && grep -q -- --rerun '$WORK/out' && grep -q -- --with-matching '$WORK/out' && grep -q -- --keep-as-is '$WORK/out'"
  then_ recorder "with --keep-as-is, status --json marks run1 inputs changed, with the file" sh -c "cd '$B' && $RI select '$EDA1' --keep-as-is >/dev/null && $RI status --json > '$WORK/st.json' && python3 -I -c \"import json,sys; s=json.dumps(json.load(open('$WORK/st.json'))); sys.exit(0 if 'inputs changed' in s and 'pk_obs.csv' in s else 1)\""
  end_
fi

if wanted T24; then begin T24 "bring several steps in one act"
  fresh_bi
  then_ recorder "checkout EDA v2 and run2 in one act, --json lists whose each file becomes" sh -c "cd '$B' && $RI checkout '$EDA2' '$RUN2' --json --dry-run > '$WORK/m.json' && python3 -I -c \"import json,sys; s=json.dumps(json.load(open('$WORK/m.json'))); sys.exit(0 if '$EDA2' in s and '$RUN2' in s else 1)\""
  then_ recorder "then both steps' files are there, and the manifest names both improve steps" sh -c "cd '$B' && $RI checkout '$EDA2' '$RUN2' --take data/derived/pk_obs.csv >/dev/null && test -f models/run2.lst -a -f figures/eda/ids.txt"
  s24e=$(step_of "$A" "$EDA2"); s24r=$(step_of "$A" "$RUN2")
  then_ recorder "the manifest names both improve steps" sh -c "test -n '$s24e' -a -n '$s24r' || { echo 'an improve step id is missing'; exit 1; }"
  then_ recorder "  (both in the manifest)" manifest_has "$B" "any(l.get('step','').endswith('$s24e') for l in L) and any(l.get('step','').endswith('$s24r') for l in L)"
  end_
fi

if wanted T25; then begin T25 "record it as a version of mine"
  fresh_bi
  mkdir -p "$B/figures/b" "$B/R"; printf 'dir.create("figures/b", showWarnings = FALSE)\nwriteLines("mine", "figures/b/fig.txt")\n' > "$B/R/fig_b.R"
  FB=$(ipub user-b "$B" "Rscript R/fig_b.R" R/fig_b.R figures/b/fig.txt 2>/dev/null)
  then_ core "user-b's figure step is a foton and an improve step" sh -c "test -n '$FB' -a -n '$(step_of "$B" "$FB")'"
  then_ recorder "checkout QC --as-version-of <user-b's figure step> exits 0" runs "$B" $RI checkout "$QC" --as-version-of "$FB"
  then_ "recorder ($IMP: V7 parentStep)" "the brought step is recorded as a version of user-b's: the story says based on user-b's step" sh -c "cd '$B' && $RI story figures/qc/qc.csv --json > '$WORK/s25.json' && python3 -I -c \"import json,sys; m=[x for x in json.load(open('$WORK/s25.json'))['steps'] if x.get('role')=='made']; sys.exit(0 if m and any('$FB' in str(b) for b in m[0].get('basedOn') or []) else 1)\""
  then_ recorder "where a based-on exists already the option is refused" refuses "$B" $RI checkout "$EDA2" --as-version-of "$EDA1"
  end_
fi

if wanted T26; then begin T26 "leave kton (improve: the project is the improve folder)"
  fresh_ai
  improve_raw "$IROOT" > "$WORK/raw26.before" 2>"$WORK/raw26.err"
  then_ core "delete .kton: the scripts rerun without kton" sh -c "cd '$AA' && rm -rf .kton && env -u LD_PRELOAD Rscript R/02_qc.R && test -f figures/qc/qc.csv"
  improve_raw "$IROOT" > "$WORK/raw26.after" 2>>"$WORK/raw26.err"
  then_ "$IMP (V8)" "improve itself (its REST API, no kton) still lists every step and file of the root" sh -c "grep -q '^step ' '$WORK/raw26.before' && cmp -s '$WORK/raw26.before' '$WORK/raw26.after' || { cat '$WORK/raw26.err'; diff '$WORK/raw26.before' '$WORK/raw26.after' | head; exit 1; }"
  then_ "$IMP (V8)" "  (run2's listing is in improve with its bytes)" sh -c "grep -q \"/run2.lst \$(sha256sum '$A/models/run2.lst' | cut -c1-64)\$\" '$WORK/raw26.after'"
  end_
fi

if wanted T27; then begin T27 "record this folder"
  F27="$WORK/f27"; rm -rf "$F27"
  setup_dir user-a "$F27"
  then_ "$IMP (F2: setup)" "the folder is bound to the improve root" present "$F27/.kton/cockpit.config.json"
  mkdir -p "$F27/data/raw"; echo 'a,b' > "$F27/data/raw/x.csv"; printf 'writeLines(as.character(length(readLines("data/raw/x.csv"))), "n.txt")\n' > "$F27/count.R"
  then_ recorder "record on exits 0" runs "$F27" ci user-a recorder record on
  then_ shim "the script reading data/raw/x.csv runs under the shim" traced "$F27" "Rscript count.R"
  then_ recorder "it is recorded, x.csv known by hash" sh -c "cd '$F27' && ci user-a recorder check-in n.txt --json > '$WORK/c.json' && grep -q \$(sha256sum data/raw/x.csv | cut -c1-64) '$WORK/c.json'"
  ( cd "$F27" && ci user-a recorder check-in n.txt --hash-only data/raw/x.csv --describe 'count.R=count' ) > "$WORK/c27.out" 2>&1; c27=$?
  B="$WORK/b-T27"; rm -rf "$B"; setup_dir user-b "$B" && ( cd "$B" && ci user-b improve rebuild ) >/dev/null 2>&1
  then_ "recorder ($IMP: F2 hash-only input)" "check-in with x.csv known by hash only publishes n.txt" sh -c "[ $c27 -eq 0 ] && test -f '$B/n.txt' || { cat '$WORK/c27.out'; exit 1; }"
  then_ "$IMP (F2)" "x.csv never reaches improve: a fresh folder gets no x.csv" absent "$B/data/raw/x.csv"
  then_ recorder "record off: nothing in the folder changes" sh -c "cd '$F27' && s=\$(find . -path ./.kton -prune -o -type f -print0 | sort -z | xargs -0 -r sha256sum) && ci user-a recorder record off >/dev/null && [ \"\$(find . -path ./.kton -prune -o -type f -print0 | sort -z | xargs -0 -r sha256sum)\" = \"\$s\" ]"
  then_ recorder "after record off, a new run is not recorded" sh -c "cd '$F27' && printf 'writeLines(\"m\", \"m.txt\")\n' > count2.R && KTON_TRACE_LOG='$F27/.kton/local/trace.tsv' KTON_TRACE_HASH='$F27' LD_PRELOAD='$SHIM' Rscript count2.R; ! ci user-a recorder check-in m.txt --json 2>/dev/null | grep -q count2.R"
  end_
fi

if wanted T28; then begin T28 "add a note later"
  fresh_ai
  then_ recorder "user-a adds a note on run2, signed" sh -c "cd '$AA' && $RA note '$RUN2' 'first look: fine' >/dev/null && $RA story models/run2.lst | grep -q 'first look: fine'"
  then_ recorder "user-a edits it before any review" runs "$AA" $RA note "$RUN2" --edit "first look: fine, OFV ok"
  fresh_bi
  then_ "recorder ($IMP: F5 shared statements)" "user-b sees user-a's note in a fresh folder (on improve, not by federating a folder)" sh -c "cd '$B' && $RI checkout '$RUN2' >/dev/null && $RI story models/run2.lst | grep -q 'first look: fine, OFV ok'"
  then_ core "user-b reviews run2 (a review statement, user-b's key)" sh -c "cd '$B' && ci user-b say reviews '$RUN2' value='T28 review by user-b' >/dev/null"
  then_ "recorder ($IMP: F5 shared statements)" "user-a's folder sees user-b's review" sh -c "cd '$AA' && $RA story models/run2.lst | grep -q 'T28 review by user-b'"
  then_ recorder "after user-b's review, user-a's edit is refused" refuses "$AA" $RA note "$RUN2" --edit "changed"
  then_ recorder "a new note is added instead, the earlier stays" sh -c "cd '$AA' && $RA note '$RUN2' 'second look' >/dev/null && $RA story models/run2.lst > '$WORK/s28' && grep -q 'second look' '$WORK/s28' && grep -q 'first look: fine, OFV ok' '$WORK/s28'"
  end_
fi

if wanted T29; then begin T29 "find a story by content"
  fresh_bi; cp "$A/figures/eda/ids.txt" "$B/ids.txt" 2>/dev/null
  then_ recorder "story of a copied file in a fresh folder of the root finds EDA by its hash" sh -c "cd '$B' && $RI story ids.txt --json | grep -q '$EDA2\|$EDA1'"
  then_ recorder "a changed byte finds nothing and says so" sh -c "echo x >> '$B/ids.txt' && cd '$B' && $RI story ids.txt > '$WORK/s29' 2>&1; ! grep -q '$EDA1\|$EDA2' '$WORK/s29' && grep -qi 'no published step\|no step\|not known\|nothing' '$WORK/s29'"
  end_
fi

if wanted T30; then begin T30 "hand over for review (improve: into improve's own review)"
  fresh_ai
  then_ "recorder ($IMP: F10 hand-over)" "review --hand-over run1 is accepted on improve" runs "$AA" $RA review --hand-over "$RUN1" --to "$(bname)"
  then_ "$IMP (F10)" "it names run1's improve step" says "$(step_of "$A" "$RUN1")"
  end_
fi

if wanted T31; then begin T31 "a step made by an assistant"
  fresh_ai
  then_ shim "a script run by an assistant session runs under the shim" traced "$AA" "KTON_AGENT=assistant Rscript R/02_qc.R"
  # on improve the person is the improve user the folder signs in as (not user-a): read from the answer, then checked
  then_ recorder "the step is marked agent of the person, waiting for the person" sh -c "cd '$AA' && $RA check-in figures/qc/qc.csv --json > '$WORK/c31.json' && python3 -I -c \"import json,sys; d=json.load(open('$WORK/c31.json')); p=d.get('person'); s=json.dumps(d); sys.exit(0 if p and 'agent of '+p in s and 'waiting for '+p in s else 1)\""
  end_
fi

if wanted T32; then begin T32 "restore from a failure"
  fresh_bi
  then_ recorder "checkout run2, then remove EDA" sh -c "cd '$B' && $RI checkout '$RUN2' >/dev/null && $RI checkout --remove '$EDA1' >/dev/null"
  then_ shim "the rerun fails on the missing dataset" sh -c "! ( cd '$B' && KTON_TRACE_LOG='$B/.kton/local/trace.tsv' KTON_TRACE_HASH='$B' LD_PRELOAD='$SHIM' nmfe75 models/run2.mod models/run2.lst )"
  then_ recorder "status --json shows missing pk_obs.csv made by EDA with the restore command" sh -c "cd '$B' && $RI status --json > '$WORK/st.json' && python3 -I -c \"import json,sys; s=json.dumps(json.load(open('$WORK/st.json'))); sys.exit(0 if 'missing' in s and 'pk_obs.csv' in s and '$EDA1' in s and 'restore' in s else 1)\""
  then_ recorder "restore pk_obs.csv brings it and EDA's other outputs" sh -c "cd '$B' && $RI restore data/derived/pk_obs.csv >/dev/null && test -f data/derived/pk_obs.csv -a -f figures/eda/ids.txt"
  end_
fi

if wanted T33; then begin T33 "base on"
  fresh_bi
  then_ recorder "base-on run2 exits 0" runs "$B" $RI base-on "$RUN2"
  then_ recorder "only what run2 read came, not its outputs" sh -c "test -f '$B/models/run2.mod' -a -f '$B/data/derived/pk_obs.csv' -a ! -e '$B/models/run2.lst'"
  printf '$PROBLEM run2 based on, renamed\n$DATA data/derived/pk_obs.csv\n' > "$B/models/b33.mod"
  B33=$(ipub user-b "$B" "nmfe75 models/b33.mod models/b33.lst" models/b33.mod,data/derived/pk_obs.csv models/b33.lst 2>/dev/null)
  then_ core "user-b's run on run2's base (another call) is a foton" test -n "$B33"
  then_ "$IMP (C-base)" "its improve step hangs under run2's: the base mark makes the parent for any call" parent_is "$B" user-b "$(step_of "$B" "$B33")" "$(step_of "$A" "$RUN2")"
  end_
fi

if wanted T34; then begin T34 "a working set"
  fresh_bi
  then_ recorder "set add run2 and EDA v2 --with-story, then set checkout: a clash between them is said first" sh -c "cd '$B' && $RI set add mine '$RUN2' '$EDA2' --with-story >/dev/null && ! $RI set checkout mine > '$WORK/out' 2>&1 && grep -q pk_obs.csv '$WORK/out'"
  end_
fi

if wanted T35; then begin T35 "switch working sets"
  fresh_bi
  then_ recorder "two sets; switching away and back keeps a run made on the first" sh -c "cd '$B' && $RI set add one '$RUN1' >/dev/null && $RI set add two '$QC' >/dev/null && $RI set checkout one >/dev/null && echo r > mine.txt && $RI set checkout two >/dev/null && $RI set checkout one >/dev/null && test -f mine.txt"
  end_
fi

if wanted T36; then begin T36 "doctor"
  fresh_ai
  snapshot "$AA" > "$WORK/snap"
  then_ "recorder (doctor)" "doctor --json answers" sh -c "cd '$AA' && $RA doctor --json > '$WORK/doc.json'"
  then_ recorder "one answer line and a row per layer with its state and reason" json "$WORK/doc.json" "isinstance(j.get('answer'),str) and {'L1','L2','L3','L4'} <= {c.get('area') for c in j.get('checks',[])} and all(c.get('verdict') and c.get('reason') for c in j['checks'])"
  then_ "$IMP (D1)" "rows of area improve for server, sign-in, CLI and tools, each with verdict and reason" json "$WORK/doc.json" "{'server','sign-in','cli','tools'} <= {c.get('item','').lower() for c in j.get('checks',[]) if c.get('area')=='improve' and c.get('verdict') and c.get('reason')}"
  then_ recorder "no file in the folder changed" untouched "$AA"
  end_
fi
}
