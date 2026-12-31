// A session's chat in a second window: the agent extension's chat finds a conversation only in a window whose first folder is
// the conversation's folder, so Open (with a chat open command set) opens the lane's folder in a new window and leaves a
// hand-off file in the extension's global storage (shared by every window of the user). A browser lets a page open a new tab
// only right after the click, so the window opens first when the folder is known, and the hand-off follows once the session is
// taken and opened (or says it was refused). The new window waits for it at its start, deletes it as it reads it, and opens
// the chat on the conversation id; it never takes or hands back the session. The window that opened it owns the session: it
// watches the chat's process and hands the session back to tmux when that process is gone.

import { createHash } from "node:crypto";
import { mkdirSync, readFileSync, renameSync, rmSync, writeFileSync } from "node:fs";
import { join, resolve } from "node:path";
import { linuxProcs, ownChats, processOf, realTicks, resumes, watchChat, type ProcList, type Ticks } from "./chat-tab.js";
import type { OpenedTab } from "./open-tabs.js";
import { windowWaits } from "./window-marks.js";

/** How long a hand-off file is good for, and how long a new window waits for one. */
export const HANDOFF_FRESH_MS = 120_000;
export const HANDOFF_POLL_MS = 1000;

/** What the opening window leaves for the new one: the conversation to open, or why the session was not opened. */
export type Handoff =
  | { readonly v: 1; readonly session: string; readonly dir: string; readonly at: number; readonly id: string; /** an old window of it, which did not answer, may still be open */ readonly old?: true; /** the VS Code of the person it was written in (one per computer) */ readonly by?: string }
  | { readonly v: 1; readonly session: string; readonly dir: string; readonly at: number; readonly refused: true; readonly why: string };

/** The hand-off folder's files (injectable for tests). `write` is atomic. */
export interface HandoffFiles {
  write(name: string, text: string): void;
  read(name: string): string | undefined;
  remove(name: string): void;
}

/** The hand-off files in a folder on disk (the global storage's `chat-handoff`): written to a temporary file, then renamed. */
export function handoffFiles(root: string): HandoffFiles {
  return {
    write: (name, text) => {
      mkdirSync(root, { recursive: true });
      const tmp = join(root, `.${name}.${process.pid}.tmp`);
      writeFileSync(tmp, text);
      renameSync(tmp, join(root, name));
    },
    read: (name) => {
      try {
        return readFileSync(join(root, name), "utf8");
      } catch {
        return undefined;
      }
    },
    remove: (name) => rmSync(join(root, name), { force: true }),
  };
}

/** A folder's hand-off file name: the first 16 hex of the sha256 of its path. */
export function handoffName(dir: string): string {
  return `${createHash("sha256").update(resolve(dir)).digest("hex").slice(0, 16)}.json`;
}

/** A folder's released marker: the session the opening window handed back (or released) and when; beside its hand-off. */
export function releasedName(dir: string): string {
  return handoffName(dir).replace(/\.json$/, ".released.json");
}

/** The opening window handed the session back: a chat window that has not opened the chat yet must not open it now. */
export function writeReleased(files: HandoffFiles, h: { session: string; dir: string }, now: number): string {
  const name = releasedName(h.dir);
  files.write(name, JSON.stringify({ v: 1, session: h.session, dir: h.dir, at: now }));
  return name;
}

/** Whether the session was handed back at or after `at` (the hand-off's time), by the folder's released marker. */
export function releasedSince(files: HandoffFiles, dir: string, session: string, at: number): boolean {
  const text = files.read(releasedName(dir));
  if (text === undefined) return false;
  try {
    const m = JSON.parse(text) as Record<string, unknown>;
    return m?.["v"] === 1 && m["session"] === session && typeof m["at"] === "number" && m["at"] >= at;
  } catch {
    return false;
  }
}

