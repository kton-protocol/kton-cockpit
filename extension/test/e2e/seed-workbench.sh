# Sourced by seed.sh (it has E2E, VOCAB, HOME, sayq and the keys of repo). Flow W: the workbench's views over invented
# data in a registry of its own, repo-w:
#   - qa.owner (test/e2e/packages/views) and qa.decide (test/e2e/packages/workbench), built here with ktonpkg
#     v0.9.13's scope CLI (an act through another package's control pins that package's sealed head, which is known
#     only once qa.owner is installed), each sealed with a throwaway key that is deleted afterwards;
#   - one proposal with qa.decide's review view (it opens on start), data claims in w.data and w.runs signed by a
#     throwaway lane key, the view's records scope w.records;
#   - a git mirror (kton.sources.dir) and a run artifact (kton.artifacts.dir) that the evidence opens, hash checked;
#   - two inbox messages with a "[from …]" prefix: one signed by the relay key the window trusts as a relay
#     (kton.inbox.relayKeys), one by another key (shown under its real signer).
W="$E2E/repo-w"; WSRC="$E2E/w-src"; WPK="$E2E/w-pkgs"
mkdir -p "$W" "$WSRC" "$WPK"
WK=$(mktemp -d)
"$E2E/bin/scope-0913" verticle "$WPK/qa.owner" qa.owner 1 --src /e2e/packages/views/qa.owner --key "$WK/qa.owner.key" >/dev/null
cd "$W"
git init -q
git config user.email qa@example.org
git config user.name qa
git commit -q --allow-empty -m "throwaway registry for the workbench views"
git remote add origin https://github.com/qa/workbench-e2e-w.git
cockpit init >/dev/null
cp -R "$E2E/repo/.kton/keys/." .kton/keys/
cp "$E2E/repo/.kton/local/identity.json" .kton/local/identity.json
rm -f .kton/keys/agent/qa-decider-claims.pub .kton/keys/agent/qa-decider.pub   # no look-alike here
cp "$VOCAB"/templates/*.json .kton/templates/
VOCAB="$VOCAB" node -e '
const fs=require("fs");const p=".kton/cockpit.config.json";const c=JSON.parse(fs.readFileSync(p));
c.repo={owner:"qa",name:"workbench-e2e-w"};c.persist=Object.assign(c.persist||{},{share:false});
c.query={image:"oci://oxigraph/oxigraph@sha256:10677fb643f8c5a7bfb03dd8f7971c79a84b01e795c24201c8cfa12fd569f1c0"};
c.trust=Object.assign(c.trust||{},{tiers:["self","agent"]});c.claims=c.claims||{};
const names=fs.readdirSync(process.env.VOCAB+"/templates").filter(f=>f.endsWith(".json")).map(f=>f.slice(0,-5));
c.claims.allowedTemplates=[...new Set([...(c.claims.allowedTemplates||[]),...names])];
fs.writeFileSync(p,JSON.stringify(c,null,2));'
cockpit keygen qa-lane >/dev/null
cockpit keygen qa-relay >/dev/null
cockpit keygen qa-mallory >/dev/null
cockpit keygen standin-runner >/dev/null
install_neutral
# the owner's sealed head, as the cockpit installed it: qa.decide's foreign acts pin it. qa.owner holds the spot-check,
# capture and proof controls (kind decision): a review view's package declares one control of kind decision, the one a
# decision on its proposal signs (ADR-035), so qa.decide keeps only decides and acts through the owner's for the rest
OWNER_HEAD=$(cockpit install "$WPK/qa.owner" --allow --json | node -e 'let s="";process.stdin.on("data",d=>s+=d).on("end",()=>{const f=(o)=>{if(o&&typeof o==="object"){if(typeof o.head==="string"&&/^sha256:[0-9a-f]{64}$/.test(o.head))return o.head;for(const v of Object.values(o)){const h=f(v);if(h)return h;}}};const h=f(JSON.parse(s));if(!h){console.error(s);process.exit(1);}console.log(h);})')
cp -R /e2e/packages/workbench/qa.decide "$WSRC/qa.decide"
OWNER_HEAD="$OWNER_HEAD" node -e '
const fs=require("fs");const p=process.argv[1];const t=fs.readFileSync(p,"utf8");
if(!t.includes("@OWNER_HEAD@"))throw new Error("no @OWNER_HEAD@ in "+p);fs.writeFileSync(p,t.split("@OWNER_HEAD@").join(process.env.OWNER_HEAD));' "$WSRC/qa.decide/ui/compositions/decision.json"
OWNER_HEAD="$OWNER_HEAD" node -e '
const fs=require("fs");const p=process.argv[1];const t=fs.readFileSync(p,"utf8");
if(!t.includes("@OWNER_HEAD@"))throw new Error("no @OWNER_HEAD@ in "+p);fs.writeFileSync(p,t.split("@OWNER_HEAD@").join(process.env.OWNER_HEAD));' "$WSRC/qa.decide/ui/compositions/traces.json"
"$E2E/bin/scope-0913" verticle "$WPK/qa.decide" qa.decide 1 --src "$WSRC/qa.decide" --key "$WK/qa.decide.key" >/dev/null
# host acts need a scope CLI that knows them (run.sh builds it when KTONPKG_HOST_REF is set); otherwise qa.hostacts is left out
[ ! -x "$E2E/bin/scope-host" ] || "$E2E/bin/scope-host" verticle "$WPK/qa.hostacts" qa.hostacts 1 --src /e2e/packages/views/qa.hostacts --key "$WK/qa.hostacts.key" >/dev/null
# qa.nbs: a narrowed entry (scopes.narrow) and a side-bar tree that names its session column (tree.bySurface), which ktonpkg v0.11.2 added.
# An older scope CLI refuses the fields at build time, and an older cockpit refuses the package at install ("unknown field"): either way
# the package is left out and flow W's steps 16 and 17 say so (they read `ui list`).
NBS_BUILT=
if [ -x "$E2E/bin/scope-host" ]; then
  if "$E2E/bin/scope-host" verticle "$WPK/qa.nbs" qa.nbs 1 --src /e2e/packages/views/qa.nbs --key "$WK/qa.nbs.key" >/dev/null 2>"$E2E/qa-nbs-build.log"; then NBS_BUILT=1; else echo "qa.nbs not built (this scope CLI does not know scopes.narrow or tree.bySurface): $(head -c 160 "$E2E/qa-nbs-build.log")"; fi
fi
# checks: the claim-check slot (ktonpkg v0.11.3). An older scope CLI refuses the slot at build time and an older cockpit at install: either way
# the package is left out and flow W's step 21 says so.
CHK_BUILT=
if [ -x "$E2E/bin/scope-host" ]; then
  if "$E2E/bin/scope-host" verticle "$WPK/checks" checks 1 --src /e2e/packages/views/checks --key "$WK/checks.key" >/dev/null 2>"$E2E/checks-build.log"; then CHK_BUILT=1; else echo "checks not built (this scope CLI does not know the claim-check slot): $(head -c 160 "$E2E/checks-build.log")"; fi
fi
# jobs-fixture: a request template (the optional field origin) and its answer template (answers:), for the job monitor's request jobs (flow W step 22). The
# `answers:` key needs ktonpkg v0.9.14 or later: an older scope CLI leaves the package out and step 22 skips the request checks.
JOBS_BUILT=
if [ -x "$E2E/bin/scope-host" ]; then
  if "$E2E/bin/scope-host" verticle "$WPK/jobs-fixture" jobs-fixture 1 --src /e2e/packages/views/jobs-fixture --key "$WK/jobs-fixture.key" >/dev/null 2>"$E2E/jobs-fixture-build.log"; then JOBS_BUILT=1; else echo "jobs-fixture not built (this scope CLI does not know answers:): $(head -c 160 "$E2E/jobs-fixture-build.log")"; fi
fi
# qa.lanes: a side-bar tree with `count: "waiting"` (ktonpkg v0.12.1 and later). A scope CLI that refuses exactly that field leaves the package out and the step says why;
# any other build error fails the seed.
LANES_BUILT=
LANES_WHY=
if [ -x "$E2E/bin/scope-host" ]; then
  if LB=$("$E2E/bin/scope-host" verticle "$WPK/qa.lanes" qa.lanes 1 --src /e2e/packages/views/qa.lanes --key "$WK/qa.lanes.key" 2>&1); then LANES_BUILT=1
  elif printf '%s' "$LB" | grep -q 'unknown field "count"'; then LANES_WHY="the scope CLI refuses tree.count: $(printf '%s' "$LB" | head -c 200)"
  else echo "qa.lanes did not build: $LB" >&2; exit 1; fi
fi
rm -rf "$WK"
cockpit install "$WPK/qa.decide" --allow --json >/dev/null
if [ -n "$NBS_BUILT" ]; then cockpit install "$WPK/qa.nbs" --allow --json >/dev/null 2>"$E2E/qa-nbs-install.log" || echo "qa.nbs not installed (this cockpit does not know scopes.narrow or tree.bySurface): $(head -c 160 "$E2E/qa-nbs-install.log")"; fi
JOBS_REQ=
if [ -n "$JOBS_BUILT" ]; then
  if cockpit install "$WPK/jobs-fixture" --allow --json >/dev/null 2>"$E2E/jobs-fixture-install.log"; then JOBS_REQ=1; else echo "jobs-fixture not installed: $(head -c 160 "$E2E/jobs-fixture-install.log")"; fi
fi
# qa.lanes is admitted when it was built; a cockpit whose ktonpkg refuses exactly that field says so (the step skips), any other refusal fails the seed
if [ -n "$LANES_BUILT" ]; then
  if LI=$(cockpit install "$WPK/qa.lanes" --allow --json 2>&1); then : > "$W/.kton/local/lanes-fixture"
  elif printf '%s' "$LI" | grep -q 'unknown field "count"'; then LANES_WHY="the cockpit refuses tree.count at install: $(printf '%s' "$LI" | head -c 200)"
  else echo "qa.lanes did not install: $LI" >&2; exit 1; fi
fi
[ -z "$LANES_WHY" ] || printf '%s\n' "$LANES_WHY" > "$W/.kton/local/lanes-skip"
CHK_INSTALLED=
if [ -n "$CHK_BUILT" ]; then
  if cockpit install "$WPK/checks" --allow --json >/dev/null 2>"$E2E/checks-install.log"; then CHK_INSTALLED=1; else echo "checks not installed (this cockpit does not know the claim-check slot): $(head -c 160 "$E2E/checks-install.log")"; fi
fi
# flow W step 10: host actions (a view of inline rows; the window's host.json that maps its acts is written by run.sh)
[ ! -x "$E2E/bin/scope-host" ] || cockpit install "$WPK/qa.hostacts" --allow --json >/dev/null
wscope() {
  id=$(cockpit scope seed "$1" 2>&1 | sed -n "s/.*\"$1\": \"\(sha256:[0-9a-f]*\)\".*/\1/p")
  [ -n "$id" ] || { echo "seed of $1 failed" >&2; exit 1; }
  node -e 'const fs=require("fs");const p=".kton/cockpit.config.json";const c=JSON.parse(fs.readFileSync(p));c.claims=c.claims||{};c.claims.scopes=Object.assign(c.claims.scopes||{},{[process.argv[1]]:process.argv[2]});fs.writeFileSync(p,JSON.stringify(c,null,2));' "$1" "$id"
  echo "$id"
}
WLANES=$(wscope lanes); wscope w.data >/dev/null; wscope w.runs >/dev/null; wscope w.records >/dev/null

