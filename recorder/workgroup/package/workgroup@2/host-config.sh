#!/bin/bash
# host-config.sh <session home> <cockpit-session> [--kw <kw>] [--status <status script>]: prints the window config
# (.kton/local/host.json) that maps workgroup@2's host sources and acts to command lines (ui-shell FORMATS-host.md
# section 4). <session home> is the session module instance the window shows (its KTON_SESSION_HOME).
# Host acts run where the window runs, so every path must exist there. Without --kw the kw lanes source and the
# kw-* acts are left unmapped (the window then offers neither: persona windows; kw lanes belong in a host window).
# Without --status the status source is left unmapped. argv only, never a shell string; ${hole} is filled inside
# one argv element. Not committed in the window and not signed: a window offers only the ids this file maps.
set -euo pipefail
usage() { echo "usage: host-config.sh <session home> <cockpit-session> [--kw <kw>] [--status <status script>]" >&2; exit 2; }
[ $# -ge 2 ] || usage
SH=$1 CS=$2 KW= ST=
shift 2
while [ $# -gt 0 ]; do
  case $1 in
    --kw) [ $# -ge 2 ] || usage; KW=$2; shift 2 ;;
    --status) [ $# -ge 2 ] || usage; ST=$2; shift 2 ;;
    *) usage ;;
  esac
done
python3 - "$SH" "$CS" "$KW" "$ST" <<'PY'
import json, sys
sh, cs, kw, st = sys.argv[1:]
env = {"KTON_SESSION_HOME": sh}
def s(*a): return {"argv": [cs, "session", *a], "env": env}
sources = {"workgroup/sessions": s("list", "--json")}
actions = {"workgroup/start": s("start", "${name}"), "workgroup/stop": s("stop", "${name}"),
           "workgroup/attach": s("attach", "${name}")}
if kw:
    sources["workgroup/lanes"] = {"argv": [kw, "list", "--json"]}
    actions.update({"workgroup/kw-start":  {"argv": [kw, "start", "${surface}", "${lane}"]},
                    "workgroup/kw-stop":   {"argv": [kw, "stop", "${lane}"]},
                    "workgroup/kw-attach": {"argv": [kw, "attach", "${surface}", "${lane}"]}})
if st:
    sources["workgroup/status"] = {"argv": ["sh", st]}
print(json.dumps({"sources": sources, "actions": actions}, indent=2))
PY