/**
 * A folder's opening marker: the opening window writes it right before it opens the new window, which takes it at its start.
 * The hand-off itself follows only after the take (seconds later); the marker tells the new window from its first moment that
 * it was opened for a session's conversation, so no workbench starts there meanwhile. A window opened by hand on the folder
 * finds none.
 */
export function openingName(dir: string): string {
  return handoffName(dir).replace(/\.json$/, ".opening.json");
}

/**
 * The opening window's settings the new window needs and may not have (user settings a person's VS Code keeps for its own folder
 * only, or a window on another profile): the cockpit it runs and the chat it opens. The new window uses each where its own is empty.
 */
export interface CarriedSettings {
  readonly cockpitPath?: string;
  readonly chat?: { readonly extension?: string; readonly openCommand?: string; readonly viewType?: string; readonly settleMs?: number };
}

export function writeOpening(files: HandoffFiles, h: { session: string; dir: string; settings?: CarriedSettings }, now: number): string {
  const name = openingName(h.dir);
  files.write(name, JSON.stringify({ v: 1, session: h.session, dir: h.dir, at: now, ...(h.settings ? { settings: h.settings } : {}) }));
  return name;
}

/** The carried settings of a marker, only the well-formed values (strings, a number from 0 on: 0 is "no wait"); none: {}. */
export function carriedOf(v: unknown): CarriedSettings {
  if (!v || typeof v !== "object" || Array.isArray(v)) return {};
  const o = v as Record<string, unknown>;
  const texts = (from: Record<string, unknown>, keys: readonly string[]): Record<string, string> =>
    Object.fromEntries(keys.flatMap((k) => (typeof from[k] === "string" && from[k] !== "" ? [[k, from[k] as string]] : [])));
  const c = o["chat"] && typeof o["chat"] === "object" && !Array.isArray(o["chat"]) ? (o["chat"] as Record<string, unknown>) : {};
  const settle = c["settleMs"];
  const chat: NonNullable<CarriedSettings["chat"]> = { ...texts(c, ["extension", "openCommand", "viewType"]), ...(typeof settle === "number" && settle >= 0 ? { settleMs: settle } : {}) };
  return { ...texts(o, ["cockpitPath"]), ...(Object.keys(chat).length ? { chat } : {}) };
}

/**
 * One settings section as a window sees it: `here`, the value set in its folder, workspace or user settings (VS Code's inspect,
 * never the package default; undefined: not set, null: set to null); `dflt`, what get() gives (the package default when nothing
 * is set).
 */
export interface SettingsReader {
  here(key: string): unknown;
  dflt(key: string): unknown;
}

/** The part of VS Code's WorkspaceConfiguration a settings reader needs. */
export interface SettingsSection {
  get(key: string): unknown;
  inspect(key: string): { readonly globalValue?: unknown; readonly workspaceValue?: unknown; readonly workspaceFolderValue?: unknown } | undefined;
}

/** A section's reader: the nearest value set (folder, then workspace, then user settings), apart from the package default. */
export function settingsReader(c: SettingsSection): SettingsReader {
  return {
    here: (key) => {
      const i = c.inspect(key);
      return [i?.workspaceFolderValue, i?.workspaceValue, i?.globalValue].find((v) => v !== undefined);
    },
    dflt: (key) => c.get(key),
  };
}

/**
 * How to tell the agent extension's chat tabs: the text set in kton.sessions.chat.viewType, else the webview types that extension
 * itself declares it restores after a restart (its activation events "onWebviewPanel:<type>"). Empty: no way to tell.
 */
export function chatViewTypes(set: string, activationEvents: unknown): string[] {
  if (set) return [set];
  const on = "onWebviewPanel:";
  return (Array.isArray(activationEvents) ? activationEvents : []).filter((x): x is string => typeof x === "string" && x.startsWith(on) && x.length > on.length).map((x) => x.slice(on.length));
}

/** The chat settings a window runs with (kton.sessions.chat.*). */
export interface ChatValues {
  readonly extension: string;
  readonly open: string;
  readonly viewType: string;
  readonly settleMs: number;
}