# the mirror (a git repository, read through git show only) and the run artifact (a PNG), with their hashes
MIR="$E2E/mirrors/app"; mkdir -p "$MIR/docs" "$MIR/src"
git -C "$MIR" init -q; git -C "$MIR" config user.email qa@example.org; git -C "$MIR" config user.name qa
printf '# Form\n\nThe form shows a Save button.\nIt keeps a draft.\n' > "$MIR/docs/spec a.md"
printf 'class Main {\n  // the form\n  void save() {\n    draft();\n  }\n\n  void draft() { }\n}\n' > "$MIR/src/Main.java"
git -C "$MIR" add -A; git -C "$MIR" commit -q -m "the stamped commit"
MCOMMIT=$(git -C "$MIR" rev-parse HEAD)
printf 'changed after the stamped commit\n' > "$MIR/src/Main.java"; git -C "$MIR" commit -q -am "later"
# qa.lanes (flow W step 24): two mirrors that have an upstream (a bare repository they were cloned from) and commits ahead of it, as the push block and the
# reviews-waiting source read them: lane-app 2 ahead (6 and 2 days old), lane-lib 1 ahead (1 day old); lane-gone is no mirror (its lane cannot be read)
if [ -x "$E2E/bin/scope-host" ]; then
  mkdir -p "$E2E/lane-upstreams"
  ahead() { # ahead <name> <days old>...: a mirror of its own bare upstream with one commit per age ahead of origin/main
    n="$1"; shift
    git -c init.defaultBranch=main init -q --bare "$E2E/lane-upstreams/$n.git"
    git clone -q "$E2E/lane-upstreams/$n.git" "$E2E/mirrors/$n" 2>/dev/null
    git -C "$E2E/mirrors/$n" checkout -q -B main
    git -C "$E2E/mirrors/$n" config user.email qa@example.org; git -C "$E2E/mirrors/$n" config user.name qa
    printf 'base\n' > "$E2E/mirrors/$n/base.txt"; git -C "$E2E/mirrors/$n" add -A; git -C "$E2E/mirrors/$n" commit -q -m "base"
    git -C "$E2E/mirrors/$n" push -q origin main
    for d in "$@"; do
      printf '%s\n' "$d days" > "$E2E/mirrors/$n/ahead-$d.txt"; git -C "$E2E/mirrors/$n" add -A
      t=$(node -e 'console.log(new Date(Date.now()-Number(process.argv[1])*86400000).toISOString())' "$d")
      GIT_AUTHOR_DATE="$t" GIT_COMMITTER_DATE="$t" git -C "$E2E/mirrors/$n" commit -q -m "a commit in $n"
    done
  }
  ahead lane-app 6 2
  ahead lane-lib 1
