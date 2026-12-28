#!/usr/bin/env bash
# 13 - a claim runs a workflow, and the run says which claim and which rule started it.
#
# The listener (module `listen`, ADR-026, SPEC 12.7) brings no words of its own. A rule is a claim of
# the template `listen-rule`, and the link from a run back to its rule and claim is one of
# `listen-ran`; both come from an installed, allowed package, under whatever predicates that package
# gives them. kton-cockpit ships one such package in packages/: listen@1 (`packages/listen@1/`, built
# from `packages/listen/templates/`), with predicates under https://kton.dev/v/listen/. Any package may bring
# its own instead; the listener reads the two templates by name.
#
# Here: install and allow listen@1 and a one-step workflow `greet`, say a rule "when something is
# described, run greet with the description in its hole", describe a file, and let one pass of the
# listener run it. The step runs in a pinned image, so this needs docker; no index: the feed is the
# registry.
cd "$(dirname "$0")"
source ../lib/common.sh
docker version >/dev/null 2>&1 || { echo "13 needs a running container engine — skipping is not an option here, so this is a failure" >&2; exit 1; }
# The image the step runs in, by digest: the same one cockpit/listenmod's docker test runs greet in.
IMAGE="alpine@sha256:d9e853e87e55526f6b2917df91a2115c36dd7c696a35be12163d44e6e2a4b6bc"
LISTEN="$REPO/packages/listen"   # listen@1's sources; its sealed build is "$LISTEN@1"
WORK="$PWD/.work"; participant "$WORK/repo"; cd "$WORK/repo"
# J <expr> - a field of the JSON on stdin (d); JL the same for the last line of JSON lines (a listen pass).
J()  { python3 -c "import json,sys; d=json.load(sys.stdin); print($1)"; }
JL() { python3 -c "import json,sys; d=json.loads(sys.stdin.read().strip().splitlines()[-1]); print($1)"; }

# ktonpkg's `scope` command builds and inspects packages; it comes from the module go.mod requires, like
# the kernel. Only greet is built here; listen@1 is shipped built.
(cd "$REPO" && go build -o "$WORK/repo/bin/scope" github.com/gitmick/ktonpkg/cmd/scope)
# A DEMO package key for greet (see examples/README.md): its seed is written down. listen@1 is signed
# with a key the kton-cockpit maintainers keep, so nobody else can add a revision to that package.
demoseed package/greet > "$EXKEYS/greet.pkey"
rm -rf "$WORK/pkg"; mkdir -p "$WORK/pkg"

echo ""
echo "== listen@1: the listener's two words, a package like any other =="
INSPECT=$(bin/scope inspect "$LISTEN@1")
echo "$INSPECT"
# Four revisions, each sealed: 1, 2 (listen-ran's result and result-note, ADR-026 A2), 3 (listen-rule's
# on-about-signer) and 4 (its on-about-field and not-signer).
require "the package listen, its four revisions sealed, with no structural finding" \
  test "$(J 'd["name"] + " " + str(len(d["seals"])) + " " + str(d["problems"])' <<<"$INSPECT")" = "listen 4 None"