/**
 * The settings a window runs with: each one its own where it sets one, else the opening window's carried value, else the
 * package default. An empty text counts as not set; a settleMs of 0 or null is set (no wait). Also what it carries on into a
 * window it opens itself (set or carried values only, never a default), and the carried settings it took, named.
 */
export function resolveSettings(kton: SettingsReader, chat: SettingsReader, k: CarriedSettings): { cockpitPath: string; chat: ChatValues; carry: CarriedSettings; used: string[] } {
  const used: string[] = [];
  const text = (v: unknown): string | undefined => (typeof v === "string" && v !== "" ? v : undefined);
  const wait = (v: unknown): number | undefined => (v === null ? 0 : typeof v === "number" && v >= 0 ? v : undefined);
  const pick = (r: SettingsReader, key: string, name: string, from: string | number | undefined, set: (v: unknown) => string | number | undefined = text): { run: unknown; carry: string | number | undefined } => {
    const own = set(r.here(key));
    if (own !== undefined) return { run: own, carry: own };
    if (from !== undefined) {
      used.push(`${name} ${String(from)}`);
      return { run: from, carry: from };
    }
    return { run: r.dflt(key), carry: undefined };
  };
  const str = (v: unknown): string => (typeof v === "string" ? v : "");
  const kc = k.chat ?? {};
  const path = pick(kton, "cockpit.path", "kton.cockpit.path", k.cockpitPath);
  const ext = pick(chat, "extension", "kton.sessions.chat.extension", kc.extension);
  const open = pick(chat, "openCommand", "kton.sessions.chat.openCommand", kc.openCommand);
  const view = pick(chat, "viewType", "kton.sessions.chat.viewType", kc.viewType);
  const settle = pick(chat, "settleMs", "kton.sessions.chat.settleMs", kc.settleMs, wait);
  const carryChat = Object.fromEntries(
    ([["extension", ext.carry], ["openCommand", open.carry], ["viewType", view.carry], ["settleMs", settle.carry]] as const).filter(([, v]) => v !== undefined),
  ) as NonNullable<CarriedSettings["chat"]>;
  return {
    cockpitPath: str(path.run) || "cockpit",
    chat: { extension: str(ext.run), open: str(open.run), viewType: str(view.run), settleMs: typeof settle.run === "number" && settle.run > 0 ? settle.run : 0 },
    carry: { ...(typeof path.carry === "string" ? { cockpitPath: path.carry } : {}), ...(Object.keys(carryChat).length ? { chat: carryChat } : {}) },
    used,
  };
}

/**
 * A window's settings over its lifetime: they are read anew at each use, and the ones the opening window carried stay once the
 * window took its opening marker (none in a window opened by hand).
 */
export class WindowSettings {
  private carried: CarriedSettings = {};
  constructor(private readonly section: (name: string) => SettingsReader) {}
  /** What this window runs with now. */
  now(): ReturnType<typeof resolveSettings> {
    return resolveSettings(this.section("kton"), this.section("kton.sessions.chat"), this.carried);
  }
  /** What this window carries into the opening marker of a window it opens for a conversation: its cockpit and its chat. */
  carry(): CarriedSettings {
    return this.now().carry;
  }
  /** Take this window's opening marker (takeOpening); a fresh one's settings are this window's carried ones from here on. */
  takeOpening(files: HandoffFiles, folder: string, now: number): TakenOpening {
    const t = takeOpening(files, folder, now);
    if (t.kind === "fresh") this.carried = t.settings;
    return t;
  }
}

/** The opening marker for a window's first folder, deleted as it is read (used once): none, stale (or unreadable), or fresh with its session. */
export type TakenOpening = { kind: "none" } | { kind: "stale"; why: string } | { kind: "fresh"; session: string; settings: CarriedSettings };