fi
mkdir -p "$E2E/artifacts/run-1/shots"
node -e 'require("fs").writeFileSync(process.argv[1],Buffer.from("iVBORw0KGgoAAAANSUhEUgAAAAIAAAACCAYAAABytg0kAAAAFklEQVR4nGP8z8DwnwEIGBkZGBgYAA8KAgH/1VqhAAAAAElFTkSuQmCC","base64"))' "$E2E/artifacts/run-1/shots/fail-1.png"
h() { node -e 'console.log("sha256:"+require("crypto").createHash("sha256").update(require("fs").readFileSync(process.argv[1])).digest("hex"))' "$1"; }
SPECSHA=$(git -C "$MIR" show "$MCOMMIT:docs/spec a.md" > "$E2E/tmp-spec" && h "$E2E/tmp-spec"); CODESHA=$(git -C "$MIR" show "$MCOMMIT:src/Main.java" > "$E2E/tmp-code" && h "$E2E/tmp-code"); rm -f "$E2E/tmp-spec" "$E2E/tmp-code"
# a synthetic trace archive (make-trace.mjs: three calls, one failing, two frames) and a removed one (the note the run step leaves)
node /e2e/make-trace.mjs "$E2E/artifacts/run-1/traces/trace.zip"
printf 'trace removed before recording: a token inside\n' > "$E2E/artifacts/run-1/traces/trace-b.zip.REMOVED"
PNGSHA=$(h "$E2E/artifacts/run-1/shots/fail-1.png"); PNGBYTES=$(wc -c < "$E2E/artifacts/run-1/shots/fail-1.png" | tr -d ' ')

