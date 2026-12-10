// Which rows a rows block counts (its answer line `{n}`, its group counts and tiles): a row with a value in the block's `muted` column or in its `notCounted` column is
// not counted (media/workbench/viewers/rows/rows.js: `counted`). The side-bar tree of a reviews-waiting source counts with this same rule, over the options of the use it is
// built from, so its numbers and the view's answer line cannot drift apart. rows.js runs in the page and cannot load this file, so the rule is mirrored here and pinned
// by a test that runs both (test/d19-lane-counts.test.ts).

/** The two options of a rows block that decide what is counted (column names). */
export interface CountOptions {
  readonly muted?: string;
  readonly notCounted?: string;
}

/** The counting options of a block's options object; anything that is not a column name (a string) is left out. */
export function countOptionsOf(options: unknown): CountOptions {
  const o = options && typeof options === "object" ? (options as Record<string, unknown>) : {};
  return {
    ...(typeof o["muted"] === "string" && o["muted"] ? { muted: o["muted"] } : {}),
    ...(typeof o["notCounted"] === "string" && o["notCounted"] ? { notCounted: o["notCounted"] } : {}),
  };
}

/** Whether the rows block counts this row: not muted and not notCounted (a value in the column is what mutes it, as in rows.js). */
export function isCounted(row: Readonly<Record<string, string>>, o: CountOptions): boolean {
  return !(o.muted && (row[o.muted] ?? "") !== "") && !(o.notCounted && (row[o.notCounted] ?? "") !== "");
}