export function takeOpening(files: HandoffFiles, folder: string, now: number): TakenOpening {
  const name = openingName(folder);
  const text = files.read(name);
  if (text === undefined) return { kind: "none" };
  files.remove(name);
  let m: Record<string, unknown>;
  try {
    m = JSON.parse(text) as Record<string, unknown>;
  } catch {
    return { kind: "stale", why: "not readable" };
  }
  if (m?.["v"] !== 1 || typeof m["session"] !== "string" || typeof m["dir"] !== "string" || typeof m["at"] !== "number") return { kind: "stale", why: "not readable" };
  if (resolve(m["dir"]) !== resolve(folder)) return { kind: "stale", why: `for another folder (${m["dir"]})` };
  const age = now - m["at"];
  if (age > HANDOFF_FRESH_MS || age < -HANDOFF_FRESH_MS) return { kind: "stale", why: `${Math.round(age / 1000)} s old` };
  return { kind: "fresh", session: m["session"], settings: carriedOf(m["settings"]) };
}

/** Leave the hand-off for the window on `h.dir`; its file name. A released marker of an earlier hand-off is removed first. */
export function writeHandoff(files: HandoffFiles, h: { session: string; dir: string } & ({ id: string; old?: true; by?: string } | { refused: string }), now: number): string {
  files.remove(releasedName(h.dir));
  const name = handoffName(h.dir);
  const body: Handoff = "id" in h ? { v: 1, session: h.session, id: h.id, dir: h.dir, at: now, ...(h.old ? { old: true as const } : {}), ...(h.by !== undefined ? { by: h.by } : {}) } : { v: 1, session: h.session, dir: h.dir, at: now, refused: true, why: h.refused };
  files.write(name, JSON.stringify(body));
  return name;
}

/** The hand-off for a window's first folder, deleted as it is read (used once): none, stale (or unreadable), or fresh. */
export type TakenHandoff = { kind: "none" } | { kind: "stale"; why: string } | { kind: "fresh"; h: Handoff };

export function takeHandoff(files: HandoffFiles, folder: string, now: number): TakenHandoff {
  const name = handoffName(folder);
  const text = files.read(name);
  if (text === undefined) return { kind: "none" };
  files.remove(name);
  let h: Record<string, unknown>;
  try {
    h = JSON.parse(text) as Record<string, unknown>;
  } catch {
    return { kind: "stale", why: "not readable" };
  }
  const opens = typeof h?.["id"] === "string" && h["id"] !== "";
  const refused = h?.["refused"] === true && typeof h["why"] === "string";
  if (h?.["v"] !== 1 || typeof h["session"] !== "string" || typeof h["dir"] !== "string" || typeof h["at"] !== "number" || (!opens && !refused)) return { kind: "stale", why: "not readable" };
  if (resolve(h["dir"]) !== resolve(folder)) return { kind: "stale", why: `for another folder (${h["dir"]})` };
  const age = now - h["at"];
  if (age > HANDOFF_FRESH_MS || age < -HANDOFF_FRESH_MS) return { kind: "stale", why: `${Math.round(age / 1000)} s old` };
  return { kind: "fresh", h: h as unknown as Handoff };
}

/** The opening window's part (src/sessions/open-tabs.ts): open the folder's window, leave the hand-off, watch the chat's process. */
export interface ChatWindow {
  /** Open `dir` in a new window (in a browser: a new tab) for `session`'s conversation: its opening marker is written first. */
  openWindow(dir: string, session: string): Promise<void>;
  /**
   * Watch for the chat's process on `id` (call before the hand-off: what resumes `id` now is never the chat's own). `here`: the chat
   * opens in this window, so one of this window that runs already is it: a tab VS Code restored starts its chat by itself.
   */
  watch(id: string, here?: boolean): OpenedTab;
  /** Whether a window shows `id`'s tab and waits for the person's next message, which starts its program (window-marks.ts WaitsForMessage). */
  waits?(id: string): boolean;
  /** Leave the hand-off: the conversation to open, or why the session was not opened. */
  handOff(h: { session: string; dir: string } & ({ id: string; old?: true } | { refused: string })): void;
  /** The session was handed back or released: the second window must not open its chat any more. */
  released(h: { session: string; dir: string }): void;
}