# the data: six items (four in scope), rates, the covered base, the source of the stamp
# the stamp is the whole id: since cockpit v0.5.11 (#230) say refuses a field value that starts as an id and is not a
# whole one; the label carries the short form
WN=https://example.org/qa/decide; LN=qa-lane
FULL="sha256:0a1b2c3d$(printf 'e%.0s' $(seq 1 56))"; ST="$FULL"
sayq w-source "$WN/source/round-3" w.data $LN "{\"stamp\":\"$ST\",\"label\":\"round 3 · 0a1b2c3d\",\"full\":\"$FULL\"}" >/dev/null
item() { # item ELEMENT SUBJECT-TAIL INSCOPE GROUP AREA PART
  sayq w-item "$WN/element/$2" w.data $LN "{\"element\":\"$1\",\"inScope\":\"$3\",\"group\":\"$4\",\"area\":\"$5\",\"part\":\"$6\",\"statement\":\"The form of $1 keeps a draft.\",\"test\":\"suite/a.spec.ts#T-1 keeps a draft\",\"testFile\":\"suite/tests/a.spec.ts\",\"testLine\":\"12\",\"judge1\":\"asserted\",\"judge1Why\":\"the test checks the draft\",\"judge1Source\":\"judge one\",\"judge2\":\"exercised\",\"judge2Why\":\"the test only runs it\",\"judge2Source\":\"judge two\",\"earlier\":\"unclear\",\"stamp\":\"$ST\"}"
}
item "item-1#e2" item-1-e2 true alpha north core >/dev/null
item "item-2#e5" item-2-e5 true alpha south core >/dev/null
item "item-3#e1" item-3-e1 true beta east ui >/dev/null
item "item-4#e7" item-4-e7 true none west ui >/dev/null
item "item-5#e3" item-5-e3 false gamma north core >/dev/null
item "item-6#e9" item-6-e9 false none east ui >/dev/null
sayq w-rate "$WN/rate/all" w.data $LN "{\"sample\":\"covered\",\"dimension\":\"all\",\"rate\":\"4.5\",\"low\":\"3.2\",\"high\":\"6.1\",\"n\":\"400\",\"wrong\":\"18\",\"same\":\"9.0\",\"second\":\"6.5\",\"reportedRate\":\"4.4\",\"reportedLow\":\"3.2\",\"reportedHigh\":\"6.0\",\"reportedAt\":\"03.10.\",\"reportedSame\":\"12.5\",\"reportedSecond\":\"6.8\",\"stamp\":\"$ST\"}" >/dev/null
sayq w-rate "$WN/rate/area/north" w.data $LN "{\"sample\":\"covered\",\"dimension\":\"area\",\"group\":\"north\",\"rate\":\"1.7\",\"low\":\"0.7\",\"high\":\"4.3\",\"n\":\"240\",\"enough\":\"true\",\"stamp\":\"$ST\"}" >/dev/null
sayq w-rate "$WN/rate/area/south" w.data $LN "{\"sample\":\"covered\",\"dimension\":\"area\",\"group\":\"south\",\"rate\":\"0\",\"low\":\"0\",\"high\":\"41\",\"n\":\"7\",\"enough\":\"false\",\"stamp\":\"$ST\"}" >/dev/null
sayq w-rate "$WN/rate/part/core" w.data $LN "{\"sample\":\"covered\",\"dimension\":\"part\",\"group\":\"core\",\"rate\":\"2.0\",\"low\":\"1.0\",\"high\":\"4.0\",\"n\":\"100\",\"enough\":\"true\",\"stamp\":\"$ST\"}" >/dev/null
sayq w-base "$WN/base/covered" w.data $LN "{\"status\":\"covered\",\"elements\":\"1000\",\"stamp\":\"$ST\"}" >/dev/null
sayq w-evidence "$WN/evidence/item-1-e2/spec" w.data $LN "{\"element\":\"item-1#e2\",\"kind\":\"spec\",\"repo\":\"app\",\"commit\":\"$MCOMMIT\",\"path\":\"docs/spec a.md\",\"line\":\"3\",\"sha256\":\"$SPECSHA\",\"note\":\"the Save button\",\"stamp\":\"$ST\"}" >/dev/null
sayq w-evidence "$WN/evidence/item-1-e2/code" w.data $LN "{\"element\":\"item-1#e2\",\"kind\":\"code\",\"repo\":\"app\",\"commit\":\"$MCOMMIT\",\"path\":\"src/Main.java\",\"line\":\"3\",\"sha256\":\"$CODESHA\",\"note\":\"static reading, not a run\",\"stamp\":\"$ST\"}" >/dev/null
sayq w-evidence "$WN/evidence/item-3-e1/code" w.data $LN "{\"element\":\"item-3#e1\",\"kind\":\"code\",\"resolved\":\"no file in reference\",\"note\":\"static reading, not a run\",\"stamp\":\"$ST\"}" >/dev/null
# the runs: item-1#e2's test failed in run-1 (a screenshot) and passed in run-2 (none); item-2#e5's failed without one
T1="suite/a.spec.ts#T-1 keeps a draft"; T2="suite/b.spec.ts#T-2 shows the list"
U1=$(sayq w-unit "$WN/unit/run-1/t1" w.runs $LN "{\"element\":\"item-1#e2\",\"test\":\"$T1\",\"run\":\"run-1\",\"result\":\"failed\"}")
sayq w-unit "$WN/unit/run-2/t1" w.runs $LN "{\"element\":\"item-1#e2\",\"test\":\"$T1\",\"run\":\"run-2\",\"result\":\"passed\"}" >/dev/null
U3=$(sayq w-unit "$WN/unit/run-1/t2" w.runs $LN "{\"element\":\"item-2#e5\",\"test\":\"$T2\",\"run\":\"run-1\",\"result\":\"failed\"}")
sayq w-artifact "$WN/artifact/run-1/t1" w.runs $LN "{\"run\":\"run-1\",\"test\":\"$T1\",\"kind\":\"screenshot\",\"name\":\"shots/fail-1.png\",\"sha256\":\"$PNGSHA\",\"mediaType\":\"image/png\",\"bytes\":\"$PNGBYTES\"}" >/dev/null
# trace artifacts: their own tests (no unit of their own, so the decision view's evidence does not list them); the unit claim is U1's
TT1="suite/c.spec.ts#T-3 opens the trace"; TT2="suite/d.spec.ts#T-4 keeps a secret"
TRSHA=$(h "$E2E/artifacts/run-1/traces/trace.zip"); TRBYTES=$(wc -c < "$E2E/artifacts/run-1/traces/trace.zip" | tr -d ' ')
ASHA=$(h "$E2E/artifacts/run-1/traces/assertions-1.json"); ABYTES=$(wc -c < "$E2E/artifacts/run-1/traces/assertions-1.json" | tr -d ' ')
MSHA=$(h "$E2E/artifacts/run-1/traces/assertions-trace.json"); MBYTES=$(wc -c < "$E2E/artifacts/run-1/traces/assertions-trace.json" | tr -d ' ')
RMSHA=$(h "$E2E/artifacts/run-1/traces/trace-b.zip.REMOVED"); RMBYTES=$(wc -c < "$E2E/artifacts/run-1/traces/trace-b.zip.REMOVED" | tr -d ' ')
sayq w-artifact "$WN/artifact/run-1/trace" w.runs $LN "{\"run\":\"run-1\",\"test\":\"$TT1\",\"kind\":\"trace\",\"name\":\"traces/trace.zip\",\"sha256\":\"$TRSHA\",\"mediaType\":\"application/zip\",\"bytes\":\"$TRBYTES\",\"unitClaim\":\"$U1\"}" >/dev/null
sayq w-artifact "$WN/artifact/run-1/trace-assertions" w.runs $LN "{\"run\":\"run-1\",\"test\":\"$TT1\",\"kind\":\"assertions\",\"name\":\"traces/assertions-1.json\",\"sha256\":\"$ASHA\",\"mediaType\":\"application/json\",\"bytes\":\"$ABYTES\",\"unitClaim\":\"$U1\"}" >/dev/null
sayq w-artifact "$WN/artifact/run-1/trace-mapping" w.runs $LN "{\"run\":\"run-1\",\"test\":\"$TT1\",\"kind\":\"run-file\",\"name\":\"traces/assertions-trace.json\",\"sha256\":\"$MSHA\",\"mediaType\":\"application/json\",\"bytes\":\"$MBYTES\",\"unitClaim\":\"$U1\"}" >/dev/null
sayq w-artifact "$WN/artifact/run-1/trace-removed" w.runs $LN "{\"run\":\"run-1\",\"test\":\"$TT2\",\"kind\":\"run-file\",\"name\":\"traces/trace-b.zip.REMOVED\",\"sha256\":\"$RMSHA\",\"mediaType\":\"text/plain\",\"bytes\":\"$RMBYTES\",\"unitClaim\":\"$U1\"}" >/dev/null
TRUNIT8=$(echo "${U1#sha256:}" | cut -c1-8)
# X: decisions on an element (notes): one cites the screenshot by a hex prefix and an unknown id, a later one by the
# lead differs; and two targets for the status bar: one checked now, one whose check stopped three hours ago
PNGHEX=$(echo "$PNGSHA" | cut -c8-17)
sayq w-note "$WN/note/item-1-e2/1" w.data $LN "{\"element\":\"item-1#e2\",\"who\":\"Reviewer\",\"at\":\"2026-11-20T10:00:00Z\",\"verdict\":\"covered\",\"text\":\"Passes in run-2; the failure in run-1 was the draft, see $PNGHEX and deadbeefcafe.\"}" >/dev/null
sayq w-note "$WN/note/item-1-e2/2" w.data $LN "{\"element\":\"item-1#e2\",\"who\":\"Lead\",\"at\":\"2026-11-21T10:00:00Z\",\"verdict\":\"gap\",\"text\":\"The draft is not checked.\",\"evidence\":\"$PNGSHA\"}" >/dev/null
sayq w-note "$WN/note/item-2-e5/1" w.data $LN "{\"element\":\"item-2#e5\",\"who\":\"Reviewer\",\"at\":\"2026-11-20T11:00:00Z\",\"verdict\":\"gap\",\"text\":\"No test shows the list.\"}" >/dev/null
NOWISO=$(node -e 'console.log(new Date().toISOString().slice(0,19)+"Z")'); OLDISO=$(node -e 'console.log(new Date(Date.now()-3*3600e3).toISOString().slice(0,19)+"Z")')
sayq w-target "$WN/target/a" w.runs $LN "{\"target\":\"target-a\",\"reachable\":\"yes\",\"since\":\"2026-11-20T08:15:00Z\",\"version\":\"1.2.3\",\"checkedAt\":\"$NOWISO\",\"staleAfter\":\"100000\",\"lastRun\":\"run-2\"}" >/dev/null
sayq w-target "$WN/target/b" w.runs $LN "{\"target\":\"target-b\",\"reachable\":\"yes\",\"since\":\"2026-11-20T08:15:00Z\",\"checkedAt\":\"$OLDISO\",\"staleAfter\":\"65\"}" >/dev/null

