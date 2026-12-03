#!/bin/bash
# Owner-wake walkthrough: a post on a thread, addressed to a person, wakes that person's session through the
# listener's action port (ADR-026 A1) and the session module's session.wake. The listener's words come from
# kton-cockpit's neutral listen@1 (examples/13-listen/listen@1).
#
#   walkthrough.sh <cockpit with sessionmod> <threads@1 dir> <listen@1 dir> <work dir>
#
# One checkout (Christof's). The session "christof" is configured but not running, so the wake keeps the look
# for its next start (a stopped session is never started by a rule): the pending file is what is checked.
# Nothing starts a program. Needs docker for the index.
set -euo pipefail
B=$1 THREADS=$2 LISTEN=$3 W=$4
IMG='oci://ghcr.io/oxigraph/oxigraph@sha256:7532c1f9aa5f28c0dc6a4243198f7f6144017fab7429bf6c164a89fec9411767'
mkdir -p "$W"
W=$(cd "$W" && pwd)
export COCKPIT_INDEX_DIR=$W/index KTON_KEYS=$W/keys KTON_SESSION_HOME=$W/session-home
R=$W/christof
mkdir -p "$R" "$KTON_KEYS" "$KTON_SESSION_HOME"
cd "$R"
git init -q -b main
"$B" init >/dev/null 2>&1 || true
cfg() { python3 - "$@" <<'EOF'
import json, sys
p = '.kton/cockpit.config.json'
c = json.load(open(p))
exec(sys.argv[1], {'c': c})
json.dump(c, open(p, 'w'), indent=2)
EOF
}
cfg "c['repo']={'mode':'local','root':'$R'}; c.setdefault('index',{})['kind']='oxigraph'; c.setdefault('query',{})['image']='$IMG'"
"$B" keygen christof-claims >/dev/null
"$B" install "$THREADS" --allow >/dev/null
"$B" install "$LISTEN" --allow >/dev/null
id() { grep -o 'sha256:[0-9a-f]\{64\}' | head -1; }
persona=$("$B" scope seed persona-christof 2>&1 | id)
rules=$("$B" scope seed rules 2>&1 | id)
cfg "c['claims'].setdefault('scopes',{}).update({'persona-christof':'$persona','rules':'$rules'}); c['claims']['allowedModules']=['session']; c['listen']={'rules':['rules']}"

# the session the rule wakes, with the look line (no lane text in the module)
mkdir -p "$W/christof-session"
cat > "$KTON_SESSION_HOME/config.json" <<EOF
{"tmux": "kton-session-walkthrough", "look": "new messages for you on your threads; read query addressed, then thread",
 "sessions": {"christof": {"dir": "$W/christof-session", "id": "00000000-0000-4000-8000-000000000001"}}}
EOF

# the rule, about the session it wakes (SPEC 12.7: a rule is about what it runs; a replacement shares it)
"$B" say listen-rule urn:kton:session:christof on=posts on-field=to=christof-claims action=session.wake hole=christof value=id --scope rules >/dev/null
echo "--- rules"; "$B" listen rules

# a thread and two posts: one to Christof, one to someone else
root=$("$B" say opens "$persona" "title=E1 walkthrough" area=tester window=P1D --scope persona-christof 2>&1 | id)
"$B" say takes "$root" as=tester --scope persona-christof >/dev/null
"$B" say posts "$root" "text=please look at the locator" to=christof-claims --scope persona-christof >/dev/null
"$B" say posts "$root" "text=not for christof" to=gregor-claims --scope persona-christof >/dev/null
"$B" say posts "$root" "text=a second one for christof" to=christof-claims --scope persona-christof >/dev/null

echo "--- one pass"; "$B" listen run --once | tee "$W/pass.json"
echo "--- kept for the session"; cat "$KTON_SESSION_HOME/state/christof.pending"
python3 - "$W/pass.json" "$KTON_SESSION_HOME/state/christof.pending" <<'EOF'
import json, sys
p = json.loads(open(sys.argv[1]).read().strip().splitlines()[-1])
ran = p.get('ran') or []
kept = [json.loads(l) for l in open(sys.argv[2]) if l.strip()]
ok = (len(ran) == 2 and all(r.get('action') == 'session.wake' and r.get('state') == 'queued' for r in ran)
      and len({r.get('joined') for r in ran}) == 1 and len(kept) == 1 and kept[0]['id'] == ran[0]['joined'])
print('OK: two posts to christof, one look kept, both calls joined it' if ok else 'FAILED')
sys.exit(0 if ok else 1)
EOF
