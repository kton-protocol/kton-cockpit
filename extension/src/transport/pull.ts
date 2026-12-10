// What `cockpit federation pull [name]` prints (cockpit/cli/federation.go, cockpit/pull.go): on stdout one line per source that was pulled, `<name>  up to date` or
// `<name>  now at <sha> (was <sha>)` (a note may follow); on stderr, for each source that failed, `cockpit: source <name>: <reason>` (the next ones without the
// `cockpit: ` prefix, errors.Join), a reason that may run over several lines (git's own words). The exit code is non-zero when any source failed, though the
// others were pulled: so the lines are read, not the code alone.

export interface PullResult {
  /** sources whose copy moved ("now at") */
  readonly changed: readonly string[];
  /** every source that was pulled (moved or not) */
  readonly ok: readonly string[];
  /** sources that failed, each with its reason (every line of it, joined with a newline) */
  readonly failed: ReadonlyArray<{ readonly source: string; readonly reason: string }>;
  /** the printed lines, as they came */
  readonly lines: readonly string[];
}

/** The first clause of a reason: its first line up to a semicolon, cut at 140 characters (the full reason goes to the output channel). */
export function firstClause(reason: string): string {
  const first = (reason.split("\n")[0] ?? "").split(";")[0]?.trim() ?? "";
  return first.length > 140 ? `${first.slice(0, 139)}…` : first;
}

/** The result of one `federation pull`, from its two streams. */
export function parsePull(stdout: string, stderr: string): PullResult {
  const lines = stdout.split("\n").map((l) => l.trimEnd()).filter(Boolean);
  const ok: string[] = [];
  const changed: string[] = [];
  for (const l of lines) {
    const name = /^(\S+)/.exec(l)?.[1];
    if (!name) continue;
    ok.push(name);
    if (/ now at /.test(l)) changed.push(name);
  }
  const failed: Array<{ source: string; reason: string }> = [];
  for (const raw of stderr.split("\n")) {
    const line = raw.replace(/^cockpit:\s*/, "").trimEnd();
    const m = /^source (\S+): (.*)$/.exec(line);
    if (m) failed.push({ source: m[1] as string, reason: m[2] as string });
    else if (line.trim() && failed.length) {
      const last = failed[failed.length - 1] as { source: string; reason: string };
      failed[failed.length - 1] = { source: last.source, reason: `${last.reason}\n${line.trim()}` };
    }
  }
  return { changed, ok, failed, lines };
}

/**
 * `federation pull --json` (kton-cockpit #590): one JSON array, one entry per source tried, `{source, kind, from?, to?, moved, error?}` with `error` a refusal
 * `{code: "source.pull-failed", clause, reason}`. Undefined when the text is no such array (a refusal, or an older cockpit's text).
 */
export function parsePullJson(stdout: string): PullResult | undefined {
  let v: unknown;
  try {
    v = JSON.parse(stdout);
  } catch {
    return undefined;
  }
  if (!Array.isArray(v)) return undefined;
  const ok: string[] = [];
  const changed: string[] = [];
  const failed: Array<{ source: string; reason: string }> = [];
  for (const e of v) {
    const o = e && typeof e === "object" ? (e as Record<string, unknown>) : undefined;
    const source = typeof o?.["source"] === "string" ? (o["source"] as string) : "";
    if (!o || !source) continue;
    const err = o["error"] && typeof o["error"] === "object" ? (o["error"] as Record<string, unknown>) : undefined;
    if (err) {
      const reason = typeof err["reason"] === "string" && err["reason"] ? (err["reason"] as string) : typeof err["clause"] === "string" ? (err["clause"] as string) : "the pull failed";
      failed.push({ source, reason });
      continue;
    }
    ok.push(source);
    if (o["moved"] === true) changed.push(source);
  }
  return { changed, ok, failed, lines: [] };
}