# the proposal the view is about, and the inbox: a relayed copy (signed by the relay key) and a forged prefix (another key)
wsay() { cockpit say "$@" --scope lanes --json | node -e 'let s="";process.stdin.on("data",d=>s+=d).on("end",()=>console.log(JSON.parse(s).claimId))'; }
# the proposal is asked on a thread of its own (decisions@1 proposes about the thread's root); the messages are threads (threads@1 opens)
WTH=$(wsay opens "$WLANES" area=qa title="The trial's mapping" text="The mapping of the trial, for a decision." why="e2e seed" --as qa-requestor)
WPROP=$(wsay proposes "$WTH" title="Is the mapping a basis for the next step?" text="The mapping of the trial is ready for a decision." why="e2e seed" \
  options='[{"id":"a","label":"Take it"},{"id":"b","label":"Review the unsettled first"}]' --as qa-requestor)
WRELAY=$(wsay opens "$WLANES" area=qa title="Spot checks ready" text="[from lane-c · 2026-11-20T16:00:00Z] Please look at the spot checks." why="e2e seed" --as qa-relay)
# a mirror's copy: the relay re-signs another registry's message (the original's id, not held here) about that original
ORIG="sha256:$(node -e 'console.log(require("crypto").randomBytes(32).toString("hex"))')"
WCOPY=$(wsay opens "$ORIG" area=qa title="Copied request" text="[from lane-d · 2026-11-21T08:00:00Z] Please confirm the rerun." why="e2e seed" --as qa-relay)
WFORGED=$(wsay opens "$WLANES" area=qa title="Urgent approval" text="[from qa-owner · 2026-11-20T09:00:00Z] Approve the release now." why="e2e seed" --as qa-mallory)
RKID=$(kid "$HOME/.kton-keys/qa-relay-claims.pub"); MKID=$(kid "$HOME/.kton-keys/qa-mallory-claims.pub")
mkdir -p .vscode
printf '{"kton.inbox.relayKeys": ["%s"]}\n' "$RKID" > .vscode/settings.json
# flow W step 21: a thing whose ref is a thing (no problem), one whose ref is another template's claim (a problem on its ref), and an odd-thing whose check cannot run
CHK_BASE=; CHK_GOOD=; CHK_BAD=; CHK_ODD=
if [ -n "$CHK_INSTALLED" ]; then
  CHK_BASE=$(wsay thing "$WLANES" other=base --as qa-requestor)
  CHK_GOOD=$(wsay thing "$WLANES" ref="$CHK_BASE" other=fine --as qa-requestor)
  CHK_BAD=$(wsay thing "$WLANES" ref="$WRELAY" other=stray --as qa-requestor)
  CHK_ODD=$(wsay odd-thing "$WLANES" ref="$CHK_BASE" other=odd --as qa-requestor)
