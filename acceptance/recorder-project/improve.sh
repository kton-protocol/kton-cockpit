# The improve variant of the whole-project cases; sourced by run.sh with BACKEND=improve (MH 16.12.: complete
# coverage on improve). The same project (gen.sh) worked through over the improve steps store: each person has a
# folder bound to one fresh improve root (cockpit improve setup), publishes into improve and checks out with
# `cockpit recorder`. Where git checks branches and commits, improve checks the improve steps, their
# parents (cockpit improve tree) and their texts. P3, P4, P5 and P7 have no git variant yet; they follow the
# README's one-line descriptions.
#
# From the environment, as acceptance/recorder-checkout/improve.sh (README.md there): IMPROVE_URL,
# IMPROVE_PARENT, IMPROVE_USER_A_TOKEN_FILE, IMPROVE_USER_B_TOKEN_FILE, IMPROVE_CLI, IMPROVE_TOOLS (Rscript
# and nmfe75), optionally IMPROVE_COCKPIT or IMPROVE_MODULE. The project's sh, python3, quarto and static_tool steps are labelled with the
# Rscript tool (a published step's run is pushed, the tool is its label) unless IMPROVE_TOOLS names them. P1.8
# runs the report's step in improve, so its program must map to a tool that can run it: name sh with the run
# server's bash tool, e.g. "sh":{"runserver":"default","tool":"bash"} (a 5.0 server) or
# "sh":{"runserver":"runserver","tool":"bash"} (a 4.4.6 server with a SLURM bash tool). The run's root stays in improve.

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
}

IROOT="${IMPROVE_PARENT:-}"; IROOT="${IROOT%/}/project-acceptance-$(date -u +%Y%m%dT%H%M%SZ)"
for u in user-a user-b; do
  case $u in user-a) tf=${IMPROVE_USER_A_TOKEN_FILE:-} ;; user-b) tf=${IMPROVE_USER_B_TOKEN_FILE:-} ;; esac
  mkdir -p "$WORK/keys-$u"
  printf '#!/bin/sh\nIMPROVE_TOKEN_FILE=%s KTON_KEYS=%s exec %s "$@"\n' "'$tf'" "'$WORK/keys-$u'" "'$ICOCKPIT'" > "$WORK/bin/as-$u"
  chmod +x "$WORK/bin/as-$u"
done
printf '#!/bin/sh\nu=$1; shift; exec "as-$u" "$@"\n' > "$WORK/bin/ci"; chmod +x "$WORK/bin/ci"