export function chatWindow(o: {
  files: HandoffFiles;
  /** this window's settings: the ones the new window may lack are written into the opening marker */
  settings: Pick<WindowSettings, "carry">;
  openFolder: (dir: string) => PromiseLike<unknown>;
  kill: (pid: number, id: string) => void;
  log: (line: string) => void;
  now: () => number;
  /** this VS Code of the person (LateHandoffs) */
  by?: () => string;
  procs?: ProcList;
  ticks?: Ticks;
}): ChatWindow {
  const procs = o.procs ?? linuxProcs;
  return {
    openWindow: async (dir, session) => {
      const name = writeOpening(o.files, { session, dir, settings: o.settings.carry() }, o.now());
      try {
        await o.openFolder(dir);
      } catch (e) {
        o.files.remove(name);
        throw e;
      }
      o.log(`session ${session}: opening marker for the second window written (chat-handoff/${name})`);
    },
    waits: (id) => windowWaits(o.files, id, o.now()),
    watch: (id, here = false) => {
      // the processes that resume this conversation already (none, after session open): never taken for the chat's own
      const own = new Set(here ? ownChats(id, procs) : []);
      const before = new Set(procs.pids().filter((p) => !own.has(p) && resumes(procs.argv(p) ?? [], id)));
      return watchChat({ id, before, tabGone: () => false, closeTab: () => false, kill: (pid) => o.kill(pid, id), waits: () => windowWaits(o.files, id, o.now()), procs, ...(o.ticks ? { ticks: o.ticks } : {}) });
    },
    handOff: (h) => {
      const name = writeHandoff(o.files, "id" in h && o.by ? { ...h, by: o.by() } : h, o.now());
      o.log(`session ${h.session}: hand-off for the second window written (chat-handoff/${name}${"refused" in h ? `, refused: ${h.refused}` : ""})`);
    },
    released: (h) => {
      const name = writeReleased(o.files, h, o.now());
      o.log(`session ${h.session}: released marker for the second window written (chat-handoff/${name})`);
    },
  };
}

/**
 * Any window, at its start: wait (every HANDOFF_POLL_MS, up to HANDOFF_FRESH_MS) for a hand-off for its first folder, and use
 * it once: open the chat on the conversation (`open`: the configured command), or say why the session was not opened. A stale
 * one is deleted and ignored. Without an open command it looks once only. Nothing else is done to the session: the window
 * that opened this one owns it. `stop`: the window closes.
 */
/** A window opened for a chat whose open was refused shows the reason this long, then closes itself (it would stay open, empty). */
export const REFUSED_CLOSE_MS = 3000;