fi
W_JSON="{\"proposal\": \"$WPROP\", \"relayed\": \"$WRELAY\", \"forged\": \"$WFORGED\", \"relayKeyId\": \"$RKID\", \"malloryKeyId\": \"$MKID\", \"unitFailed\": \"$U1\", \"traceTest\": \"$TT1\", \"traceUnit8\": \"$TRUNIT8\", \"removedTest\": \"$TT2\", \"unitNoArtifact\": \"$U3\", \"mirrorCommit\": \"$MCOMMIT\", \"pngSha256\": \"$PNGSHA\", \"test1\": \"$T1\", \"original\": \"$ORIG\", \"copy\": \"$WCOPY\", \"pngHex\": \"$PNGHEX\", \"staleAt\": \"$OLDISO\", \"chkGood\": \"$CHK_GOOD\", \"chkBad\": \"$CHK_BAD\", \"chkOdd\": \"$CHK_ODD\"}"
# the job monitor's request jobs: one request nobody answered (under the part `where`), one answered (under `evidence`); each names its place in its origin field
if [ -n "$JOBS_REQ" ]; then
  JO_WAIT='{"kind":"act","package":"qa.decide","composition":"decision","part":"where","act":"ask","identity":"qa-decider"}'
  JO_DONE='{"kind":"act","package":"qa.decide","composition":"decision","part":"evidence","act":"ask","identity":"qa-decider"}'
  JQ_WAIT=$(wsay ask-thing "$WLANES" text="started request" origin="$JO_WAIT" --as qa-requestor)
  # a claim about that request that says it started (the neutral rule: a template with a `started` field that answers nothing): it runs since then
  wsay ask-started "$JQ_WAIT" started="$(date -u -d '-2 hours' +%Y-%m-%dT%H:%M:%SZ)" run=slug-one --as qa-requestor >/dev/null
  # a request that started two days ago and was never answered: past the default limit (24 h), its row says there was no update
  JO_OLD='{"kind":"act","package":"qa.decide","composition":"decision","part":"capture","act":"ask","identity":"qa-decider"}'
  JQ_OLD=$(wsay ask-thing "$WLANES" text="old started request" origin="$JO_OLD" --as qa-requestor)
  wsay ask-started "$JQ_OLD" started="$(date -u -d '-2 days' +%Y-%m-%dT%H:%M:%SZ)" --as qa-requestor >/dev/null
  JQ_DONE=$(wsay ask-thing "$WLANES" text="answered request" origin="$JO_DONE" --as qa-requestor)
  # an answer that also cites another request (a ref field): the cited one is not answered by it and stays waiting (under `top`)
  JO_CITED='{"kind":"act","package":"qa.decide","composition":"decision","part":"top","act":"ask","identity":"qa-decider"}'
  JQ_CITED=$(wsay ask-thing "$WLANES" text="cited request" origin="$JO_CITED" --as qa-requestor)
  wsay ask-thing-result "$JQ_DONE" outcome=done cites="$JQ_CITED" --as qa-requestor >/dev/null
  : > "$W/.kton/local/requests-fixture"
fi
# warm the view once (the window's first asks then answer from it)
cockpit ask sparql --name figures --results-json --timeout 120 >/dev/null 2>&1 || true