# A template in a package is a blob named by its hash: the latest revision brings exactly the sources.
LATEST=$(J '"\n".join(c for c in d["revisions"][-1]["claims"] if "role:template" in c)' <<<"$INSPECT")
for t in "$LISTEN"/templates/*.json; do
  h=$(sha256sum "$t" | cut -d" " -f1)
  require "listen@1 brings $(basename "$t") as written in packages/listen/templates/" test -f "$LISTEN@1/blobs/${h:0:2}/$h"
  require "in its latest revision" grep -q "isPartOf sha256:${h:0:12}" <<<"$LATEST"
done
require "and nothing else: two templates in it" test "$(wc -l <<<"$LATEST")" = "2"

echo ""
echo "== greet@1: a one-step workflow with one hole =="
mkdir -p "$WORK/greet-src/steps" "$WORK/greet-src/testdata"
cat > "$WORK/greet-src/ray.json" <<'EOF'
{"name": "greet",
 "steps": [{"id": "greet", "protocol": {"image": "oci://IMAGE", "command": {"args": "sh\n<command-file>"}},
            "inputs": [{"slot": "greet.sh", "path": "steps/greet.sh", "variable": "command-file"},
                       {"slot": "name.txt", "from": "hole:name"}],
            "outputs": ["greeting.txt", "result.json"]}],
 "holes": [{"name": "name", "step": "greet", "slot": "name.txt", "type": "file", "required": true,
            "default": "testdata/name.txt"}]}
EOF
sed -i "s|IMAGE|$IMAGE|" "$WORK/greet-src/ray.json"
printf 'printf "hello %%s\\n" "$(cat name.txt)" > greeting.txt\n' > "$WORK/greet-src/steps/greet.sh"
printf 'printf "{\\"greeting\\": \\"hello %%s\\"}" "$(cat name.txt)" > result.json\n' >> "$WORK/greet-src/steps/greet.sh"
printf 'test\n' > "$WORK/greet-src/testdata/name.txt"
# greet declares a result (ADR-026 A2): after a run that succeeded, the listener says a claim of the template
# greeted, which greet brings, about the claim that started the run, with the fields of its step's result.json.
mkdir -p "$WORK/greet-src/templates" "$WORK/greet-src/content"
echo '{"name": "greeted", "target": "either", "predicate": "https://kton.dev/v/example/greeted",
 "fields": {"greeting": {"type": "string", "required": true}}}' > "$WORK/greet-src/templates/greeted.json"
echo '{"template": "greeted", "output": "result.json"}' > "$WORK/greet-src/content/listen-result.json"
bin/scope verticle "$WORK/pkg/greet" greet 1 --src "$WORK/greet-src" --key "$EXKEYS/greet.pkey" >/dev/null

echo ""
echo "== install and allow both: the operator's decision, made explicitly =="
cockpit install "$LISTEN@1" --allow
cockpit install "$WORK/pkg/greet" --allow

echo ""
echo "== where rules are read from: a scope listen.rules names =="
RULES=$(cockpit scope seed rules | grep -o 'sha256:[0-9a-f]\{64\}' | head -1)
cockpit config claims.scopes "{\"rules\":\"$RULES\"}" >/dev/null
cockpit config claims.allowedTemplates '["reproduces","working-on","describes"]' >/dev/null
cockpit config listen.rules '["rules"]' >/dev/null
cockpit config execution "{\"image\":\"oci://$IMAGE\"}" >/dev/null   # where every step runs

echo ""
echo "== a rule: when something is described, greet the file the description names =="
RULE=$(cockpit say listen-rule urn:example:workflow:greet on=describes workflow=greet hole=name value=field:value --scope rules)
echo "$RULE"
RULE_ID=$(grep -o 'sha256:[0-9a-f]\{64\}' <<<"$RULE" | head -1)
RULES_OUT=$(cockpit listen rules)
echo "$RULES_OUT"
require "one rule in force, running greet" grep -q "1 rule(s) in force" <<<"$RULES_OUT"
RJ=$(cockpit listen rules --json)
require "read under listen@1's predicate" \
  test "$(J 'd["predicate"]' <<<"$RJ")" = "https://kton.dev/v/listen/listen-rule"

echo ""
echo "== a claim that matches it =="
PUB=$(cockpit publish '{"cmd":"echo Ada > data/ada.txt","inputs":[],"outputs":["data/ada.txt"]}')
FOTON=$(J 'd["fotonId"]' <<<"$PUB")
SAY=$(cockpit say "{\"subject\":\"$FOTON\",\"template\":\"describes\",\"fields\":{\"value\":\"data/ada.txt\"}}")
CLAIM=$(J 'd["claimId"]' <<<"$SAY")
echo "  describes $CLAIM"

echo ""
echo "== one pass of the listener =="
PASS=$(cockpit listen run --once)
echo "$PASS"
require "one run, succeeded" test "$(JL '[r["state"] for r in d.get("ran") or []]' <<<"$PASS")" = "['succeeded']"
require "started by that claim and that rule" \
  test "$(JL 'd["ran"][0]["claim"] + " " + d["ran"][0]["rule"]' <<<"$PASS")" = "$CLAIM $RULE_ID"
DIR=$(JL 'd["ran"][0]["dir"]' <<<"$PASS")
LINK=$(JL 'd["ran"][0]["linked"]' <<<"$PASS")
require "the description filled the hole: greeting.txt says hello Ada" \
  test "$(cat "$DIR/greet/greeting.txt")" = "hello Ada"
RESULT=$(JL 'd["ran"][0].get("result", "")' <<<"$PASS")
require "the run said greet's declared result" test -n "$RESULT"

echo ""
echo "== the link: listen-ran, about the run's step =="
RUNS=$(cockpit workflow runs --json)
STEP=$(J 'd["runs"][0]["steps"][0]' <<<"$RUNS")
ABOUT=$(cockpit ask "{\"query\":\"about\",\"ref\":\"$STEP\"}")
python3 -c '
import json, sys
for c in json.load(sys.stdin).get("claims") or []:
    if c["id"] == sys.argv[1]:
        print("  " + c["id"] + " about the step " + c["subject"] + "\n  predicate " + c["predicate"])
        print("  " + json.dumps(c["object"]))' "$LINK" <<<"$ABOUT"
require "listen-ran names the rule, the claim, the workflow, the state and the result, under listen@1's predicate" \
  python3 -c '
import json, sys
link, rule, claim = sys.argv[1:4]
for c in json.load(sys.stdin).get("claims") or []:
    o = c.get("object") or {}
    if c["id"] == link and c.get("predicate") == "https://kton.dev/v/listen/listen-ran" \
       and o.get("rule") == rule and o.get("claim") == claim and o.get("workflow") == "greet" and o.get("state") == "succeeded" \
       and o.get("result") == sys.argv[4]:
        sys.exit(0)
sys.exit(1)' "$LINK" "$RULE_ID" "$CLAIM" "$RESULT" <<<"$ABOUT"

echo ""
echo "== the result: greeted, about the claim that started the run =="
ABOUT_CLAIM=$(cockpit ask "{\"query\":\"about\",\"ref\":\"$CLAIM\"}")
require "greeted says hello Ada, about the describes claim" \
  python3 -c '
import json, sys
for c in json.load(sys.stdin).get("claims") or []:
    if c["id"] == sys.argv[1] and c.get("predicate") == "https://kton.dev/v/example/greeted" \
       and (c.get("object") or {}).get("greeting") == "hello Ada":
        print("  " + c["id"] + " " + json.dumps(c["object"])); sys.exit(0)
sys.exit(1)' "$RESULT" <<<"$ABOUT_CLAIM"

echo ""
echo "== negative controls =="
AGAIN=$(cockpit listen run --once)
require "from the beginning again, the claim runs nothing twice" \
  test "$(JL 'str(len(d.get("ran") or [])) + "/" + str(d.get("ranBefore", 0))' <<<"$AGAIN")" = "0/1"
cockpit config claims.allowedPackages '["greet"]' >/dev/null
NOWORDS=$(cockpit listen rules)
echo "$NOWORDS"
require "without listen@1 allowed, there are no rules, and listen rules says why" \
  grep -q "0 rule(s) in force" <<<"$NOWORDS"