export function awaitHandedChat(o: {
  folder: string | undefined;
  files: HandoffFiles;
  open: ((id: string, session: string, at: number) => PromiseLike<unknown>) | undefined;
  say: (text: string) => void;
  log: (line: string) => void;
  /** a fresh hand-off was found (opening or refused): this window was opened for a chat (the hand-off's session). Called before it is used. */
  onHanded?: (session: string) => void;
  /** the hand-off says that an old window of the session may still be open: said here, once the chat opened or did not (this window is in front then) */
  oldWindow?: (session: string) => void;
  /** a refused hand-off: close this window after REFUSED_CLOSE_MS (VS Code: workbench.action.closeWindow), the reason shown meanwhile */
  close?: (afterMs: number) => void;
  ticks?: Ticks;
}): { done: Promise<"none" | "opened" | "refused" | "failed">; stop(): void; waiting(): boolean } {
  const ticks = o.ticks ?? realTicks;
  const folder = o.folder;
  if (!folder) return { done: Promise.resolve("none"), stop: () => undefined, waiting: () => false };
  const started = ticks.now();
  let finish: (r: "none" | "opened" | "refused" | "failed") => void = () => undefined;
  const done = new Promise<"none" | "opened" | "refused" | "failed">((r) => (finish = r));
  let timer: { stop(): void } | undefined;
  let over = false;
  const end = (r: "none" | "opened" | "refused" | "failed"): void => {
    over = true;
    timer?.stop();
    finish(r);
  };
  const use = async (h: Handoff): Promise<void> => {
    if ("refused" in h) {
      o.log(`chat hand-off for session ${h.session}: not opened (${h.why})`);
      o.say(`This session could not be opened here: ${h.why}.`);
      if (o.close) {
        o.log(`chat hand-off for session ${h.session}: this window closes in ${REFUSED_CLOSE_MS / 1000} s (it was opened for the chat)`);
        o.close(REFUSED_CLOSE_MS);
      }
      return end("refused");
    }
    if (!o.open) {
      o.log(`chat hand-off for session ${h.session}: no chat open command is set in this window; no chat opened`);
      return end("failed");
    }
    o.log(`chat hand-off for session ${h.session}: opening its chat on ${h.id} here`);
    try {
      await o.open(h.id, h.session, h.at);
      end("opened");
    } catch (e) {
      o.log(`chat hand-off for session ${h.session}: the chat did not open: ${e instanceof Error ? e.message : String(e)}`);
      end("failed");
    }
    if (h.old === true) o.oldWindow?.(h.session);
  };
  const look = (): void => {
    if (over) return;
    const t = takeHandoff(o.files, folder, ticks.now());
    if (t.kind === "stale") o.log(`chat hand-off for ${folder}: ${t.why}, removed and ignored`);
    if (t.kind === "fresh") {
      timer?.stop();
      over = true;
      o.onHanded?.(t.h.session);
      void use(t.h);
      return;
    }
    if (!o.open || ticks.now() - started >= HANDOFF_FRESH_MS) end("none");
  };
  look();
  if (!over) timer = ticks.every(HANDOFF_POLL_MS, look);
  return { done, stop: () => (over ? undefined : end("none")), waiting: () => !over };
}

export type OpeningHandoff = Extract<Handoff, { readonly id: string }>;
/**
 * A conversation window that is open already. Asked for a new window on a folder it has open, VS Code brings that window to the front
 * instead, and nobody there waits for the hand-off any more: so it is looked for (`look`, every second) as long as the window lives. Only
 * one written in the same VS Code (`by`): the folder's window on another computer is another one, and its new window waits for its own.
 * A window over SSH that was closed runs on for hours, in the same VS Code: it is asked first whether it answers (`answers`), and leaves
 * the hand-off to the new window when it does not. Handed back later (its chat never started, or its tab was closed), that is told once (`released`).
 */
export class LateHandoffs {
  private taken: OpeningHandoff | undefined;
  private asking = false;
  private closed = 0;
  constructor(private readonly o: { folder: string; files: HandoffFiles; by(): string; /** a conversation window, not waiting for its first hand-off */ listens(): boolean; /** the window answers now, within a moment */ answers(): Promise<boolean>; now(): number; /** how many chat tabs were closed in this window so far */ closes(): number; open(h: OpeningHandoff): void; /** `tabThere`: no chat tab was closed since, so its own is still there */ released(h: OpeningHandoff, tabThere: boolean): void; log(line: string): void }) {}
  async look(): Promise<void> {
    if (this.taken && releasedSince(this.o.files, this.o.folder, this.taken.session, this.taken.at)) {
      const h = this.taken;
      this.taken = undefined;
      this.o.released(h, this.o.closes() === this.closed);
    }
    if (this.asking || !this.o.listens() || !this.ours()) return;
    this.asking = true;
    const answers = await this.o.answers().catch(() => false);
    this.asking = false;
    // another window may have taken it meanwhile
    if (!answers || !this.ours()) return;
    const t = takeHandoff(this.o.files, this.o.folder, this.o.now());
    if (t.kind === "stale") this.o.log(`chat hand-off for ${this.o.folder}: ${t.why}, removed and ignored`);
    if (t.kind !== "fresh" || !("id" in t.h)) return;
    this.o.log(`chat hand-off for session ${t.h.session}: this window has its folder open already and takes it`);
    this.taken = t.h;
    this.closed = this.o.closes();
    this.o.open(t.h);
  }
  private ours(): boolean {
    try {
      return (JSON.parse(this.o.files.read(handoffName(this.o.folder)) ?? "null") as { by?: unknown } | null)?.by === this.o.by();
    } catch {
      return false;
    }
  }
}