# user-b's improve user name: the reviewer a hand-over names (--to); a review nobody is invited to is refused
bname() { ci user-b improve whoami --server "$IMPROVE_URL" --json 2>/dev/null | python3 -I -c 'import json,sys; print(json.load(sys.stdin).get("user",""))' 2>/dev/null; }
settings() {
  python3 -I -c '
import json, sys
tools = json.loads(sys.argv[2])
for p in ("sh", "python3", "quarto", "static_tool"):
    tools.setdefault(p, tools["Rscript"])
print(json.dumps({"steps": "per-foton", "tree": "project", "cli": sys.argv[1], "tools": tools}))' "$IMPROVE_CLI" "$IMPROVE_TOOLS"
}
setup_dir() { # setup_dir <user> <dir>: a folder of the run's root, the recorder on there (as the git variant's record on)
  { ci "$1" improve setup --server "$IMPROVE_URL" --root "$IROOT" --dir "$2" --improve "$(settings)" \
      && ( cd "$2" && ci "$1" recorder record on ); } >"$WORK/setup.out" 2>&1 || { cat "$WORK/setup.out" >&2; return 1; }
}
# ipub <user> <dir> <command> <inputs,comma> <outputs,comma>: run the step there, then publish it; prints the foton id
ipub() {
  local u=$1 d=$2 cmd=$3 ins=$4 outs=$5 draft
  ( cd "$d" && sh -c "$cmd" ) >"$WORK/run.out" 2>&1 || { cat "$WORK/run.out" >&2; return 1; }
  draft=$(python3 -I -c 'import json,sys; print(json.dumps({"cmd": sys.argv[1], "inputs": sys.argv[2].split(","), "outputs": sys.argv[3].split(",")}))' "$cmd" "$ins" "$outs")
  ( cd "$d" && ci "$u" publish "$draft" ) >"$WORK/pub.out" 2>&1 || { cat "$WORK/pub.out" >&2; return 1; }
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
inm() { ipub "$1" "$2" "nmfe75 models/$3.mod models/$3.lst" "models/$3.mod,data/derived/pk.csv" "models/$3.lst,models/$3.ext"; } # inm <user> <dir> <run>
step_of() { [ -n "$1" ] && awk -F'\t' -v f="$1" '$1==f{s=$2} END{if(s)print s}' "$WORK/steps.tsv" 2>/dev/null; }
descends() { # descends <dir> <user> <step> <ancestor>: walking up the improve tree from step reaches ancestor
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
tree_ok() { ( cd "$1" && ci "$2" improve tree --check ) >"$WORK/tc.out" 2>&1 && grep -q ' 0 mismatch' "$WORK/tc.out" || { tail -5 "$WORK/tc.out"; return 1; }; }
# iinv <dir> <user> [check.py options]: the invariants over improve (I-7 is git's: --no-clean)
iinv() { local d=$1 u=$2; shift 2; inv "$d" --no-clean "$@" --cockpit "as-$u"; }
isnap() { python3 -I "$HERE/check.py" "$1" --take-snapshot "$WORK/snap" --cockpit as-user-b; }
fresh_bi() { # fresh_bi <dir>: a fresh folder of user-b on the root, records rebuilt without files
  rm -rf "$1"; setup_dir user-b "$1" && ( cd "$1" && ci user-b improve rebuild --no-files ) >"$WORK/rebuild.out" 2>&1 || cat "$WORK/rebuild.out" >&2
}
ibase() { # what P2-P7 rest on when P1 did not run: derive, run1, run2, run20 by user-a
  [ -n "${DERIVE:-}" ] || DERIVE=$(ipub user-a "$A" "sh R/01_derive.R" data/raw/pk.csv,R/01_derive.R data/derived/pk.csv)
  [ -n "${RUN1:-}" ] || RUN1=$(inm user-a "$A" run1)
  [ -n "${RUN2:-}" ] || RUN2=$(inm user-a "$A" run2)
  [ -n "${RUN20:-}" ] || RUN20=$(inm user-a "$A" run20)
}
RA="ci user-a recorder"; RB="ci user-b recorder"
# the shim (L1, and the L2 hook it starts), built as recorder-checkout/run.sh builds it
SHIM=""
command -v gcc >/dev/null && gcc -shared -fPIC -O2 -o "$WORK/libktontrace.so" "$REPO/recorder/shim/ktontrace.c" -ldl 2>/dev/null && SHIM="$WORK/libktontrace.so"
traced() { [ -n "$SHIM" ] || { echo "no shim (gcc)"; return 1; }
  ( cd "$1" && mkdir -p .kton/local && KTON_TRACE_LOG="$1/.kton/local/trace.tsv" KTON_TRACE_HASH="$1" LD_PRELOAD="$SHIM" sh -c "$2" ); }

world_project_improve() {
  A="$WORK/a"; : > "$WORK/steps.tsv"
  setup_dir user-a "$A" && sh "$HERE/gen.sh" "$A" "$SEED" && echo "project (improve, $IROOT, seed $SEED)"
}

cases_project_improve() {
IMP="kton-cockpit-improve"
# ================================================================ P1 on improve
if wanted P1; then
begin P1.1 "derive the NONMEM dataset from the delivered data" T1
  DERIVE=$(ipub user-a "$A" "sh R/01_derive.R" data/raw/pk.csv,R/01_derive.R data/derived/pk.csv)
  then_ "$IMP" "the derive step is published, an improve step" sh -c "[ -n '$DERIVE' ] && [ -n '$(step_of "$DERIVE")' ]"
  iinv "$A" user-a
end_
begin P1.2 "QC, EDA in R, EDA in Python" T1
  QC=$(ipub user-a "$A" "sh R/02_qc.R" data/derived/pk.csv,R/02_qc.R figures/qc/qc.csv)
  EDA=$(ipub user-a "$A" "sh R/03_eda.R" data/derived/pk.csv,R/03_eda.R figures/eda/summary.csv)
  EDAPY=$(ipub user-a "$A" "python3 py/eda_extra.py" data/derived/pk.csv,py/eda_extra.py figures/eda/extra.csv)
  then_ "$IMP" "the three are published" sh -c "[ -n '$QC' ] && [ -n '$EDA' ] && [ -n '$EDAPY' ]"
  iinv "$A" user-a --story figures/eda/extra.csv --produced $PRODUCED
end_
begin P1.3 "run1, run2 (based on run1)" T4
  RUN1=$(inm user-a "$A" run1); RUN2=$(inm user-a "$A" run2)
  then_ "$IMP" "both are published" sh -c "[ -n '$RUN1' ] && [ -n '$RUN2' ]"
  then_ "$IMP" "run2's improve step hangs under run1's (; based_on: run1)" descends "$A" user-a "$(step_of "$RUN2")" "$(step_of "$RUN1")"
  then_ recorder "the story of run2 says it is based on run1" sh -c "cd '$A' && $RA story models/run2.lst --json > '$WORK/s.json'"
  then_ recorder "  (basedOn names run1)" json "$WORK/s.json" "'$RUN1' in json.dumps([s.get('basedOn') for s in j['steps']])"
  iinv "$A" user-a --story models/run2.lst --produced $PRODUCED
end_
begin P1.4 "run3, covariates run10/run11, IIV run20" T4
  RUN3=$(inm user-a "$A" run3); RUN10=$(inm user-a "$A" run10); RUN11=$(inm user-a "$A" run11); RUN20=$(inm user-a "$A" run20)
  then_ "$IMP" "the four are published" sh -c "[ -n '$RUN3' ] && [ -n '$RUN10' ] && [ -n '$RUN11' ] && [ -n '$RUN20' ]"
  then_ "$IMP" "run11 descends from run10 (; based_on: run10)" descends "$A" user-a "$(step_of "$RUN11")" "$(step_of "$RUN10")"
  then_ "$IMP" "run10 descends from run2 (; based_on: run2)" descends "$A" user-a "$(step_of "$RUN10")" "$(step_of "$RUN2")"
  iinv "$A" user-a --story models/run11.lst --produced $PRODUCED
end_
begin P1.5 "VPC, the compare table, the report" T1
  VPC=$(ipub user-a "$A" "sh R/04_vpc.R" R/04_vpc.R,data/derived/pk.csv,models/run20.ext figures/vpc/vpc.csv)
  CMP=$(ipub user-a "$A" "sh R/05_compare.R" R/05_compare.R,models/run1.ext,models/run2.ext,models/run3.ext,models/run10.ext,models/run11.ext,models/run20.ext tables/compare.csv)
  REP=$(ipub user-a "$A" "sh bin/quarto render report/report.qmd" report/report.qmd,bin/quarto,tables/compare.csv,figures/vpc/vpc.csv report/report.html)
  then_ "$IMP" "the three are published" sh -c "[ -n '$VPC' ] && [ -n '$CMP' ] && [ -n '$REP' ]"
  then_ "$IMP" "tree --check: every improve parent as the records say" tree_ok "$A" user-a
  iinv "$A" user-a --story report/report.html --produced $PRODUCED
end_
if [ -x "$A/bin/static_tool" ]; then
begin P1.6 "a static binary the shim cannot see, declared by hand (L4)" P5
  STATIC=$(ipub user-a "$A" "bin/static_tool" bin/static_tool,data/derived/pk.csv tables/static.txt)
  then_ "$IMP" "it is published with what it read and wrote, as declared" sh -c "[ -n '$STATIC' ] && [ -n '$(step_of "$STATIC")' ]"
  then_ recorder "its story names the dataset with the derive step's version" sh -c "cd '$A' && $RA story tables/static.txt --json > '$WORK/s.json'"
  then_ recorder "  (used is the derive step)" json "$WORK/s.json" "any(i.get('used')=='$DERIVE' for s in j['steps'] for i in s.get('inputs') or [])"
  iinv "$A" user-a --story tables/static.txt --produced $PRODUCED
end_
else skip P1.6 "no gcc -static here: the static binary is not built" P5
fi
begin P1.7 "a fresh folder of another person checks out the report: every step it rests on comes, same bytes" T5
  A2="$WORK/a2"; fresh_bi "$A2"
  then_ recorder "checkout of the report writes the whole chain" sh -c "cd '$A2' && $RB checkout '$REP' > '$WORK/out' 2>&1 || { cat '$WORK/out'; exit 1; }"
  then_ recorder "every produced file is there with user-a's bytes" sh -c "cd '$A2' && for f in data/derived/pk.csv models/run20.ext tables/compare.csv figures/vpc/vpc.csv report/report.html; do cmp -s \"\$f\" '$A'/\"\$f\" || { echo \"\$f differs or missing\"; exit 1; }; done"
  iinv "$A2" user-b --story report/report.html --produced $PRODUCED
end_
begin P1.8 "reproduce the report bottom-up in improve, same hashes (improve is the reference, MH)" "reproduce (MH 14.12.)"
  # Each run's answer is kept in its own file (.reproduce/, not committed). A step whose program has no tool
  # on this server is named and skipped, never counted; any other failed or differing step fails P1.8, and
  # at least one step must really reproduce with the same bytes (cockpit-runtime, 30.12.).
  then_ "$IMP (reproduce)" "cockpit improve reproduce <report> --json answers" sh -c "cd '$A2' && { ci user-b improve reproduce '$REP' --json > '$WORK/r.json' || true; } && mkdir -p '$HERE/.reproduce' && cp '$WORK/r.json' \"$HERE/.reproduce/\$(date -u +%Y%m%dT%H%M%SZ)-P1.8.json\" && grep -q '\"steps\"' '$WORK/r.json' || { cat '$WORK/r.json'; exit 1; }"
  then_ "$IMP (reproduce)" "  (at least one step reproduces with the same bytes; none differs or failed but for a missing tool, named)" python3 -I -c '
import json, re, sys
steps = json.load(open(sys.argv[1]))["steps"]
notool = re.compile(r"^(no tool for \S+ in repo\.improve\.tools|tool .+ on .+: ResolveTool: no tool \x22[^\x22]*\x22( on runserver \x22[^\x22]*\x22)? found)$")
bad, skipped, ok = [], [], 0
for s in steps:
    st, why = s.get("state"), s.get("detail", "")
    if st == "reproduces" and s.get("outputs") and all(o.get("same") for o in s["outputs"]):
        ok += 1
    elif st == "failed" and notool.search(why):
        skipped.append("skipped, not reproducible here: %s %s" % (s.get("foton", "")[:19], why))
    else:
        bad.append("%s %s: %s" % (s.get("foton", "")[:19], st, why))
open(sys.argv[2], "w").write("".join(x + "\n" for x in skipped))
for b in bad:
    print("FAIL", b)
if not ok:
    print("FAIL no step reproduced with the same bytes")
sys.exit(1 if bad or not ok else 0)' "$WORK/r.json" "$WORK/r18.skip"
  if [ -s "$WORK/r18.skip" ]; then sed "s/^/   ~ /" "$WORK/r18.skip"; fi
  then_ recorder "the story of the report shows the reproduction" sh -c "cd '$A2' && $RB story report/report.html | grep -qi 'reproduced'"
end_
fi

# ================================================================ P2 on improve
if wanted P2; then
ibase
begin P2.1 "handover: user-b checks out user-a's run2" T5
  B="$WORK/b"; fresh_bi "$B"
  then_ recorder "checkout run2 brings it and the derive step" sh -c "cd '$B' && $RB checkout '$RUN2' > '$WORK/out' 2>&1 || { cat '$WORK/out'; exit 1; }"
  then_ recorder "run2's files and the dataset are user-a's bytes" sh -c "cd '$B' && cmp -s models/run2.lst '$A/models/run2.lst' && cmp -s data/derived/pk.csv '$A/data/derived/pk.csv'"
  iinv "$B" user-b --story models/run2.lst --produced $PRODUCED
end_
begin P2.2 "user-b reads user-a's story of run2: the publisher's ids" T18
  then_ recorder "story names run2 and the derive step by user-a's ids" sh -c "cd '$B' && $RB story models/run2.lst --json > '$WORK/s.json'"
  then_ recorder "  (both ids in the story)" sh -c "grep -q '$RUN2' '$WORK/s.json' && grep -q '${DERIVE:-none}' '$WORK/s.json'"
  iinv "$B" user-b
end_
begin P2.3 "parallel: user-a revises the derivation and reruns run2; user-b tries a variant of run2" T3
  ( cd "$A" && sed -i 's/","\$3","/","int(\$3*10)\/10","/' R/01_derive.R && grep -q 'int(' R/01_derive.R )
  DERIVE2=$(ipub user-a "$A" "sh R/01_derive.R" data/raw/pk.csv,R/01_derive.R data/derived/pk.csv)
  RUN2V2=$(inm user-a "$A" run2)
  ( cd "$B" && printf '; based_on: run2\n$PROBLEM run2b\n$DATA data/derived/pk.csv\n$THETA 2\n' > models/run2b.mod )
  RUN2B=$(inm user-b "$B" run2b)
  then_ "$IMP" "user-a's derive v2 and run2 v2, user-b's run2b are published" sh -c "[ -n '$DERIVE2' ] && [ -n '$RUN2V2' ] && [ -n '$RUN2B' ]"
  then_ "$IMP" "  (derive v2 under derive)" descends "$A" user-a "$(step_of "$DERIVE2")" "$(step_of "$DERIVE")"
  then_ "$IMP" "  (run2b under run2)" descends "$B" user-b "$(step_of "$RUN2B")" "$(step_of "$RUN2")"
  iinv "$A" user-a; iinv "$B" user-b
end_
begin P2.4 "user-b checks out run2 v2: the dataset clashes, refused, nothing changes" T7
  # user-a published run2 v2 after B was rebuilt (P2.1): B is brought up to date first, as a person does
  then_ "$IMP" "B is brought up to date: improve rebuild --no-files" sh -c "cd '$B' && ci user-b improve rebuild --no-files > '$WORK/rebuild.out' 2>&1 || { cat '$WORK/rebuild.out'; exit 1; }"
  isnap "$B"
  then_ recorder "checkout of run2 v2 with no choice is refused" refuses "$B" $RB checkout "$RUN2V2"
  # the reason first: an unknown step is refused too, and must not pass for the clash
  then_ recorder "  (for the clash: the refusal names data/derived/pk.csv)" sh -c "grep -q 'data/derived/pk.csv' '$WORK/out' || { cat '$WORK/out'; exit 1; }"
  then_ recorder "it names the dataset with --take and --keep" sh -c "grep -q -- '--take' '$WORK/out' && grep -q -- '--keep' '$WORK/out' || { cat '$WORK/out'; exit 1; }"
  iinv "$B" user-b --snapshot "$WORK/snap"
end_
begin P2.5 "user-b keeps the dataset and takes run2 v2's outputs" T7
  then_ recorder "checkout --keep data/derived/pk.csv --take models/run2.lst" sh -c "cd '$B' && $RB checkout '$RUN2V2' --keep data/derived/pk.csv --take models/run2.lst > '$WORK/out' 2>&1 || { cat '$WORK/out'; exit 1; }"
  then_ recorder "run2.lst is v2's, the dataset is still v1's" sh -c "cd '$B' && cmp -s models/run2.lst '$A/models/run2.lst' && ! cmp -s data/derived/pk.csv '$A/data/derived/pk.csv'"
  iinv "$B" user-b
end_
begin P2.6 "user-b's list: run2 here is v2, from user-a" T12
  then_ recorder "checkout --list --json names run2.lst with v2" sh -c "cd '$B' && $RB checkout --list --json > '$WORK/l.json'"
  then_ recorder "  (models/run2.lst: version run2 v2)" json "$WORK/l.json" "any(f['path']=='models/run2.lst' and f['version']=='$RUN2V2' for f in j['files'])"
  iinv "$B" user-b
end_
fi

# ================================================================ P3: data revision cascade (PROJECT-E2E.md; improve)
# Starts from the end of P1 (run P1 with it).
if wanted P3; then
if [ -z "${REP:-}" ]; then skip P3 "starts from the end of P1: run P1 P3 together" P3; else
begin P3.1 "deliver pk_v2.csv as a new version of the delivered data" P3
  ( cd "$A" && cp data/raw/pk_v2.csv data/raw/pk.csv )
  then_ recorder "status --json names the derive step's input data/raw/pk.csv as changed" sh -c "cd '$A' && $RA status --json > '$WORK/st.json' && grep -q 'data/raw/pk.csv' '$WORK/st.json'"
end_
begin P3.2 "checkout --list and the report's story name every step resting on v1" T18
  then_ recorder "story report/report.html --json" sh -c "cd '$A' && $RA story report/report.html --json > '$WORK/s3.json'"
  then_ recorder "  (derive, every model, VPC, compare, report in the story)" json "$WORK/s3.json" "all(x in json.dumps(j) for x in ['$DERIVE','$RUN1','$RUN2','$RUN3','$RUN10','$RUN11','$RUN20','$VPC','$CMP','$REP'])"
  # A's derive is P2.3's revision (DERIVE2), which rests on the v1 delivery too; without P2 it is derive v1.
  then_ recorder "checkout --list --json names QC and EDA too (they read the derived data)" sh -c "cd '$A' && $RA checkout --list --json > '$WORK/l3.json' && grep -q '$QC' '$WORK/l3.json' && grep -q '$EDA' '$WORK/l3.json' && grep -q '${DERIVE2:-$DERIVE}' '$WORK/l3.json'"
end_
begin P3.3 "rerun derive on v2 and publish: downstream shows input newer, one level at a time" T12
  DERIVEV2=$(ipub user-a "$A" "sh R/01_derive.R" data/raw/pk.csv,R/01_derive.R data/derived/pk.csv)
  then_ "$IMP" "derive on v2 is a version of the derive step in improve (never a root)" descends "$A" user-a "$(step_of "$DERIVEV2")" "$(step_of "$DERIVE")"
  then_ recorder "status names run1 (reads the dataset) with input newer, not the report (two levels down)" sh -c "cd '$A' && $RA status --json > '$WORK/st.json' && python3 -I -c \"import json,sys; j=json.load(open('$WORK/st.json')); s=json.dumps(j); sys.exit(0 if 'models/run1' in s and 'report/report.html' not in s else 1)\""
  iinv "$A" user-a
end_
begin P3.4 "rerun the chain to the report; publish" P3
  R1=$(inm user-a "$A" run1); R2=$(inm user-a "$A" run2); R3=$(inm user-a "$A" run3); R10=$(inm user-a "$A" run10); R11=$(inm user-a "$A" run11); R20=$(inm user-a "$A" run20)
  VPC3=$(ipub user-a "$A" "sh R/04_vpc.R" R/04_vpc.R,data/derived/pk.csv,models/run20.ext figures/vpc/vpc.csv)
  CMP3=$(ipub user-a "$A" "sh R/05_compare.R" R/05_compare.R,models/run1.ext,models/run2.ext,models/run3.ext,models/run10.ext,models/run11.ext,models/run20.ext tables/compare.csv)
  REP3=$(ipub user-a "$A" "sh bin/quarto render report/report.qmd" report/report.qmd,bin/quarto,tables/compare.csv,figures/vpc/vpc.csv report/report.html)
  then_ "$IMP" "the whole chain is published" sh -c "[ -n '$R1' ] && [ -n '$R2' ] && [ -n '$R20' ] && [ -n '$VPC3' ] && [ -n '$CMP3' ] && [ -n '$REP3' ]"
  then_ "$IMP" "  (run20)" descends "$A" user-a "$(step_of "$R20")" "$(step_of "$RUN20")"
  then_ "$IMP" "  (VPC)" descends "$A" user-a "$(step_of "$VPC3")" "$(step_of "$VPC")"
  then_ "$IMP" "  (report)" descends "$A" user-a "$(step_of "$REP3")" "$(step_of "$REP")"
  then_ "$IMP" "tree --check: every improve parent as the records say" tree_ok "$A" user-a
  iinv "$A" user-a --story report/report.html --produced $PRODUCED
end_
begin P3.5 "compare the report and the table with v1; the old report stays openable" T13
  then_ recorder "compare report/report.html <report v1> --json" sh -c "cd '$A' && $RA compare report/report.html '$REP' --json > '$WORK/c3.json'"
  then_ recorder "compare tables/compare.csv <compare v1> --json" sh -c "cd '$A' && $RA compare tables/compare.csv '$CMP' --json > /dev/null"
  then_ recorder "open report/report.html@<v1> gives a read-only copy outside the folder" sh -c "cd '$A' && p=\$($RA open 'report/report.html@$REP' | tail -1) && test -f \"\$p\" && test ! -w \"\$p\""
  then_ recorder "the new report's story reaches the v2 delivery only" sh -c "cd '$A' && $RA story report/report.html --json | grep -q \$(sha256sum data/raw/pk_v2.csv | cut -c1-64) && ! $RA story report/report.html --json | grep -q \$(sha256sum data/raw/pk_v1.csv | cut -c1-64)"
  then_ recorder "QC, not rerun, keeps saying it used v1" sh -c "cd '$A' && $RA story figures/qc/qc.csv --json | grep -q '$DERIVE'"
end_
fi
fi

# ================================================================ P4: review (PROJECT-E2E.md; improve: release of the reporting tree)
# Deviation from PROJECT-E2E: on git user-b publishes and user-a reviews (P4 starts from P2's branches). On
# improve P4 starts from P1, where the report is user-a's, so user-a hands it over and user-b reviews.
if wanted P4; then
if [ -z "${REP:-}" ]; then skip P4 "starts from the end of P1 (and P2): run P1 P2 P4 together" P4; else
begin P4.1 "user-a hands the report over for review in improve" F10
  then_ "recorder ($IMP: F10 hand-over)" "review --hand-over <report> is accepted and names the report's improve step" sh -c "cd '$A' && $RA review --hand-over '$REP' --to '$(bname)' > '$WORK/out' 2>&1 && grep -q '$(step_of "$REP")' '$WORK/out' || { cat '$WORK/out'; exit 1; }"
end_
begin P4.2 "user-b reviews: reads the story, comments, refuses" F5
  B4="$WORK/b4"; fresh_bi "$B4"
  then_ recorder "user-b checks out the report and reads its story" sh -c "cd '$B4' && $RB checkout '$REP' >/dev/null && $RB story report/report.html > /dev/null"
  then_ "recorder ($IMP: F10 review)" "user-b refuses with a comment" sh -c "cd '$B4' && $RB review --refuse '$REP' --comment 'VPC bins too wide' > '$WORK/out' 2>&1 || { cat '$WORK/out'; exit 1; }"
  then_ "recorder ($IMP: F5 shared statements)" "user-a's story of the report shows the refusal and the comment" sh -c "cd '$A' && $RA story report/report.html | grep -q 'VPC bins too wide'"
end_
begin P4.3 "user-a fixes the VPC, reruns VPC and report, hands over again; user-b approves" F10
  ( cd "$A" && printf '\n# narrower bins\n' >> R/04_vpc.R )
  VPC4=$(ipub user-a "$A" "sh R/04_vpc.R" R/04_vpc.R,data/derived/pk.csv,models/run20.ext figures/vpc/vpc.csv)
  REP4=$(ipub user-a "$A" "sh bin/quarto render report/report.qmd" report/report.qmd,bin/quarto,tables/compare.csv,figures/vpc/vpc.csv report/report.html)
  then_ "$IMP" "the new report is a version of the report in improve" descends "$A" user-a "$(step_of "$REP4")" "$(step_of "$REP")"
  then_ "recorder ($IMP: F10)" "hand over the new report, user-b approves" sh -c "cd '$A' && $RA review --hand-over '$REP4' --to '$(bname)' >/dev/null && cd '$B4' && ci user-b improve rebuild --no-files >/dev/null && $RB review --approve '$REP4' >/dev/null"
  then_ "recorder ($IMP: F10)" "the story shows both rounds in order: refused, then approved" sh -c "cd '$A' && $RA story report/report.html > '$WORK/s4' && grep -n -i 'refus' '$WORK/s4' | head -1 | cut -d: -f1 > '$WORK/l1' && grep -n -i 'approv' '$WORK/s4' | head -1 | cut -d: -f1 > '$WORK/l2' && [ \$(cat '$WORK/l1') -lt \$(cat '$WORK/l2') ]"
  then_ "$IMP" "the reporting tree is released in improve (no release in the improve module yet)" false
  then_ recorder "the story shows the description" sh -c "cd '$A' && ci user-a say describes '$REP4' value='the report, VPC fixed' >/dev/null && $RA story report/report.html | grep -q 'the report, VPC fixed'"
end_
fi
fi

# ================================================================ P5: capture fallbacks and mixed tools (PROJECT-E2E.md; improve)
if wanted P5; then
ibase
begin P5.0 "R and NONMEM under the shim (L1)" P5
  then_ shim "QC and run3 run under the shim" traced "$A" "sh R/02_qc.R && nmfe75 models/run3.mod models/run3.lst"
  then_ recorder "check-in figures/qc/qc.csv --json lists the QC step with the dataset as observed input" sh -c "cd '$A' && $RA check-in figures/qc/qc.csv --json > '$WORK/c50.json' && grep -q 'data/derived/pk.csv' '$WORK/c50.json'"
end_
begin P5.1 "Python under the L2 hook: its inputs are recorded" P5
  ( cd "$A" && rm -f figures/eda/extra.csv )
  then_ shim "eda_extra.py runs under the shim (the L2 hook starts with it)" traced "$A" "python3 py/eda_extra.py"
  then_ recorder "check-in figures/eda/extra.csv --json lists the python step with the dataset as observed input" sh -c "cd '$A' && $RA check-in figures/eda/extra.csv --json > '$WORK/c5.json' && grep -q 'eda_extra.py' '$WORK/c5.json' && grep -q 'data/derived/pk.csv' '$WORK/c5.json'"
end_
begin P5.2 "a static tool L1 cannot see, declared by hand (L4), reaches improve as its own step" P5
  if [ -x "$A/bin/static_tool" ]; then
    ( cd "$A" && bin/static_tool ) >/dev/null 2>&1
    then_ recorder "record/link declares its inputs by hand" sh -c "cd '$A' && $RA link tables/static.txt --in bin/static_tool --in data/derived/pk.csv --cmd bin/static_tool > '$WORK/out' 2>&1 || { cat '$WORK/out'; exit 1; }"
    then_ recorder "a declared input that does not exist is refused" refuses "$A" $RA link tables/static.txt --in no/such/file.csv --cmd bin/static_tool
    then_ recorder "check-in publishes it: an improve step under the derive step" sh -c "cd '$A' && $RA check-in tables/static.txt --describe 'bin/static_tool=line count' >/dev/null"
  else
    then_ shim "gcc -static built the static tool" false
  fi
end_
begin P5.3 "a NONMEM file run outside the shim: file analysis (L3) proposes \$DATA" P5
  ( cd "$A" && nmfe75 models/run3.mod models/run3.lst ) >/dev/null 2>&1
  then_ recorder "check-in models/run3.lst --json proposes data/derived/pk.csv as analysed input" sh -c "cd '$A' && $RA check-in models/run3.lst --json > '$WORK/c53.json' && grep -q 'analys' '$WORK/c53.json' && grep -q 'data/derived/pk.csv' '$WORK/c53.json'"
end_
begin P5.4 "doctor's layer table matches what the project captured" D1
  then_ recorder "doctor --json" sh -c "cd '$A' && $RA doctor --json > '$WORK/d5.json'"
  then_ recorder "L1, L2 and L4 work: what the project captured (R/NONMEM, Python, the hand-declared tool)" json "$WORK/d5.json" "all(any(c.get('area')==a and c.get('verdict')=='works' for c in j.get('checks',[])) for a in ('L1','L2','L4'))"
  then_ "$IMP (D1)" "rows of area improve for server, sign-in, CLI and tools, each with verdict and reason" json "$WORK/d5.json" "{'server','sign-in','cli','tools'} <= {c.get('item','').lower() for c in j.get('checks',[]) if c.get('area')=='improve' and c.get('verdict') and c.get('reason')}"
  then_ recorder "the story marks each input as observed, analysed or declared" sh -c "cd '$A' && $RA story tables/static.txt --json | grep -q 'declared'"
end_
fi

# ================================================================ P7: size (PROJECT-E2E.md: P1 at x10; no limit yet, the times recorded)
# Deviation: PROJECT-E2E has 3 users; the improve variant has the two accounts of the environment.
if wanted P7; then
ibase
N7=${P7_RUNS:-60}
begin P7.1 "P1 at x10: 10 datasets, $N7 models on them, published by user-a" P7
  : > "$WORK/p7.times"; n7=0; before=$(cd "$A" && ci user-a improve tree | grep -c '^ST-')
  # The datasets come from a script (a step improve can run: python3 has a tool), not from cp, which has
  # none: a call with no tool gets no improve step, and the models on its output none either.
  mkdir -p "$A/py" && cat > "$A/py/mkset.py" <<'MKSET'
import sys
d = sys.argv[1]
src = open("data/derived/pk.csv").read()
open("data/derived/pk_%s.csv" % d, "w").write(src + "# set %s\n" % d)
MKSET
  for d in $(seq 1 10); do
    ipub user-a "$A" "python3 py/mkset.py $d" py/mkset.py,data/derived/pk.csv data/derived/pk_$d.csv > /dev/null && n7=$((n7+1))
  done
  for i in $(seq 100 $((99 + N7))); do
    d=$(( (i - 100) % 10 + 1 ))
    ( cd "$A" && printf '; based_on: run2\n$PROBLEM run%s\n$DATA data/derived/pk_%s.csv\n$THETA %s\n' "$i" "$d" "$i" > "models/run$i.mod" )
    t0=$(date +%s)
    ipub user-a "$A" "nmfe75 models/run$i.mod models/run$i.lst" "models/run$i.mod,data/derived/pk_$d.csv" "models/run$i.lst,models/run$i.ext" > /dev/null && n7=$((n7+1))
    echo "publish run$i $(( $(date +%s) - t0 ))" >> "$WORK/p7.times"
  done
  after=$(cd "$A" && ci user-a improve tree | grep -c '^ST-')
  then_ "$IMP" "all $((N7 + 10)) publishes went through" sh -c "[ $n7 -eq $((N7 + 10)) ] || { echo '$n7 of $((N7 + 10)) published'; exit 1; }"
  then_ "$IMP" "improve holds $((N7 + 10)) new steps (had $before, has $after)" sh -c "[ $((after - before)) -eq $((N7 + 10)) ]"
end_
begin P7.2 "user-b at that size: rebuild, story, checkout --list, checkout; times recorded" P7
  B7="$WORK/b7"; rm -rf "$B7"; setup_dir user-b "$B7"
  t0=$(date +%s); ( cd "$B7" && ci user-b improve rebuild --no-files ) >"$WORK/rebuild.out" 2>&1; echo "rebuild --no-files $(( $(date +%s) - t0 ))" >> "$WORK/p7.times"
  LAST=$(cd "$A" && ci user-a recorder story models/run$((99 + N7)).lst --json 2>/dev/null | python3 -I -c 'import json,sys; s=[x for x in json.load(sys.stdin)["steps"] if x.get("role")=="made"]; print(s[0]["id"] if s else "")' 2>/dev/null)
  t0=$(date +%s); ( cd "$B7" && $RB checkout "$LAST" ) >/dev/null 2>&1; echo "checkout $(( $(date +%s) - t0 ))" >> "$WORK/p7.times"
  t0=$(date +%s); ( cd "$B7" && $RB checkout --list ) >/dev/null 2>&1; echo "checkout --list $(( $(date +%s) - t0 ))" >> "$WORK/p7.times"
  t0=$(date +%s); ( cd "$B7" && $RB story models/run$((99 + N7)).lst ) >/dev/null 2>&1; echo "story $(( $(date +%s) - t0 ))" >> "$WORK/p7.times"
  cp "$WORK/p7.times" "$HERE/results/P7-improve-times.txt" 2>/dev/null
  then_ "$IMP" "tree --check in user-b's folder: 0 mismatches" tree_ok "$B7" user-b
  then_ recorder "the last model came with run2 and the dataset" sh -c "test -n '$LAST' && test -f '$B7/data/derived/pk.csv'"
  iinv "$B7" user-b
end_
fi

# ================================================================ P6 on improve: break and repair
if wanted P6; then
ibase
C="$WORK/c"; fresh_bi "$C"
begin P6.1 "put back: a check-out removed leaves the folder as before it" T14
  isnap "$C"
  then_ recorder "checkout run1" sh -c "cd '$C' && $RB checkout '$RUN1' > '$WORK/out' 2>&1 || { cat '$WORK/out'; exit 1; }"
  then_ recorder "checkout --remove run1" sh -c "cd '$C' && $RB checkout --remove '$RUN1' > '$WORK/out' 2>&1 || { cat '$WORK/out'; exit 1; }"
  iinv "$C" user-b --snapshot "$WORK/snap"
end_
begin P6.2 "restore: run2's dataset deleted, restore brings it back as run2 read it" T16
  ( cd "$C" && $RB checkout "$RUN2" >/dev/null 2>&1 && rm -f data/derived/pk.csv )
  then_ recorder "restore run2 --json offers the dataset" sh -c "cd '$C' && $RB restore '$RUN2' --json > '$WORK/r.json'"
  then_ recorder "  (data/derived/pk.csv, missing)" json "$WORK/r.json" "any(b['path']=='data/derived/pk.csv' and b['here']=='missing' for b in j['bring'])"
  then_ recorder "restore run2 brings it back" sh -c "cd '$C' && $RB restore '$RUN2' > '$WORK/out' 2>&1 || { cat '$WORK/out'; exit 1; }"
  then_ recorder "  (same bytes as run2 read)" sh -c "cd '$C' && h=sha256:\$(sha256sum data/derived/pk.csv | cut -c1-64) && python3 -I -c \"import json,sys; j=json.load(open('$WORK/r.json')); sys.exit(0 if any(b['hash']=='\$h' for b in j['bring']) else 1)\""
  iinv "$C" user-b
end_
begin P6.3 "an interrupted check-out is never half: refused or undone, the folder byte-identical" T13
  # on improve the check-out sees the directory before it writes anything and refuses then ("nothing was
  # written"); undoing what it wrote is the other way to stay whole. Either way the folder is unchanged.
  ( cd "$C" && rm -f models/run20.lst models/run20.ext data/derived/pk.csv && mkdir data/derived/pk.csv )
  isnap "$C"
  then_ recorder "checkout run20 fails" refuses "$C" $RB checkout "$RUN20"
  then_ recorder "it says nothing was written, or that it is undone" sh -c "grep -qE 'nothing was written|undone' '$WORK/out' || { cat '$WORK/out'; exit 1; }"
  iinv "$C" user-b --snapshot "$WORK/snap"
  ( cd "$C" && rmdir data/derived/pk.csv ) 2>/dev/null
end_
begin P6.4 "publish first: taking over an unpublished change is refused" T8
  ( cd "$C" && $RB checkout "$RUN2" >/dev/null 2>&1; printf '\n; my change\n' >> models/run2.mod )
  isnap "$C"
  then_ recorder "checkout run2 --take models/run2.mod over the unpublished change is refused" refuses "$C" $RB checkout "$RUN2" --take models/run2.mod
  then_ recorder "it says: publish first" says "publish first"
  iinv "$C" user-b --snapshot "$WORK/snap"
end_
skip P6.5 "improve: who may read user-a's steps is improve's permission, not a trust tier (as T19)" T19
fi
}
