#!/bin/sh
# probe.sh <libktontrace.so>: the doctor's L1 probe, by hand. A cat of a file under the shim must be recorded
# with the file's sha256. On a failure it says what it saw (the trace, the loader's view of the shim), so a
# release job that stops here shows why instead of only exiting 1.
set -u
so=${1:?usage: probe.sh <libktontrace.so>}
case "$so" in /*) ;; *) so=$PWD/$so ;; esac
t=$(mktemp -d)
printf 'kton doctor probe\n' > "$t/probe.txt"
sum=$(sha256sum "$t/probe.txt" | cut -d' ' -f1)
rc=0
(cd "$t" && LD_PRELOAD="$so" KTON_TRACE_LOG="$t/trace.tsv" KTON_TRACE_HASH="$t" cat probe.txt > /dev/null) || rc=$?
if [ "$rc" -eq 0 ] && head -1 "$t/trace.tsv" 2>/dev/null | grep -q '^#ktontrace v3' &&
	grep -P "\topen\tr\t$t/probe.txt\t.*\tsha256=$sum\$" "$t/trace.tsv"; then
	echo "probe: ok"
	exit 0
fi
echo "probe: FAILED (cat exit $rc)" >&2
echo "--- cat is $(command -v cat): $(readlink -f "$(command -v cat)")" >&2
file "$(readlink -f "$(command -v cat)")" >&2 || true
echo "--- the trace ($t/trace.tsv):" >&2
cat "$t/trace.tsv" >&2 2>/dev/null || echo "(no trace file)" >&2
echo "--- ls $t:" >&2
ls -la "$t" >&2
echo "--- the loader with the shim preloaded:" >&2
(cd "$t" && LD_DEBUG=libs LD_PRELOAD="$so" cat probe.txt 2>&1 >/dev/null | grep -i -E 'ktontrace|error|cannot' | head -20) >&2 || true
echo "--- ldd $so:" >&2
ldd "$so" >&2 || true
uname -a >&2
exit 1