/** What `within` gives when the call did not answer in time. */
export const NO_ANSWER = Symbol("no answer");

/**
 * A call to the window, waited for at most `ms`. A window over SSH that was closed leaves its extension process running (VS Code
 * keeps it for a reconnection, 3 hours by default), and what that process then asks the window is never answered.
 */
export async function within<T>(call: PromiseLike<T>, ms: number): Promise<T | typeof NO_ANSWER> {
  let timer: ReturnType<typeof setTimeout> | undefined;
  try {
    return await Promise.race([call, new Promise<typeof NO_ANSWER>((r) => (timer = setTimeout(() => r(NO_ANSWER), ms)))]);
  } finally {
    clearTimeout(timer);
  }
}

/** The waits of opening a handed chat (injectable for tests). */
export interface ChatOpenTimings {
  /** how long the agent extension may take to activate */
  activateMaxMs: number;
  /** how often the open command is looked for, and for how long */
  commandPollMs: number;
  commandMaxMs: number;
  /** after the command is there: a delay before it runs (the agent extension finishing its start); 0: none */
  settleMs: number;
  /** how often the chat's process is looked for after a run, and for how long */
  resumePollMs: number;
  resumeMaxMs: number;
  /** how long one run of the open command may take to answer */
  runMaxMs: number;
  /** how long the window may take to answer right before a run */
  askMaxMs: number;
}
export const CHAT_OPEN_TIMINGS: ChatOpenTimings = { activateMaxMs: 120_000, runMaxMs: 60_000, askMaxMs: 10_000, commandPollMs: 500, commandMaxMs: 60_000, settleMs: 3000, resumePollMs: 1000, resumeMaxMs: 20_000 };

/**
 * Open a handed chat once the agent extension can take it: a command run while that extension is still starting opens
 * an empty chat. Activate the extension (when one is set), wait for its open command to be registered, wait the settle
 * delay, run the command, then check that a process resuming the conversation appears; when none does, run it once more.
 * A chat that did not resume after that is said in one line in this window. No call to the window is waited for without end:
 * a window closed meanwhile never answers ("no answer", nothing more is run).
 */
