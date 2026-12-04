// What a window reads at start that no view waits for (the cockpit's doctor report, its template list) is kept in
// the window's workspace state, keyed by the cockpit's version text and the registries it reads. A start uses the
// kept value at once and reads it again in the background; a changed key drops it.
import type { Transport } from "./transport/port.js";

/** Where the values are kept (VS Code's workspaceState behind the host's memo). */
export interface Store {
  get(key: string): unknown;
  set(key: string, value: unknown): void;
}

interface Kept<T> {
  readonly key: string;
  readonly value: T;
}

export class CachedRead<T> {
  constructor(private readonly store: Store, private readonly slot: string) {}

  private kept(): Kept<T> | undefined {
    const v = this.store.get(this.slot) as Partial<Kept<T>> | undefined;
    return v && typeof v === "object" && typeof v.key === "string" && v.value !== undefined ? (v as Kept<T>) : undefined;
  }

  /** Drop the kept value (a start whose fresh read failed must not go on with another start's). */
  clear(): void {
    this.store.set(this.slot, undefined);
  }

  /** The kept value, whatever its key was: the key of this start is only known after a read of the cockpit. */
  get(): T | undefined {
    return this.kept()?.value;
  }

  /**
   * Read the value again for `key`. A kept value of another key is dropped first, so a read that fails leaves none of
   * the old cockpit's. `changed`: the new value differs from the one kept before (a start that used it must use this one).
   */
  async refresh(key: string, read: () => Promise<T>): Promise<{ readonly value: T; readonly changed: boolean }> {
    const before = this.kept();
    if (before && before.key !== key) this.store.set(this.slot, undefined);
    const value = await read();
    this.store.set(this.slot, { key, value });
    return { value, changed: !before || JSON.stringify(before.value) !== JSON.stringify(value) };
  }
}

/** The key of a start's cached reads: the cockpit's version text and the set of registries it reads (an older cockpit that cannot list them: none). */
export function startupKey(version: string, registries: readonly string[]): string {
  return `${version.trim()}\n${[...new Set(registries)].sort().join("\n")}`;
}

const trimRoot = (p: string): string => p.replace(/[\\/]+$/, "");

/**
 * The key as the cockpit answers it now; every read runs in the transport given (the background lane). The index is
 * the machine's: only the registries this window's repository (`root`) reads count, so other repositories' queries,
 * eviction and rebuilds of the shared index do not change it.
 */
export async function readStartupKey(t: Transport, root: string): Promise<string> {
  const v = await t.version().then((o) => (o.ok ? o.value.text : ""), () => "");
  const mine = trimRoot(root);
  const r = await t.indexRegistries().then((o) => (o.ok ? o.value.registries.filter((x) => (x.readBy ?? []).some((b) => trimRoot(b) === mine)).map((x) => x.id) : []), () => []);
  return startupKey(v, r);
}

/**
 * The start's background doctor read, settled. The window was built with `usedKept` (another start's report, or none).
 * A fresh report that settles a key id differently builds the window again; a read that fails while another start's
 * report is in use drops that report and builds again without one, so 'checked by the doctor' only ever means this
 * start's doctor. A window built again meanwhile (`current` false) does nothing. A second failure without a kept report
 * builds nothing (no loop).
 */
export async function settleDoctor<R, K>(o: {
  readonly kept: CachedRead<R>;
  readonly usedKept: boolean;
  readonly key: () => Promise<string>;
  readonly read: () => Promise<R>;
  readonly keysNow: K;
  readonly keysOf: (report: R) => Promise<K>;
  readonly same: (a: K, b: K) => boolean;
  readonly current: () => boolean;
  readonly rebuild: () => void;
  readonly log: (line: string) => void;
}): Promise<void> {
  try {
    const r = await o.kept.refresh(await o.key(), o.read);
    if (!r.changed || !o.current()) return;
    if (o.same(o.keysNow, await o.keysOf(r.value))) return;
    o.log("the doctor report settles a key id differently from the kept one: the workbench is built again");
    o.rebuild();
  } catch (e) {
    o.log(`the doctor report could not be read at start: ${(e as Error).message}`);
    if (o.usedKept && o.current()) {
      o.kept.clear();
      o.rebuild();
    }
  }
}
