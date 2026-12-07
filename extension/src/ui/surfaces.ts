// Surfaces: the switch changes which areas the views show, in the same window. Surfaces are read as claims, as group nodes of the
// session module's control tree, through the cockpit; never from a file of the workgroup tool. Until that tree exists no source
// answers, the switch is hidden and the views show everything (what this window cannot see does not exist here). A surface's
// session opens from the Sessions tree, not from here. Areas come from the lanes query (lane → areas).

import type { Row } from "./queries.js";

export interface Surface {
  readonly name: string;
  /** Workstream paths of its lanes. */
  readonly lanes: readonly string[];
}

/** Where the surfaces come from: undefined (or none) means there are none to switch between. */
export interface SurfaceSource {
  surfaces(): Promise<readonly Surface[] | undefined>;
}

/** The only source there is today: it answers undefined, so the switch is hidden and the views show everything. */
export const noSurfaces: SurfaceSource = { surfaces: async () => undefined };

export const ALL = "all";

/** lane → its areas, from the lanes query (areas is a comma-separated field). */
export function areasByLane(lanes: readonly Row[]): Map<string, string[]> {
  const m = new Map<string, string[]>();
  for (const r of lanes) {
    if (!r["lane"]) continue;
    m.set(r["lane"], (r["areas"] ?? "").split(",").map((a) => a.trim()).filter(Boolean));
  }
  return m;
}

/** The areas a surface shows; undefined = everything (the "all" view). */
export function surfaceAreas(surface: Surface | undefined, byLane: ReadonlyMap<string, readonly string[]>): Set<string> | undefined {
  if (!surface) return undefined;
  return new Set(surface.lanes.flatMap((l) => byLane.get(l) ?? []));
}