export async function openChatWhenReady(o: {
  id: string;
  session: string;
  /** the agent extension's id ("" when none is set) */
  extension: string;
  /** activate it: false when it is not installed */
  activate: (extension: string) => PromiseLike<boolean>;
  command: string;
  /** the commands registered now */
  commands: () => PromiseLike<readonly string[]>;
  /** run the open command on the conversation */
  run: () => PromiseLike<unknown>;
  /** whether the opening window handed the session back since the hand-off (its released marker): then nothing opens */
  handedBack?: () => boolean;
  log: (line: string) => void;
  say: (text: string) => void;
  procs?: ProcList;
  timings?: Partial<ChatOpenTimings>;
  sleep?: (ms: number) => Promise<void>;
  now?: () => number;
}): Promise<"resumed" | "already open" | "handed back" | "not resumed" | "no extension" | "no command" | "no answer"> {
  const tm = { ...CHAT_OPEN_TIMINGS, ...(o.timings ?? {}) };
  const sleep = o.sleep ?? ((ms: number) => new Promise<void>((r) => setTimeout(r, ms)));
  const now = o.now ?? (() => Date.now());
  const procs = o.procs ?? linuxProcs;
  const pre = `chat hand-off for session ${o.session}`;
  const missed = (): void => o.say(`The chat did not resume ${o.id.slice(0, 8)}; open it from the chat's history.`);
  const silent = (what: string, ms: number): "no answer" => {
    o.log(`${pre}: ${what} gave no answer within ${Math.round(ms / 1000)} s (a window that was closed gives none); no chat opened`);
    missed();
    return "no answer";
  };
  if (o.extension) {
    o.log(`${pre}: activating ${o.extension}`);
    const active = await within(o.activate(o.extension), tm.activateMaxMs);
    if (active === NO_ANSWER) return silent(`activating ${o.extension}`, tm.activateMaxMs);
    if (!active) {
      o.log(`${pre}: ${o.extension} is not installed in this window; no chat opened`);
      missed();
      return "no extension";
    }
    o.log(`${pre}: ${o.extension} is active`);
  }
  const since = now();
  for (;;) {
    const known = await within(o.commands(), Math.max(tm.commandPollMs, tm.commandMaxMs - (now() - since)));
    if (known === NO_ANSWER) return silent("the window's list of commands", tm.commandMaxMs);
    if (known.includes(o.command)) break;
    if (now() - since >= tm.commandMaxMs) {
      o.log(`${pre}: the command ${o.command} was not registered within ${Math.round(tm.commandMaxMs / 1000)} s; no chat opened`);
      missed();
      return "no command";
    }
    await sleep(tm.commandPollMs);
  }
  o.log(`${pre}: the command ${o.command} is registered${now() > since ? ` (after ${now() - since} ms)` : ""}`);
  if (tm.settleMs > 0) {
    o.log(`${pre}: waiting ${tm.settleMs} ms for the agent extension to settle`);
    await sleep(tm.settleMs);
  }
  const resumed = async (): Promise<number | undefined> => {
    const from = now();
    for (;;) {
      const pid = processOf(o.id, procs);
      if (pid !== undefined) return pid;
      if (now() - from >= tm.resumeMaxMs) return undefined;
      await sleep(tm.resumePollMs);
    }
  };
  for (let attempt = 1; attempt <= 2; attempt++) {
    // right before each run: a session handed back meanwhile opens nowhere; a chat that already resumes the conversation here
    // (a tab the window restored) is the chat, never a second one beside it
    if (o.handedBack?.()) {
      o.log(`${pre}: the session was handed back meanwhile; no chat opened`);
      return "handed back";
    }
    const open = processOf(o.id, procs);
    if (open !== undefined) {
      // a restored tab's chat starts by itself, and runs on in a window that is gone: there it is no open conversation
      if ((await within(o.commands(), tm.askMaxMs)) === NO_ANSWER) return silent("the window", tm.askMaxMs);
      o.log(`${pre}: the chat is already open here (process ${open}, a restored tab)`);
      return "already open";
    }
    // the command runs in this process, but the panel it makes waits for the window: one that is cut off now would get the chat at
    // its reconnection, when the session is long handed back. A cut in the few seconds after this look stays possible: endLateChat
    if ((await within(o.commands(), tm.askMaxMs)) === NO_ANSWER) return silent("the window", tm.askMaxMs);
    o.log(`${pre}: running ${o.command} on ${o.id}${attempt > 1 ? " (second try)" : ""}`);
    const answer = await within(o.run(), tm.runMaxMs);
    // a command that does not answer may have opened the chat all the same; it is never run a second time
    if (answer === NO_ANSWER && processOf(o.id, procs) === undefined) return silent(o.command, tm.runMaxMs);
    const pid = await resumed();
    if (pid !== undefined) {
      o.log(`${pre}: the chat resumed ${o.id} (process ${pid})`);
      return "resumed";
    }
    if (attempt === 1) o.log(`${pre}: the chat did not resume on the first try: asking again`);
  }
  o.log(`${pre}: the chat did not resume ${o.id} on the second try either (no process resumed it within ${Math.round(tm.resumeMaxMs / 1000)} s)`);
  missed();
  return "not resumed";
}
