// The side-bar trees: a package places a view composition in the side bar as a tree (composition options
// `place: "sidebar"` and `tree`). Its rows come from the composition's ONE sourced use: a host source (read by
// the window's own config) or a query. A row can be grouped under one parent level, the view can count its rows in
// its description, and a row acts through the host actions that already exist.
//
// ONE BADGE. All the workbench's views share one activity-bar container, and VS Code shows one container badge: the
// view badge set last. So only the Decisions view sets a badge (src/ui/controller.ts); a tree's count, declared as
// `badge` in the package (its format's name), is the view's description beside its title ("Sessions 1 waiting"), never a badge.
//
// This module is pure (no VS Code): the tree model, the slot assignment, and the controller that keeps the slots
// current. The VS Code parts (six declared views, their commands, the description) are src/side-bar-vscode.ts.
//
// SLOTS. VS Code needs views declared in package.json, so this shell declares SLOT_COUNT views
// (ktonWorkbench.tree1..6) in its one activity-bar container. A placed composition takes a free slot (the one it had,
// else the first free) and the slot's view carries its title. A composition beyond the last slot logs one line and is
// not shown.
import { OPEN_ELSEWHERE, OPEN_HERE, WINDOW_CUT_OFF, type OpenAt } from "./sessions/open-tabs.js";
import { ConversationNotices } from "./sessions/lane-notices.js";
import { ATTACHED_MEANING, attachCli } from "./sessions/attach.js";
import type { TreeNode } from "./ui/host.js";
import { programAsTyped, displayLine, holeValues, fillArgv, machineArgs, performHostAct, remoteMachine, whenAllows, type HostActDecl, type HostBackend } from "./host-actions.js";
import { realClock, type Clock, type MachineInfo, type SourceRef, type Watch } from "./host-sources.js";
import type { IndexMoved, Learned, ReadSet } from "./events.js";
import { OPEN_REQUEST_UNAVAILABLE, type Outcome } from "./transport/port.js";
import { reads } from "./events.js";
import { HOLD_MEANING, holdText, type SessionHold } from "./ui/surfaces.js";
import { isCounted, type CountOptions } from "./rows-count.js";
import { ageWords } from "./ui/refs.js";
import { messageLabel } from "./ui/queries.js";

export const SLOT_COUNT = 6;
/** Done and Failed stay in a node's description this long. */
export const OUTCOME_MS = 8000;
export const VIEW_ID = (slot: number): string => `ktonWorkbench.tree${slot + 1}`;
/** The one inline command of a row (and its context menu entry): it opens the pick of the row's acts. */
export const ACTIONS_CMD = "ktonWorkbench.treeActions";
/** A click (or Enter) on a session row: its terminal (attach), or its tab when it is open in one here. */
export const ATTACH_CMD = "ktonWorkbench.treeAttach";

/**
 * The inline buttons of a session row (a tree that names its session column), in the workgroup's order, each only where it applies:
 * Open in terminal (the lane runs; the same as the click), Background (this window's terminal of it is open: closing it detaches, the
 * lane keeps running), Start (not started), Open conversation (the lane has one), Stop (it runs, and the package's `stop` act is
 * offered: always asked first). Only Stop ends a lane. VS Code gives an
 * inline button a static title (its tooltip and aria-label), so each has its own command; the row's contextValue lists the tokens of
 * the buttons it shows, and the row's tooltip lists each button with its CLI line.
 */
export const ROW_BUTTONS = {
  "open-terminal": { command: "ktonWorkbench.treeOpenTerminal", title: "Open in terminal", icon: "$(terminal)" },
  background: { command: "ktonWorkbench.treeBackground", title: "Background", icon: "$(debug-disconnect)" },
  start: { command: "ktonWorkbench.treeStart", title: "Start", icon: "$(debug-start)" },
  conversation: { command: "ktonWorkbench.treeConversation", title: "Open conversation", icon: "$(comment-discussion)" },
  stop: { command: "ktonWorkbench.treeStop", title: "Stop", icon: "$(debug-stop)" },
} as const;
export type ButtonToken = keyof typeof ROW_BUTTONS;
/** Rows of a session tree are read again on view focus or window focus at most this often. */
export const FOCUS_REREAD_MS = 5000;

export type TreeAct = HostActDecl & { readonly package: string };
export interface TreeDecl {
  readonly label: string;
  /** one column, or several: the non-empty values are joined with " · " */
  readonly description?: string | readonly string[];
  readonly tooltip?: readonly string[];
  readonly parent?: string;
  /** the column naming the row: the node's id, so expansion and selection survive a refresh (else the label) */
  readonly key?: string;
  /**
   * The column holding a session's name (the session module's `session list` rows). With it, the tree shows only the chosen
   * surface's sessions (all of them under "all"), and a session held by a take says so in its description. Read only.
   */
  readonly bySurface?: string;
  /**
   * `"waiting"`: the tree is a reviews-waiting source's (src/reviews-waiting.ts): its lane nodes say "2 waiting · oldest 6 d" (nothing waiting: no number, "nothing waiting" on
   * hover; a repository that cannot be read: "can't be read" with a warning icon, last), the view's description says the total waiting (never a badge).
   * A literal, so a package's plan carries it as any literal option.
   */
  readonly count?: "waiting";
  /** the rows counted in the view's description (`N waiting`: the `where` column's name; the count alone without one); never a view badge */
  readonly badge?: { readonly count: "rows"; readonly where?: { readonly column: string; readonly in: readonly string[] } };
}
export type Row = Readonly<Record<string, string>>;

/** A composition placed in the side bar, as planned. */
export interface PlacedTree {
  /** <package>/<composition> */
  readonly key: string;
  readonly package: string;
  readonly composition: string;
  readonly title: string;
  readonly tree: TreeDecl;
  /** the host source the rows come from, or the query (the rows' use) */
  readonly source?: SourceRef;
  readonly query?: boolean;
  /** the counting options of the rows block the tree is built from (`muted`, `notCounted`): what `tree.count` counts is what that block would count */
  readonly countRows?: CountOptions;
  /** the host acts of the use, in the plan's order */
  readonly acts: readonly TreeAct[];
  /** the graphs the rows read (a query tree): none known means everything */
  readonly reads?: ReadSet;
}
/** `machines`: the session list's machines when it listed them (a host source with `--machines`): more than one is a group each */
export type TreeRows = { readonly ok: true; readonly rows: readonly Row[]; readonly machines?: readonly MachineInfo[] } | { readonly ok: false; readonly why: string };

/** What the tree is read from: the window's area of packages. */
export interface TreeSource {
  placedTrees(): Promise<readonly PlacedTree[]>;
  treeRows(p: PlacedTree): Promise<TreeRows>;
}

/** The tree options as ktonpkg passes them: tolerant of fields a plan library may not carry yet (key, a list of description columns). */
export function treeDeclOf(o: unknown): TreeDecl | undefined {
  if (typeof o !== "object" || o === null) return undefined;
  const t = o as Record<string, unknown>;
  if (typeof t["label"] !== "string" || !t["label"]) return undefined;
  const strs = (v: unknown): string[] | undefined => (Array.isArray(v) && v.every((x) => typeof x === "string") ? (v as string[]) : undefined);
  const desc = typeof t["description"] === "string" ? t["description"] : strs(t["description"]);
  const where = (t["badge"] as { where?: { column?: unknown; in?: unknown } } | undefined)?.where;
  const inList = strs(where?.in);
  return {
    label: t["label"],
    ...(desc !== undefined && desc !== "" ? { description: desc } : {}),
    ...(strs(t["tooltip"]) ? { tooltip: strs(t["tooltip"]) as string[] } : {}),
    ...(typeof t["parent"] === "string" && t["parent"] ? { parent: t["parent"] } : {}),
    ...(typeof t["key"] === "string" && t["key"] ? { key: t["key"] } : {}),
    ...(t["count"] === "waiting" ? { count: "waiting" as const } : {}),
    ...(typeof t["bySurface"] === "string" && t["bySurface"] ? { bySurface: t["bySurface"] } : {}),
    ...(t["badge"] && typeof t["badge"] === "object"
      ? { badge: { count: "rows" as const, ...(typeof where?.column === "string" && inList ? { where: { column: where.column, in: inList } } : {}) } }
      : {}),
  };
}

// ---- slot assignment

/** Which composition takes which slot: one that had a slot keeps it, the others take the first free one in order. */
export function assignSlots(placed: readonly PlacedTree[], before: ReadonlyArray<string | undefined>, n = SLOT_COUNT): { slots: Array<PlacedTree | undefined>; over: PlacedTree[] } {
  const sorted = [...placed].sort((a, b) => a.package.localeCompare(b.package) || a.composition.localeCompare(b.composition));
  const slots: Array<PlacedTree | undefined> = Array.from({ length: n }, () => undefined);
  const rest: PlacedTree[] = [];
  for (const p of sorted) {
    const i = before.indexOf(p.key);
    if (i >= 0 && i < n && !slots[i]) slots[i] = p;
    else rest.push(p);
  }
  const over: PlacedTree[] = [];
  for (const p of rest) {
    const free = slots.indexOf(undefined);
    if (free < 0) over.push(p);
    else slots[free] = p;
  }
  return { slots, over };
}

// ---- the tree model

export type NodeState = { readonly phase: "running" | "done" | "failed"; readonly text: string; /** a failed act: the row as it was, so a later read that changes it clears the note */ readonly row?: string };

/** One act offered on a row: its place in the use, its declaration, and its mapped command line filled in for the row. */
export interface Offered {
  readonly index: number;
  readonly act: TreeAct;
  readonly cli: string;
}
/** The acts offered on a row: mapped by the window, and their `when` holds. Others are not offered (not disabled). */
export function offeredActs(p: PlacedTree, row: Row, host: HostBackend | undefined): Offered[] {
  const cfg = host?.config();
  const out: Offered[] = [];
  p.acts.forEach((a, index) => {
    const mapped = cfg?.actions.get(`${a.package}/${a.id}`);
    if (!cfg || !mapped || !whenAllows(a, row)) return;
    // a row of another machine: only a line that takes its --machine (else the act would reach this PC's session of the same name)
    const machine = machineArgs(cfg, `${a.package}/${a.id}`, row);
    if ("why" in machine) return;
    const f = fillArgv(mapped.argv, holeValues(a, row));
    // the pick shows the program as typed (its basename when that resolves on the act's PATH to the same file); the arguments as they are
    out.push({ index, act: a, cli: "argv" in f ? displayLine([programAsTyped(f.argv[0] as string, mapped.env), ...f.argv.slice(1), ...machine.args]) : "(the mapped line has a hole this act does not fill)" });
  });
  return out;
}

/** One entry of a quick pick. */
export interface PickItem {
  readonly label: string;
  readonly description?: string;
  readonly detail?: string;
}
/** One inline button of a session row: its token, its title (the command's), its CLI line, what it does (when no verb does it, or beside the line), and the act it runs (Start, Stop). */
export interface RowButton {
  readonly token: ButtonToken;
  readonly title: string;
  readonly cli?: string;
  readonly does?: string;
  readonly offered?: Offered;
}
/** The tab's command lines (open: take, then open; back: handover, then release). */
export function tabCli(session: string, open: boolean, who: string): string {
  return open ? `cockpit session handover ${session}; cockpit session release ${session}` : `cockpit session take ${session} --as ${who}; cockpit session open ${session}`;
}
/** Whether the row has a conversation: its `id` column when the rows carry one, else assumed (the module answers it at the open). */
export const hasConversation = (row: Row): boolean => !("id" in row) || (row["id"] ?? "").trim() !== "";
/**
 * The buttons of a session row, in order: Open in terminal (it runs and the click can attach), Background (this window's terminal of
 * it is open), Start (not started, and the package's `start` act is offered), Open conversation (the cockpit can open a session, the
 * lane is up, the row has a conversation, and it is not open in a tab here), Stop (it runs, and the package's `stop` act is offered).
 * Nothing else: no act of the package but Start and Stop is on a session row.
 */
export function sessionButtons(offered: readonly Offered[], o: { readonly session: string; readonly row: Row; readonly clickAttaches: boolean; readonly ours: boolean; readonly tabs: boolean; readonly tabHere: boolean; readonly cutOff?: boolean; readonly who: string; readonly machine?: string | undefined }): RowButton[] {
  const out: RowButton[] = [];
  const stopped = isStopped(o.row);
  if (!stopped && o.clickAttaches) out.push({ token: "open-terminal", title: ROW_BUTTONS["open-terminal"].title, cli: attachCli(o.session, o.machine) });
  if (o.ours) out.push({ token: "background", title: ROW_BUTTONS.background.title, does: "closes this window's terminal: the lane keeps running" });
  const start = offered.find((x) => x.act.id === "start");
  // never beside a conversation open in a tab here: a start would run a second process of the lane (the module may say stopped
  // while the tab holds it)
  if (stopped && start && !o.tabHere) out.push({ token: "start", title: ROW_BUTTONS.start.title, cli: start.cli, offered: start });
  // only on a lane that is up (a not-started one has nothing to hand over)
  // another machine's: a new window on that machine, whose workbench takes it there (`tabs`: this window can open one)
  // first where the conversation's window lost its connection: it is the way back in
  if (o.tabs && (!o.tabHere || o.cutOff) && !stopped && hasConversation(o.row))
    out.splice(o.cutOff ? 0 : out.length, 0, o.machine !== undefined ? { token: "conversation", title: ROW_BUTTONS.conversation.title, does: remoteConversationDoes(o.machine) } : { token: "conversation", title: ROW_BUTTONS.conversation.title, cli: tabCli(o.session, false, o.who) });
  // the package's stop, where its `when` holds (the module refuses a busy, held or input-pending lane itself: its refusal is the act's failure)
  const stop = offered.find((x) => x.act.id === "stop");
  if (!stopped && stop) out.push({ token: "stop", title: ROW_BUTTONS.stop.title, cli: stop.cli, does: STOP_DOES, offered: stop });
  return out;
}
/** What Open conversation does on a row of another machine, as its tooltip says. */
export const remoteConversationDoes = (machine: string): string => `opens a new window on ${machine} over SSH (its workbench takes the conversation there)`;
/** The extension a window on another machine needs. */
export const REMOTE_SSH_EXTENSION = "ms-vscode-remote.remote-ssh";
/** The folder of a session on another machine as VS Code opens it over SSH. */
export const remoteAuthority = (dest: string): string => `ssh-remote+${dest}`;
export const remoteFolderUri = (dest: string, dir: string): string => `vscode-remote://${remoteAuthority(dest)}${dir}`;
/** What the side bar needs to open a window on another machine (the host's: src/ui/host.ts). */
export interface RemoteWindow {
  /** whether an extension is installed; undefined: this window cannot tell (it runs on another machine itself) */
  installed(id: string): boolean | undefined;
  /** a new window on `path` at `authority` (vscode-remote) */
  open(authority: string, path: string): Promise<void>;
}
/** HH:MM of a time, in this machine's local time; undefined when it cannot be read. */
export function clockTime(iso: string | undefined): string | undefined {
  const t = Date.parse(iso ?? "");
  if (!Number.isFinite(t)) return undefined;
  const d = new Date(t);
  return `${String(d.getHours()).padStart(2, "0")}:${String(d.getMinutes()).padStart(2, "0")}`;
}
/** A machine that cannot be reached: its rows are the last good read's (stale), or the list has a problem for it. */
export const unreachable = (m: MachineInfo | undefined): boolean => !!m && (m.stale || m.why !== undefined);
/** A machine group's description: `5 sessions · 2 waiting for you`, or `cannot be reached · as of HH:MM` (no time without a last good read). */
export function machineDescription(m: MachineInfo, rows: readonly Row[]): string {
  if (unreachable(m)) {
    const at = clockTime(m.asOf);
    return at ? `cannot be reached · as of ${at}` : "cannot be reached";
  }
  const waiting = rows.filter((r) => statusOf(r) === "prompt" || stateOf(r) === "prompt").length;
  return `${rows.length} ${rows.length === 1 ? "session" : "sessions"}${waiting ? ` · ${waiting} waiting for you` : ""}`;
}
/** The first line of a stale row's tooltip. */
export function staleLine(machine: string, asOf: string | undefined): string {
  const at = clockTime(asOf);
  return at ? `as of ${at}, ${machine} cannot be reached` : `${machine} cannot be reached`;
}

/** What Stop does, as the row's tooltip says beside its CLI line. */
export const STOP_DOES = "ends the session (asks first)";
/** Stop's confirm, always asked (Cancel first, so Enter alone never stops a lane): it names the lane and what ends. */
export function stopPick(lane: string, act: TreeAct): { title: string; items: PickItem[] } {
  return { title: `${act.label} ${lane}? Its session ends; its messages wait until it is started again.`, items: [{ label: "Cancel" }, { label: act.label }] };
}
/** What a click on a session row does, as its tooltip's last line says; a not-started row has no click (undefined). */
export function clickLine(session: string, o: { readonly tabHere: boolean; readonly at?: OpenAt | undefined; readonly attach: boolean; readonly stopped: boolean; readonly taken?: string | undefined; readonly machine?: string | undefined }): string | undefined {
  if (o.at === "elsewhere") return "Click: says that it is open in another window";
  if (o.tabHere && o.at !== "cut-off") return "Click: show its conversation tab";
  if (o.stopped) return undefined;
  if (o.at === "cut-off" && o.attach) return "Click: open in terminal (its idle conversation is ended first)";
  if (!o.attach) return "Click: selects the row (this cockpit has no session attach)";
  // a session a take holds is open as a conversation: no tmux session to attach to (a closed window's is ended first when idle)
  if (o.taken !== undefined) return `Click: it is open as a conversation (${o.taken}): a closed window's idle one is ended, then the terminal opens; else no terminal opens`;
  return `Click: open in terminal · CLI: ${attachCli(session, o.machine)}`;
}
/** The lane's state in the workgroup's words: running, or stopped (a window without the agent has no state of the module yet). */
export function runStateText(row: Row): string | undefined {
  const st = stateOf(row);
  if (st === "") return undefined;
  if (st === "stopped") return "— stopped";
  // the module's word stays beside it when it says more than running (busy, prompt, held, attached, or a state it adds later)
  if (st === "idle" || st === "running") return "● running";
  // the module's prompt: the lane waits at a dialog a person must answer
  return st === "prompt" ? "● running · waiting for you" : `● running · ${st}`;
}
/** The module's status word of a session row (kton-cockpit #923): trimmed, lower case; "" when the list carries none (an older cockpit). */
export const statusOf = (row: Row): string => (row["status"] ?? "").trim().toLowerCase();
/** The row's kept wakes (`pending`): the new messages the lane hasn't been given; 0 when none or unreadable. */
export function pendingOf(row: Row): number {
  const t = (row["pending"] ?? "").trim();
  return /^\d+$/.test(t) ? Number(t) : 0;
}
/** The module's words a row keeps while this window's tab holds the lane: the row adds OPEN_HERE to them (see sessionStateText). */
export const openHereStatus = (st: string): boolean => st === "conversation" || st === "held" || st === "stopped";
/**
 * The lane's state: the module's `status` word itself (kton-cockpit #923), as `cockpit session list` says it at that moment (one word
 * per state: idle, running, attached, conversation, held, stopped), with `· open in a tab here` while this window's conversation view
 * holds it (`tabHere`; `words`: where else it is shown; they stand alone in place of conversation) and `· N new` while it has kept wakes. A row without a status falls back to runStateText (its `state`), with no
 * `· N new`.
 */
export function sessionStateText(row: Row, tabHere: boolean, words = OPEN_HERE): string | undefined {
  const st = statusOf(row);
  if (st === "") return runStateText(row);
  // any other word is never changed, so the row and session list agree; stopped has no dot (nothing runs)
  const word = st === "stopped" ? "— stopped" : `● ${st}`;
  // where it is shown says enough beside conversation, and a narrow side bar would cut it (the tooltip keeps the module's word)
  if (tabHere && st === "conversation") return [`● ${words}`, ...(pendingOf(row) > 0 ? [`${pendingOf(row)} new`] : [])].join(" · ");
  const parts = [word];
  // this window's tab holds the lane (the module says conversation, or held from a cockpit without the conversation mark, or stopped
  // for a moment after the tmux session ends)
  if (tabHere && openHereStatus(st)) parts.push(words);
  const n = pendingOf(row);
  if (n > 0) parts.push(`${n} new`);
  return parts.join(" · ");
}
/** The host a row's lane runs on, when the row or the session tree names one other than this machine. */
export function otherHost(row: Row, treeMachine: string | undefined, here: string | undefined): string | undefined {
  const h = (row["host"] || row["machine"] || treeMachine || "").trim();
  if (!h) return undefined;
  const short = (x: string): string => x.toLowerCase().split(".")[0] ?? "";
  return here !== undefined && short(h) === short(here) ? undefined : h;
}
/** A session row's state is `stopped` (the session module's list): the click opens nothing. */
export const isStopped = (row: Row): boolean => stateOf(row) === "stopped";
/**
 * The module's state word of a session row: its `state` column (trimmed, lower case); a row with no state but a `running` column
 * that says no is stopped. Only the rows the module answers decide it: nothing this window recorded does.
 */
export function stateOf(row: Row): string {
  const st = (row["state"] ?? "").trim().toLowerCase();
  if (st !== "") return st;
  const running = (row["running"] ?? "").trim().toLowerCase();
  return running === "false" || running === "no" || running === "0" ? "stopped" : "";
}
/** The row's words from a click that opens its session until it did, or did not. */
export const OPENING = "opening…";
/** What a row's tooltip says while the window of its conversation does not answer. */
export const CUT_OFF_MEANING = "The conversation still runs in a window that was closed or lost the connection. Open conversation opens it here. Otherwise it goes back to its terminal by itself after a few minutes.";
/** On a row whose conversation was opened again in its old window: no program runs until the first message there. */
export const WAITS_MEANING = "Open in its conversation window. It goes on with the first message there; close its tab to hand it back.";
/** A running lane whose session a closed window's conversation still holds: the row says so beside its state. */
export const LEFT_HELD = "held by a closed window's conversation";
/** A conversation process an earlier window left that still runs while the module says stopped: the tooltip says so (never ended). */
export const orphanLine = (pid: number): string => `a conversation process from a closed window still runs (process ${pid})`;
/** A cell that says yes: true, "true", "yes", or a count above 0 (cells are strings: true and 1 arrive as "true" and "1"). */
export const isYes = (v: string | undefined): boolean => {
  const t = (v ?? "").trim().toLowerCase();
  return t === "true" || t === "yes" || (/^\d+$/.test(t) && Number(t) > 0);
};
/** The module's list says a terminal is attached to the session: its `attached` column says yes, or its state is `attached`. */
export const attachedOnRow = (row: Row): boolean => isYes(row["attached"]) || (row["state"] ?? "") === "attached";
/** After this window's terminal of a session closed, Open in a tab reads the rows again this often until the module no longer says attached. */
export const DETACH_POLL_MS = 500;
/** ... and at most this long; then it says so and takes nothing. */
export const DETACH_LIMIT_MS = 10_000;
/** An open request to another machine without an answer for this long: the window says that it waits. */
export const REMOTE_WAIT_MS = 2000;

/** The pick of a row's acts: `<act label> <row label>`, `opens a terminal` for a terminal act, the filled-in CLI line as detail. */
export function actionPick(rowLabel: string, offered: readonly Offered[]): { title: string; items: PickItem[] } {
  return {
    title: `${rowLabel}: actions`,
    items: offered.map((o) => ({ label: `${o.act.label} ${rowLabel}`, ...(o.act.kind === "terminal" ? { description: "opens a terminal" } : {}), detail: `CLI: ${o.cli}` })),
  };
}
/** The second step of a confirm act: Cancel first, so Enter alone never runs it. */
export function confirmPick(rowLabel: string, act: TreeAct): { title: string; items: PickItem[] } {
  return { title: `${act.label} ${rowLabel}?`, items: [{ label: "Cancel" }, { label: act.label }] };
}
/** A row's accessibility label: `<label>, <description>; actions: Stop, Attach` (no actions part without acts). */
export function accessibilityLabel(label: string, description: string | undefined, offered: readonly Offered[]): string {
  return `${label}${description ? `, ${description}` : ""}${offered.length ? `; actions: ${offered.map((o) => o.act.label).join(", ")}` : ""}`;
}
export interface Built {
  /** the view's description beside its title, its count ("1 waiting", "3"; a reviews-waiting tree: "3 waiting · 2 cannot be read"; none at 0). Never a badge. */
  readonly description?: string;
  readonly nodes: TreeNode[];
  /** node id → its row (the rows' nodes only) */
  readonly rows: ReadonlyMap<string, Row>;
}

const joined = (row: Row, cols: string | readonly string[] | undefined): string | undefined => {
  if (cols === undefined) return undefined;
  const v = (Array.isArray(cols) ? cols : [cols as string]).map((c) => row[c] ?? "").filter((x) => x !== "");
  return v.length ? v.join(" · ") : undefined;
};

/** The surface the window shows: its sessions (undefined: all) and the sessions a take holds. */
export interface SurfaceScope {
  readonly sessions: ReadonlySet<string> | undefined;
  readonly held: ReadonlyMap<string, SessionHold>;
  /** whether a name in a take's `by` is this window's person (as identity is compared elsewhere); none: never */
  readonly isMe?: (by: string) => boolean;
  /** session → the label of the surface (group) it is under, from the session tree */
  readonly surfaceOf?: ReadonlyMap<string, string>;
  /** session → the machine the session tree names for it */
  readonly machineOf?: ReadonlyMap<string, string>;
}

/**
 * The rows a reviews-waiting tree counts: the ones the rows block of the same use counts for its answer line (not muted, not notCounted, whatever the package maps: src/rows-count.ts),
 * except the row of a repository that cannot be read: that one is told apart by its `status` (it is the warning on its lane, never a commit and never a number).
 */
export const isWaitingRow = (row: Row, o: CountOptions): boolean => (row["status"] ?? "") !== "unavailable" && isCounted(row, o);

/**
 * What a lane node says (reviews-waiting trees): the commits waiting as "2 waiting" (the oldest one's age is in its tooltip: "2 waiting · oldest 6 d"); "can't be read" with a
 * warning icon when a repository of the lane cannot be (alone, or after the count). The node starts folded: the count is the answer, the commits come on expand.
 * `oldest` is the time of the oldest counted commit (the order of the lanes), undefined when none waits.
 */
function laneNode(rows: readonly Row[], now: number, o: CountOptions): Pick<TreeNode, "description" | "tooltip" | "icon" | "collapsed"> & { readonly oldest?: number } {
  const waiting = rows.filter((r) => isWaitingRow(r, o));
  const down = rows.filter((r) => (r["status"] ?? "") === "unavailable");
  const times = waiting.map((r) => Date.parse(r["since"] ?? "")).filter(Number.isFinite);
  const oldestAt = times.length ? Math.min(...times) : undefined;
  const age = oldestAt !== undefined ? ageWords(new Date(oldestAt).toISOString(), now) : "";
  const count = waiting.length ? `${waiting.length} waiting` : "";
  const tip = waiting.length ? `${count}${age ? ` · oldest ${age}` : ""}` : "";
  const reasons = down.map((r) => `${r["where"] || r["repo"] || "a repository"}: ${r["reason"] || "can't be read"}`);
  const base = { collapsed: true, ...(oldestAt !== undefined ? { oldest: oldestAt } : {}) };
  if (down.length) return { ...base, description: [count, "can't be read"].filter(Boolean).join(" · "), tooltip: [tip, ...reasons].filter(Boolean).join("\n"), icon: "warning" };
  return waiting.length ? { ...base, description: count, tooltip: tip } : { ...base, tooltip: "nothing waiting" };
}

/** The commits waiting in all, in how many lanes, and the repositories that cannot be read. */
function waitingSummary(rows: readonly Row[], o: CountOptions): { waiting: number; lanes: number; unreadable: number } {
  const w = rows.filter((r) => isWaitingRow(r, o));
  return { waiting: w.length, lanes: new Set(w.map((r) => r["lane"] ?? "")).size, unreadable: rows.filter((r) => (r["status"] ?? "") === "unavailable").length };
}

/**
 * A reviews-waiting view's description: the commits waiting and, only when a repository cannot be read, how many cannot
 * ("3 waiting · 2 cannot be read"); no lane count (each lane node keeps its own warning). Nothing waiting over repositories that
 * cannot be read is not a real 0 (no data is not nothing open), so the view says "2 cannot be read" alone; a real 0 has no description.
 */
export function reviewsDescription(w: { readonly waiting: number; readonly unreadable: number }): string | undefined {
  if (!w.waiting) return w.unreadable ? `${w.unreadable} cannot be read` : undefined;
  return w.unreadable ? `${w.waiting} waiting · ${w.unreadable} cannot be read` : `${w.waiting} waiting`;
}

/**
 * The view's count, from the tree's `badge` declaration: the rows counted (all, or those whose column has one of the values;
 * `$me` is this window's identity) and the description that says it. The noun is the `where` column's name (`1 waiting`); without
 * one the count alone (`3`), never "rows" (the query's word, not the view's). None at 0. It is the view's description, never a view badge: only the Decisions view sets one.
 */
export function countOf(decl: TreeDecl, rows: readonly Row[], me: string): { value: number; description: string } | undefined {
  const b = decl.badge;
  if (!b) return undefined;
  const w = b.where;
  const values = w ? w.in.map((v) => (v === "$me" ? me : v)) : [];
  const n = w ? rows.filter((r) => values.includes(r[w.column] ?? "")).length : rows.length;
  if (n === 0) return undefined;
  return { value: n, description: w ? `${n} ${w.column}` : String(n) };
}

/**
 * The tree for a slot. Labels, descriptions and tooltips come from the named columns; a row with at least one offered act
 * (mapped, and its `when` holds) has the contextValue `acts`, which the one `Actions…` button is shown for. A failed read is ONE row naming the tree and the reason, never counted.
 */
export function buildTree(slot: number, p: PlacedTree, read: TreeRows, ctx: { me: string; host?: HostBackend; state?: (nodeId: string, act: number) => NodeState | undefined; scope?: SurfaceScope; now?(): number; tabs?: SessionTabs; attach?: SessionAttach; openFor?: (session: string, label: string) => readonly Row[]; here?: string; remote?: boolean; opening?: ReadonlySet<string> }): Built {
  if (!read.ok) {
    return { nodes: [{ id: `slot${slot}:failed`, label: `${p.title} could not be read: ${read.why}`, tooltip: read.why }], rows: new Map() };
  }
  // a session list of more than one machine: a group per machine, the other machines first in the module's order, this PC last; one machine: flat
  const machines = p.tree.bySurface && read.machines && read.machines.length > 1 ? [...read.machines].sort((a, b) => Number(a.local) - Number(b.local)) : undefined;
  const machineInfo = new Map((read.machines ?? []).map((m) => [m.machine, m]));
  const cfg = ctx.host?.config();
  const rowsById = new Map<string, Row>();
  const used = new Set<string>();
  const unique = (id: string): string => {
    let x = id;
    for (let n = 2; used.has(x); n++) x = `${id}#${n}`;
    used.add(x);
    return x;
  };
  const leaf = (row: Row): TreeNode => {
    const label = row[p.tree.label] ?? "";
    // a session of another machine: its key names the machine (the same name on two machines is two rows), and nothing of this PC's
    // session of that name (its take, its tab, its terminal) is read for it
    const machine = p.tree.bySurface ? remoteMachine(row) : undefined;
    const id = unique(`slot${slot}:row:${p.tree.key ? (row[p.tree.key] ?? "") : label}${machine !== undefined ? `@${machine}` : ""}`);
    rowsById.set(id, row);
    const offered = offeredActs(p, row, ctx.host);
    const hold = p.tree.bySurface && machine === undefined ? ctx.scope?.held.get(row[p.tree.bySurface] ?? "") : undefined;
    // a column without a value is left out (no bare "owner:")
    const fields = (p.tree.tooltip ?? []).filter((c) => (row[c] ?? "").trim() !== "").map((c) => `${c}: ${row[c]}`);
    if (hold) fields.push(`${holdText(hold, ctx.scope?.isMe)}${hold.state === "below" && hold.node ? ` (taken on ${hold.node})` : ""}`, HOLD_MEANING);
    // the first act of a state shown in the description wins over the columns' text while it lasts
    let state: NodeState | undefined;
    // the state of an act that ended stays with the row (keyed by its id) whatever re-reads happen: even when the act is no
    // longer offered on the row's new state (Start on a row that is now running), its Done or Failed shows until it expires
    for (let i = 0; i < p.acts.length; i++) state ??= ctx.state?.(id, i);
    const opening = p.tree.bySurface !== undefined && machine === undefined && (ctx.opening?.has(row[p.tree.bySurface] ?? "") ?? false);
    if (opening) state = { phase: "running", text: OPENING };
    // a reviews-waiting tree: the commit's age (D26, from `since`) first in the description, after the title
    const age = p.tree.count === "waiting" ? ageWords(row["since"], ctx.now?.() ?? Date.now()) : "";
    const columns = [age, joined(row, p.tree.description)].filter(Boolean).join(" · ") || undefined;
    // a session open in a tab here says so in place of "taken by you" (ui-design 11.12.)
    const session = p.tree.bySurface ? (row[p.tree.bySurface] ?? "") : "";
    const tabHere = session !== "" && machine === undefined && (ctx.tabs?.isOpen(session) ?? false);
    const at = tabHere ? (ctx.tabs?.openAt?.(session) ?? "here") : undefined;
    const cutOff = at === "cut-off";
    const openWords = cutOff ? WINDOW_CUT_OFF : at === "elsewhere" ? OPEN_ELSEWHERE : OPEN_HERE;
    const tabOffered = session !== "" && (machine !== undefined ? ctx.remote === true : (ctx.tabs?.available() ?? false));
    const descCols = Array.isArray(p.tree.description) ? p.tree.description : p.tree.description !== undefined ? [p.tree.description] : [];
    if (p.tree.bySurface && session !== "" && machine !== undefined && (row["stale"] === "true" || unreachable(machineInfo.get(machine)))) {
      // a row of a machine that cannot be reached: its last state, said to be old; nothing to click and no button
      const info = machineInfo.get(machine);
      const hasStatus = statusOf(row) !== "";
      const others = joined(row, descCols.filter((c) => c !== "state" && !(hasStatus && c === "wakes")));
      const desc = [sessionStateText(row, false) ?? joined(row, "state"), others].filter(Boolean).join(" · ") || undefined;
      const lines = [staleLine(machine, row["asOf"] || info?.asOf), ...(info?.why ? [info.why] : []), ...fields, ...((row["state"] ?? "") !== "" ? [`state: ${row["state"]}`] : []), ...(hasStatus ? [`status: ${statusOf(row)}`] : [])];
      return { id, label, ...(desc !== undefined ? { description: desc } : {}), tooltip: lines.join("\n"), accessibilityLabel: `${label}${desc ? `, ${desc}` : ""}` };
    }
    if (p.tree.bySurface && session !== "") {
      // a session row: a click opens it in a terminal (a not-started one has no click), its acts are the workgroup's buttons, each with its CLI line in the tooltip
      const clickAttaches = ctx.attach?.available() ?? false;
      const ours = ctx.attach?.isAttached(session, machine) ?? false;
      const buttons = sessionButtons(offered, { session, row, clickAttaches, ours, tabs: tabOffered, tabHere, cutOff, who: ctx.me, machine })
        // while it opens, neither way to open it nor Start: they change places when its state does (it is stopped for a moment on the
        // way), and a double click would hit another one
        .filter((b) => !opening || !["conversation", "open-terminal", "start"].includes(b.token));
      // a terminal attached (here, or elsewhere as the module's list says) holds the lane's wakes: the row says so
      const attached = attachedOnRow(row) || ours;
      // a session the list says is taken: its records say before any look whether a closed window's conversation holds it
      // a conversation open in a tab here runs, whatever the module's word (it may say stopped while the tab holds the lane)
      // the module's status when the list has one (its word, and `· N new` while it has kept wakes), else its state
      const hasStatus = statusOf(row) !== "";
      const lane = tabHere && isStopped(row) && !hasStatus ? undefined : ((l) => (l !== undefined && !isStopped(row) && machine === undefined && ctx.tabs?.heldByLeft?.(session, hold?.state === "held") ? `${l} · ${LEFT_HELD}` : l))(sessionStateText(row, tabHere, openWords));
      // with a status, `· N new` says the kept wakes: the package's `wakes` column ("2 waiting") would say them twice
      const others = joined(row, descCols.filter((c) => c !== "state" && !(hasStatus && c === "wakes")));
      // inside a machine's group the group names the machine; a row the module lists as this PC's is here
      const host = machines || row["local"] === "true" ? undefined : otherHost(row, ctx.scope?.machineOf?.get(session), ctx.here);
      const open = ctx.openFor?.(session, label) ?? [];
      const said = [lane ?? joined(row, "state"), host ? `@${host}` : "", open.length ? `${open.length} open` : "", others ?? ""].filter(Boolean).join(" · ") || undefined;
      const cols = attached && !/(^| · )(● running · |● )?attached( · |$)/.test(said ?? "") ? [said, "attached"].filter(Boolean).join(" · ") : said;
      // a status that says the conversation is open here has said it already
      const openSaid = hasStatus && openHereStatus(statusOf(row));
      const desc = state?.text ?? (tabHere ? (openSaid ? cols : [cols, openWords].filter(Boolean).join(" · ")) : hold ? [cols, holdText(hold, ctx.scope?.isMe)].filter(Boolean).join(" · ") : cols);
      const click = clickLine(session, { tabHere, at, attach: clickAttaches, stopped: isStopped(row), taken: hold?.state === "held" ? holdText(hold, ctx.scope?.isMe) : undefined, machine });
      const lines = [
        ...(cutOff ? [CUT_OFF_MEANING] : ctx.tabs?.waits?.(session) ? [WAITS_MEANING] : []),
        ...fields,
        ...(lane && (row["state"] ?? "") !== "" ? [`state: ${row["state"]}`] : []),
        ...(hasStatus ? [`status: ${statusOf(row)}`] : []),
        ...((): string[] => {
          const pid = isStopped(row) && machine === undefined ? ctx.tabs?.orphan?.(session) : undefined;
          return pid !== undefined ? [orphanLine(pid)] : [];
        })(),
        ...(attached ? [ATTACHED_MEANING] : []),
        ...(open.length ? [`${open.length} open ${open.length === 1 ? "message" : "messages"}:`, ...open.map((m) => `  ${messageLabel(m)} · from ${m["fromLabel"] || m["from"] || "?"}${m["area"] ? ` · ${m["area"]}` : ""}`)] : []),
        ...buttons.map((b) => (b.cli !== undefined ? `${b.title}${b.does ? `: ${b.does}` : ""}\nCLI: ${b.cli}` : `${b.title}\n${b.does ?? ""}`)),
        ...(click ? [click] : []),
      ];
      const clickable = click !== undefined && ((tabHere && !cutOff) || clickAttaches);
      const tokens = ["session", ...buttons.map((b) => (cutOff && b.token === "conversation" ? "conversation-first" : b.token)), ...(clickable ? ["click"] : [])];
      return {
        id,
        label,
        ...(desc !== undefined ? { description: desc } : {}),
        tooltip: lines.join("\n"),
        ...(open.length ? { icon: "mail" } : {}),
        // no button and no click: no menu entry at all
        ...(tokens.length > 1 ? { contextValue: tokens.join(" ") } : {}),
        ...(clickable ? { command: { id: ATTACH_CMD, args: [id] } } : {}),
        accessibilityLabel: `${label}${desc ? `, ${desc}` : ""}${buttons.length ? `; actions: ${buttons.map((b) => b.title).join(", ")}` : ""}`,
      };
    }
    const description = state?.text ?? (tabHere ? [columns, openWords].filter(Boolean).join(" · ") : hold ? [columns, holdText(hold, ctx.scope?.isMe)].filter(Boolean).join(" · ") : columns);
    return {
      id,
      label,
      ...(description !== undefined ? { description } : {}),
      // the tooltip keeps the columns; the acts and their command lines are in the pick
      tooltip: fields.join("\n"),
      // one inline `Actions…` on a row with at least one offered act
      ...(offered.length ? { contextValue: "acts" } : {}),
      accessibilityLabel: accessibilityLabel(label, description, offered),
    };
  };
  // a tree that names its session column shows the chosen surface's sessions only: what this window cannot see does not exist here
  const sessions = p.tree.bySurface ? ctx.scope?.sessions : undefined;
  const rows = sessions ? read.rows.filter((r) => sessions.has(r[p.tree.bySurface as string] ?? "")) : read.rows;
  let nodes: TreeNode[];
  const col = p.tree.parent;
  const oldests = new Map<string, number | undefined>();
  // the rows' nodes: one parent level when the tree names one, else flat (`within`: the machine group they sit in)
  const place = (rows: readonly Row[], within: string): TreeNode[] => {
  let nodes: TreeNode[];
  if (col) {
    const groups = new Map<string, Row[]>();
    for (const r of rows) groups.set(r[col] ?? "", [...(groups.get(r[col] ?? "") ?? []), r]);
    nodes = [...groups].map(([v, rs]) => {
      // a lane of a counting tree whose only rows are repositories that cannot be read has nothing to show below it (its tooltip has the reasons): a leaf, no arrow;
      // a lane with commits waiting (or reviewed ones) and an unreadable repository keeps its children
      const bare = p.tree.count === "waiting" && rs.every((r) => (r["status"] ?? "") === "unavailable");
      const group = { id: `slot${slot}:parent:${within}${v}`, label: v === "" ? "(none)" : v, ...(bare ? {} : { children: rs.map(leaf) }) };
      if (p.tree.count !== "waiting") return { ...group, description: String(rs.length) };
      const { oldest, ...lane } = laneNode(rs, ctx.now?.() ?? Date.now(), p.countRows ?? {});
      oldests.set(group.id, oldest);
      return { ...group, ...lane };
    });
    // lanes with commits waiting first, the one with the oldest commit first; then the lanes with nothing waiting; the lanes that cannot be read last
    if (p.tree.count === "waiting") {
      const rank = (n: TreeNode): number => (n.icon !== undefined ? 2 : n.description === undefined ? 1 : 0);
      nodes = [...nodes].sort((a, b) => rank(a) - rank(b) || (oldests.get(a.id) ?? 0) - (oldests.get(b.id) ?? 0) || 0);
    }
  } else nodes = rows.map(leaf);
  return nodes;
  };
  if (machines) {
    nodes = machines.map((m) => {
      const rs = rows.filter((r) => (r["machine"] ?? "") === m.machine);
      const children = place(rs, `${m.machine}/`);
      const tip = unreachable(m) ? [m.why ?? `${m.machine} cannot be reached`, ...(clockTime(m.asOf) ? [`its sessions as of ${clockTime(m.asOf)}`] : [])] : [m.local ? `${m.machine} (this machine)` : `${m.machine}${m.dest ? ` over SSH (${m.dest})` : ""}`];
      const description = machineDescription(m, rs);
      // open by default (VS Code keeps what the person folds: the id stays)
      return { id: `slot${slot}:machine:${m.machine}`, label: m.machine, description, tooltip: tip.join("\n"), accessibilityLabel: `${m.machine}, ${description}`, ...(children.length ? { children } : {}) };
    });
  } else nodes = place(rows, "");
  if (p.tree.count === "waiting") {
    const w = waitingSummary(rows, p.countRows ?? {});
    // the total waiting is the view's description; a `badge` declaration beside it is not printed a second time
    const description = reviewsDescription(w);
    return { nodes, rows: rowsById, ...(description ? { description } : {}) };
  }
  const count = countOf(p.tree, rows, ctx.me);
  return { nodes, rows: rowsById, ...(count ? { description: count.description } : {}) };
}

// ---- the controller

export interface SlotView {
  readonly title: string;
  /** a session tree (it names its session column): its view title has the Status button */
  readonly sessions?: boolean;
  /** the view's count beside its title; a slot tree never sets a view badge */
  readonly description?: string;
  readonly nodes: readonly TreeNode[];
}
export interface SideBarPort {
  /** the slots as they are now: index = slot; undefined = the slot's view is hidden */
  show(slots: ReadonlyArray<SlotView | undefined>): void;
  /** A quick pick: the index of the chosen item, or undefined when it was dismissed. */
  pick(title: string, items: readonly PickItem[]): Promise<number | undefined>;
}
export interface SideBarDeps {
  source: TreeSource;
  port: SideBarPort;
  host?: HostBackend;
  identityName(): string;
  /** the chosen surface's sessions and the holds, for trees with `bySurface` */
  surface?(): SurfaceScope;
  log(line: string): void;
  /** kton.sideBar.hide: compositions (<package>/<composition>) left out of the side bar */
  hidden?(): readonly string[];
  clock?: Clock;
  now?(): number;
  /** a session opened in a tab (11.12.): offered on rows of a tree that names its session column (bySurface), when the cockpit can */
  tabs?: SessionTabs;
  /** a session shown in a terminal here (16.12.): a click on a session row, when the session module has attach */
  attach?: SessionAttach;
  /** a line in the status bar (a click that opens nothing says why) */
  status?(text: string): void;
  /** a pause between reads (tests: none); default the clock's */
  wait?(ms: number): Promise<void>;
  /** the open messages of a lane (matched by the messages' to/lane column), for its row's count, mail icon and tooltip */
  openFor?(session: string, label: string): readonly Row[];
  /** this machine's name: a lane on another host says @host */
  here?: string;
  /** an information toast: `<lane>: N new, type check` while a lane open in this window's conversation view has kept wakes */
  notice?(text: string): void;
  /** kton.sessions.notifyNewMessages: false: that toast is not shown; absent: it is */
  tells?(): boolean;
  /** an error the person sees (a window on another machine that cannot be opened); absent: the status bar */
  error?(text: string): void;
  /** a window on another machine (Open conversation on a session of another machine); absent: not offered there */
  remote?: RemoteWindow;
  /** `session open-request <name> --machine <m>` (the transport's): that window opens the conversation; absent: as a cockpit without the word */
  openRequest?(session: string, machine: string): Promise<Outcome<unknown>>;
  /** a notice that can be closed again, for a wait that ends by itself; absent: the status bar says it */
  waitNotice?(text: string): { close(): void };
}

/** What the side bar needs of the session terminals (src/sessions/attach.ts). */
export interface SessionAttach {
  available(): boolean;
  /** `machine`: a session of another machine (its own terminal, never this PC's session of the same name) */
  isAttached(session: string, machine?: string): boolean;
  /** `title`: the terminal's name, `<surface> · <lane>`; `machine`: the module's attach names it (`--machine`) */
  attach(session: string, lane: string, title?: string, machine?: string): Promise<void>;
  /** close this window's terminal of the session (it detaches); false: none was open */
  detach(session: string, machine?: string): Promise<boolean>;
}

/** What the side bar needs of the session tabs (src/sessions/open-tabs.ts). */
export interface SessionTabs {
  /** whether this cockpit can open a session in a tab (feature session.open) */
  available(): boolean;
  isOpen(session: string): boolean;
  /** where the conversation it has open is shown; absent: here */
  openAt?(session: string): OpenAt | undefined;
  /** its window shows it, opened again there, and waits for the person's next message */
  waits?(session: string): boolean;
  /** before an open: a conversation whose window lost its connection is ended when idle (true); busy, the person is told (false) */
  freeCutOff?(session: string, lane: string): Promise<boolean>;
  /** bring its tab to the front; false when it cannot be shown from here */
  focus(session: string): boolean;
  /** `dir`: the session's folder when the row has it (a second window opens on it at once); `surface`: its surface's label (a terminal tab's name) */
  /** `taken`: the take's words when the list says a take holds it ("taken by you"): with no tab or take of this window, nothing starts */
  open(session: string, lane: string, dir?: string, surface?: string, taken?: string): Promise<void>;
  sendBack(session: string): void;
  /** a conversation process an earlier window recorded that still runs, not in this window (its pid); undefined when none */
  orphan?(session: string): number | undefined;
  /** whether a conversation a closed window left still runs and holds the session; `taken`: the list says a take holds it (its records are read now) */
  heldByLeft?(session: string, taken?: boolean): boolean;
  /**
   * before an attach: a closed window's conversation that holds the session is ended when idle (true: attach); busy, the person is
   * told (false). `taken`: the take's words when the list says a take holds it ("taken by you"): then with no such conversation
   * nothing attaches and the person is told (false)
   */
  freeLeft?(session: string, lane: string, taken?: string): Promise<boolean>;
}

/** A session's folder on its row, when the tree's columns carry it (a `dir`, `cwd` or `folder` column with an absolute path). */
export function sessionDir(row: Readonly<Record<string, string>>): string | undefined {
  return ["dir", "cwd", "folder"].map((k) => row[k]).find((v): v is string => typeof v === "string" && v.startsWith("/"));
}

interface Slot {
  placed: PlacedTree;
  watch?: Watch;
  read?: TreeRows;
  built?: Built;
  visible: boolean;
  states: Map<string, NodeState & { until: number }>;
  /** the view's description as last logged ("none" or the text) */
  descriptionLogged?: string;
  /** the row count as last logged */
  rowsLogged?: number;
  /** the session rows' states last logged */
  statesLogged?: string;
  /** the number of the newest read started: an older answer that arrives later is dropped */
  seq?: number;
  /** when a focus last read it again (a session tree) */
  freshAt?: number;
}

export class SideBar {
  private slots: Array<Slot | undefined> = Array.from({ length: SLOT_COUNT }, () => undefined);
  private readonly clock: Clock;
  private readonly now: () => number;
  private overLogged = "";
  private readonly conversationNotices: ConversationNotices;

  constructor(private readonly d: SideBarDeps) {
    this.clock = d.clock ?? realClock;
    this.now = d.now ?? Date.now;
    this.conversationNotices = new ConversationNotices({ info: (t) => d.notice?.(t), tells: () => d.tells?.() ?? true, log: (l) => d.log(l) });
  }

  /** The packages changed (or the window starts): the placed compositions again, each in its slot. */
  async sync(): Promise<void> {
    const hide = this.d.hidden?.() ?? [];
    const placed = (await this.d.source.placedTrees()).filter((p) => !hide.includes(p.key));
    const { slots, over } = assignSlots(placed, this.slots.map((s) => s?.placed.key));
    const key = over.map((o) => o.key).join(",");
    if (key !== this.overLogged) {
      this.overLogged = key;
      if (over.length) this.d.log(`side bar: ${over.map((o) => o.key).join(", ")} not shown: only ${SLOT_COUNT} side-bar trees fit`);
    }
    const next = slots.map((p, i): Slot | undefined => {
      const old = this.slots[i];
      if (!p) {
        old?.watch?.dispose();
        return undefined;
      }
      if (old && old.placed.key === p.key) {
        // the same composition: it keeps its rows and its watch (a changed source declaration watches again)
        if (JSON.stringify(old.placed.source) !== JSON.stringify(p.source)) {
          old.watch?.dispose();
          old.placed = p;
          delete old.watch;
          this.watch(i, old);
        } else old.placed = p;
        return old;
      }
      old?.watch?.dispose();
      const s: Slot = { placed: p, visible: false, states: new Map() };
      this.watch(i, s);
      return s;
    });
    this.slots = next;
    this.render();
    await Promise.all(next.map((s, i) => (s && !s.read ? this.load(i) : undefined)));
  }

  private watch(i: number, s: Slot): void {
    const src = s.placed.source;
    const sources = this.d.host?.sources;
    if (src && sources) s.watch = sources.watch(src, { changed: () => void this.load(i) }, s.visible);
  }

  /** Read the slot's rows (a host source: its last read, or the first). */
  async load(i: number): Promise<void> {
    const s = this.slots[i];
    if (!s) return;
    // reads can overlap (a tick, a focus, an event without graphs, the read after a signature): only the newest one
    // started is shown, so a slower older answer never replaces a newer one
    const n = (s.seq = (s.seq ?? 0) + 1);
    const r = await this.d.source.treeRows(s.placed);
    if (this.slots[i] !== s || n !== s.seq) return;
    s.read = r;
    // one log line per change of the row count: a re-read that found other rows (the e2e reads it)
    if (r.ok && s.rowsLogged !== r.rows.length) {
      s.rowsLogged = r.rows.length;
      this.d.log(`side bar: ${s.placed.title}: ${r.rows.length} rows`);
    }
    // a session tree: each row's state as the module answered it, once per change (what the rows show comes from this alone)
    const col = s.placed.tree.bySurface;
    if (r.ok && col) {
      const states = r.rows.map((row) => `${row[col] ?? "?"}${((m) => (m !== undefined ? `@${m}` : ""))(remoteMachine(row))}=${(row["state"] ?? "").trim() || "(none)"}`).join(", ");
      if (states !== s.statesLogged) {
        s.statesLogged = states;
        this.d.log(`side bar: ${s.placed.title}: states ${states}`);
      }
    }
    // a session tree: a lane open in this window's conversation view with new kept wakes is told (the rows this window shows only)
    if (r.ok && col && this.d.notice) {
      const sessions = this.d.surface?.().sessions;
      const label = s.placed.tree.label;
      this.conversationNotices.update(
        r.rows
          .filter((row) => (row[col] ?? "") !== "" && remoteMachine(row) === undefined && (!sessions || sessions.has(row[col] ?? "")))
          .map((row) => {
            const session = row[col] ?? "";
            return { session, lane: (row[label] ?? "").trim() || session, status: statusOf(row), pending: pendingOf(row), here: this.d.tabs?.isOpen(session) ?? false };
          }),
      );
    }
    // a Failed note goes when this read shows its row changed (or gone)
    if ([...s.states.values()].some((v) => v.phase === "failed")) {
      const rows = buildTree(i, s.placed, r, { me: this.d.identityName(), ...(this.d.host ? { host: this.d.host } : {}) }).rows;
      for (const [k, v] of [...s.states]) if (v.phase === "failed" && v.row !== undefined && JSON.stringify(rows.get(k.slice(0, k.lastIndexOf("|"))) ?? null) !== v.row) s.states.delete(k);
    }
    this.render();
  }

  /** A slot's view was shown or hidden (VS Code). */
  visible(i: number, v: boolean): void {
    const s = this.slots[i];
    if (!s) return;
    s.visible = v;
    s.watch?.visible(v);
    // a query tree is read again when its view is shown (focus); a host source follows its own policy
    if (v && s.placed.query) void this.load(i);
    // a session tree is read again when its view is shown (at most every FOCUS_REREAD_MS)
    else if (v && s.placed.tree.bySurface) this.freshen(i, "on view shown");
  }

  /** The window got the focus back: the session trees in view are read again (at most every FOCUS_REREAD_MS each). */
  focused(): number {
    let n = 0;
    this.slots.forEach((s, i) => {
      if (s?.visible && s.placed.tree.bySurface && this.freshen(i, "on focus")) n++;
    });
    return n;
  }

  /** Read a session tree again unless it was read so on focus less than FOCUS_REREAD_MS ago. */
  private freshen(i: number, why: "on focus" | "on view shown"): boolean {
    const s = this.slots[i];
    if (!s) return false;
    const t = this.now();
    if (s.freshAt !== undefined && t - s.freshAt < FOCUS_REREAD_MS) return false;
    s.freshAt = t;
    this.d.log(`side bar: ${s.placed.title}: reread ${why}`);
    void this.refresh(i);
    return true;
  }

  /** The tree's refresh button (slot) or the Refresh command (no slot): read now. */
  async refresh(i?: number): Promise<void> {
    const todo = i === undefined ? this.slots.map((_s, n) => n) : [i];
    await Promise.all(
      todo.map(async (n) => {
        const s = this.slots[n];
        if (!s) return;
        if (s.placed.source && this.d.host?.sources) await this.d.host.sources.refresh(s.placed.source);
        await this.load(n);
      }),
    );
  }

  /** A session moved (a tab opened or closed, a take ended): the trees that show sessions are read again now. */
  async refreshSessions(): Promise<void> {
    await Promise.all(this.slots.map((s, n) => (s?.placed.tree.bySurface ? this.refresh(n) : undefined)));
  }

  /** The surface or a hold changed: the trees are drawn again from the rows they have. */
  rescope(): void {
    if (this.slots.some((s) => s?.placed.tree.bySurface)) this.render();
  }

  /** Read every query tree again now (a timed tick without live events, window focus): a host-source tree keeps its own policy. */
  reread(): number {
    let n = 0;
    this.slots.forEach((s, i) => {
      if (!s?.placed.query) return;
      n++;
      void this.load(i);
    });
    return n;
  }

  /** Index events: a query tree whose rows read a graph that moved reads again. */
  moved(ev: IndexMoved, learned: Learned): number {
    let n = 0;
    this.slots.forEach((s, i) => {
      if (!s?.placed.query) return;
      if (s.placed.reads && !reads(s.placed.reads, ev, learned)) return;
      n++;
      void this.load(i);
    });
    return n;
  }

  private stateOf(slot: number): (nodeId: string, act: number) => NodeState | undefined {
    return (id, a) => {
      const st = this.slots[slot]?.states.get(`${id}|${a}`);
      return st && st.until > this.now() ? st : undefined;
    };
  }

  /** the sessions of this PC a click opens now: their rows say so */
  private readonly opening = new Set<string>();
  private async whileOpening(session: string, label: string, open: () => Promise<void>): Promise<void> {
    if (this.opening.has(session)) return this.d.status?.(`${label} is opening already`);
    this.opening.add(session);
    this.render();
    try {
      await open();
    } finally {
      this.opening.delete(session);
      this.render();
    }
  }

  private render(): void {
    const me = this.d.identityName();
    const out = this.slots.map((s, i): SlotView | undefined => {
      if (!s) return undefined;
      const read: TreeRows = s.read ?? { ok: true, rows: [] };
      s.built = buildTree(i, s.placed, read, { me, ...(this.d.now ? { now: this.d.now } : {}), ...(this.d.surface ? { scope: this.d.surface() } : {}), ...(this.d.host ? { host: this.d.host } : {}), ...(this.d.tabs ? { tabs: this.d.tabs } : {}), ...(this.d.attach ? { attach: this.d.attach } : {}), ...(this.d.openFor ? { openFor: this.d.openFor } : {}), ...(this.d.here !== undefined ? { here: this.d.here } : {}), ...(this.d.remote ? { remote: true } : {}), state: this.stateOf(i), opening: this.opening });
      // one log line per change of the view's description (its count), which the e2e reads beside the view's header
      const shown = s.built.description ?? "none";
      if (s.descriptionLogged !== shown) {
        s.descriptionLogged = shown;
        this.d.log(`side bar: ${s.placed.title}: description ${shown}`);
      }
      // a tree whose question answered no rows says so (a blank view cannot be told from a broken one); before the first answer it stays empty
      // before the first answer of a tree that reads (a question or a host source) it says it is reading, so it is never blank
      const nodes = s.built.nodes.length ? s.built.nodes : !s.read ? (s.placed.query || s.placed.source ? [{ id: `slot${i}:reading`, label: "Reading…", tooltip: `${s.placed.title}: the first answer has not come yet.` }] : s.built.nodes) : [{ id: `slot${i}:empty`, label: me ? `Nothing here for ${me}` : "Nothing here", tooltip: `${s.placed.title}: the question answered no rows.` }];
      return { title: s.placed.title, ...(s.placed.tree.bySurface ? { sessions: true } : {}), ...(s.built.description ? { description: s.built.description } : {}), nodes };
    });
    this.d.port.show(out);
  }

  /** A row of a slot as it is now: a snapshot, its label, and its session (empty: not a session tree). */
  private rowOf(slot: number, nodeId: string): { s: Slot; row: Row; label: string; session: string; machine?: string | undefined; stale?: boolean } | undefined {
    const s = this.slots[slot];
    const live = s?.built?.rows.get(nodeId);
    if (!s || !live) return undefined;
    // ONE snapshot of the row: the line shown, the confirm step and the run all use it
    const row: Row = { ...live };
    const session = s.placed.tree.bySurface ? (row[s.placed.tree.bySurface] ?? "") : "";
    const machine = session !== "" ? remoteMachine(row) : undefined;
    // a row of a machine that cannot be reached has no command and no button: one that comes anyway does nothing
    const stale = machine !== undefined && (row["stale"] === "true" || this.unreachableNow(s, machine));
    return { s, row, label: row[s.placed.tree.label] ?? "", session, ...(machine !== undefined ? { machine, stale } : {}) };
  }

  private unreachableNow(s: Slot, machine: string): boolean {
    return s.read?.ok === true && unreachable(s.read.machines?.find((m) => m.machine === machine));
  }

  /** Acting on a row again clears its Failed note (it stays until then, or until a read changes the row). */
  private clearFailed(s: Slot, nodeId: string): void {
    let cleared = false;
    for (const [k, v] of [...s.states]) if (k.startsWith(`${nodeId}|`) && v.phase === "failed") (s.states.delete(k), (cleared = true));
    if (cleared) this.render();
  }

  /**
   * `Actions…` on a row: a quick pick of the acts offered on it (it opens even with one, so the command line is seen
   * before the act runs). A `confirm` act has a second step, `<act> <row>?` with Cancel first. Running, then Done or
   * Failed, show in the row's description while they last. A session row has no Actions…: its acts are its buttons.
   */
  async actions(slot: number, nodeId: string): Promise<void> {
    const r = this.rowOf(slot, nodeId);
    if (!r) return;
    const { s, row, label: rowLabel, session } = r;
    if (session !== "") return;
    this.clearFailed(s, nodeId);
    const offered = offeredActs(s.placed, row, this.d.host);
    if (!offered.length) return;
    const first = actionPick(rowLabel, offered);
    const at = await this.d.port.pick(first.title, first.items);
    const chosen = at === undefined ? undefined : offered[at];
    if (!chosen) return;
    await this.confirmAndRun(slot, nodeId, chosen, rowLabel, row);
  }

  private async confirmAndRun(slot: number, nodeId: string, chosen: Offered, rowLabel: string, row: Row): Promise<void> {
    if (chosen.act.confirm) {
      const second = confirmPick(rowLabel, chosen.act);
      if ((await this.d.port.pick(second.title, second.items)) !== 1) return;
    }
    await this.run(slot, nodeId, chosen.index, row);
  }

  /**
   * A session's surface: the session tree's (the session node's attrs.surface, else its nearest group), else the row's `surface`
   * column; undefined when neither names one.
   */
  private surfaceFor(session: string, row: Row): string | undefined {
    return this.d.surface?.().surfaceOf?.get(session) || (row["surface"] ?? "").trim() || undefined;
  }

  /** The terminal's name of a session: `<surface> · <lane>` (the lane alone when nothing names its surface). */
  private terminalTitle(session: string, label: string, row: Row): string {
    const surface = this.surfaceFor(session, row);
    return surface ? `${surface} · ${label}` : label;
  }

  /** An inline button of a session row: open in terminal, background (close our terminal), start, stop, or open its conversation. */
  async button(slot: number, nodeId: string, token: ButtonToken): Promise<void> {
    const r = this.rowOf(slot, nodeId);
    if (!r || r.session === "" || r.stale) return;
    const { s, row, label, session, machine } = r;
    this.clearFailed(s, nodeId);
    if (token === "open-terminal") return this.click(slot, nodeId);
    if (token === "background") {
      // closing the terminal detaches; the lane keeps running in tmux
      if (await this.d.attach?.detach(session, machine)) this.d.log(`session ${session}${machine !== undefined ? ` on ${machine}` : ""}: its terminal here was closed (background): the lane keeps running`);
      this.render();
      return;
    }
    if (token === "start") {
      // never beside a conversation open in a tab here: a start would run a second process of the lane
      if (machine === undefined && this.d.tabs?.isOpen(session)) return;
      const start = offeredActs(s.placed, row, this.d.host).find((x) => x.act.id === "start");
      if (start) await this.confirmAndRun(slot, nodeId, start, label, row);
      return;
    }
    if (token === "stop") {
      const stop = isStopped(row) ? undefined : offeredActs(s.placed, row, this.d.host).find((x) => x.act.id === "stop");
      if (!stop) return;
      // always asked, whatever the act declares: one confirm that names the lane; Cancel (or dismissing it) runs nothing
      const ask = stopPick(label, stop.act);
      if ((await this.d.port.pick(ask.title, ask.items)) !== 1) return;
      // run once: a refusal (busy, held, waiting for input) shows as the act's Failed line and is never retried; the act's afterAct
      // read shows the row not started, with Start. A terminal of the session here ends by itself when the session ends
      await this.run(slot, nodeId, stop.index, row);
      return;
    }
    // another machine's conversation: a window on that machine, whose workbench takes it there; nothing of this PC's is done
    if (machine !== undefined) return this.openRemote(row, session, label, machine);
    const tabs = this.d.tabs?.available() ? this.d.tabs : undefined;
    if (!tabs || (tabs.isOpen(session) && tabs.openAt?.(session) !== "cut-off")) return;
    return this.whileOpening(session, label, () => this.openConversation(tabs, slot, nodeId, row, label, session));
  }

  private async openConversation(tabs: SessionTabs, slot: number, nodeId: string, row: Row, label: string, session: string): Promise<void> {
    // the module refuses an open while a person is attached: checked here, before anything opens (a second window included).
    // This window's own terminal is closed first; one attached elsewhere is said
    const ours = this.d.attach?.isAttached(session) ?? false;
    if (!ours && attachedOnRow(row)) {
      this.d.status?.(`${label} has a terminal attached elsewhere: detach it there first`);
      return;
    }
    if (ours && (await this.d.attach?.detach(session))) {
      this.d.log(`session ${session}: closed the attached terminal of ${session} before opening its conversation`);
      // the module sees the terminal's client go a little later, and refuses an open until then: read the rows until it no longer says attached
      if (!(await this.untilDetached(slot, nodeId))) {
        this.d.log(`session ${session}: still attached ${DETACH_LIMIT_MS / 1000} s after its terminal here closed: its conversation was not opened`);
        this.d.status?.(`${label} still has a terminal attached ${DETACH_LIMIT_MS / 1000} s after this window's closed: its conversation was not opened`);
        return;
      }
    }
    const scope = this.d.surface?.();
    const hold = scope?.held.get(session);
    await tabs.open(session, label, sessionDir(row), this.surfaceFor(session, row), hold?.state === "held" ? holdText(hold, scope?.isMe) : undefined);
  }

  /**
   * Open conversation on a session of another machine: a new window on its folder there over SSH (`vscode-remote://ssh-remote+<dest><dir>`).
   * Nothing opens without the row's destination and folder, or without the Remote - SSH extension: the person is told why. A window
   * that cannot tell (it runs remotely itself) opens, and VS Code says if Remote - SSH is missing.
   */
  private async openRemote(row: Row, session: string, label: string, machine: string): Promise<void> {
    const remote = this.d.remote;
    if (!remote) return;
    const say = (text: string): void => {
      this.d.log(`session ${label} on ${machine}: ${text}`);
      if (this.d.error) this.d.error(text);
      else this.d.status?.(text);
    };
    const dest = (row["dest"] ?? "").trim();
    const dir = sessionDir(row);
    if (!dest || !dir) return say(`Can't open ${label} on ${machine}: the session list gives no ${!dest ? "SSH destination" : "folder"} for it`);
    const ssh = remote.installed(REMOTE_SSH_EXTENSION);
    if (ssh === false) return say(`Can't open ${label} on ${machine}: the Remote - SSH extension (${REMOTE_SSH_EXTENSION}) is needed to open a window on another machine`);
    // a window that runs on another machine itself (WSL, SSH, a container) does not see the local Remote - SSH: it opens, and VS Code says if it is missing
    if (ssh === undefined) this.d.log(`session ${label} on ${machine}: this window cannot see whether ${REMOTE_SSH_EXTENSION} is installed (it runs remotely itself); opening, VS Code says if it is missing`);
    // the request first: the window there claims it at its start and opens the conversation itself (and hands it back on close)
    const unavailable: Outcome<unknown> = { ok: false, refusal: { code: OPEN_REQUEST_UNAVAILABLE, reason: "no open-request" } };
    // one request at a time: a second click while the first still waits would ask that machine twice
    const key = `${machine}\0${session}`;
    const waits = this.asking.get(key);
    if (waits) {
      this.d.log(`session ${label} on ${machine}: its conversation is being opened already`);
      // the notice may have been closed by hand: the click is answered in the status bar
      if (waits.shown) this.d.status?.(waits.text);
      return;
    }
    // short, the wait first: VS Code cuts a notice after about 60 characters
    const wait = { text: `Waiting for the cockpit to open ${label} on ${machine}`, shown: false };
    this.asking.set(key, wait);
    let asked: Outcome<unknown>;
    try {
      asked = this.d.openRequest ? await this.waitShown(`${label} on ${machine}`, wait, this.d.openRequest(session, machine)).catch((e: unknown): Outcome<unknown> => ({ ok: false, refusal: { code: "error", reason: e instanceof Error ? e.message : String(e) } })) : unavailable;
    } finally {
      this.asking.delete(key);
    }
    if (!asked.ok && asked.refusal.code !== OPEN_REQUEST_UNAVAILABLE) return say(`Can't open ${label} on ${machine}: ${asked.refusal.reason}`);
    if (!asked.ok) {
      // an older cockpit: the window still opens, as a full workbench; its person opens the conversation there
      const text = `${label} on ${machine}: this cockpit cannot ask ${machine} to open the conversation (no session.open-request): the window opens as a full workbench; open the conversation there by hand`;
      this.d.log(`session ${text}`);
      this.d.status?.(text);
    } else this.d.log(`session ${label} on ${machine}: asked ${machine} to open its conversation in the next window on ${dir}`);
    this.d.log(`session ${label} on ${machine}: opening a new window on ${remoteFolderUri(dest, dir)}`);
    await remote.open(remoteAuthority(dest), dir);
  }

  /** the sessions of other machines whose open request has no answer yet */
  private readonly asking = new Map<string, { readonly text: string; shown: boolean }>();

  /** The answer of an open request; from REMOTE_WAIT_MS on, the person sees what the window waits for (the cockpit can be busy, a git pull that hangs). */
  private async waitShown<T>(what: string, wait: { readonly text: string; shown: boolean }, answer: Promise<T>): Promise<T> {
    const now = (): number => this.d.now?.() ?? Date.now();
    const from = now();
    let notice: { close(): void } | undefined;
    const slow = this.clock.setTimeout(() => {
      this.d.log(`session ${what}: no answer to the open request yet (${REMOTE_WAIT_MS / 1000} s)`);
      wait.shown = true;
      if (this.d.waitNotice) notice = this.d.waitNotice(wait.text);
      else this.d.status?.(wait.text);
    }, REMOTE_WAIT_MS);
    try {
      return await answer;
    } finally {
      this.clock.clearTimeout(slow);
      notice?.close();
      const ms = now() - from;
      if (ms >= REMOTE_WAIT_MS) this.d.log(`session ${what}: the open request took ${Math.round(ms / 1000)} s`);
    }
  }

  /** A session's row in the session trees as last read (the module's answer); undefined when no session tree shows it. Never another machine's. */
  sessionRow(session: string): Row | undefined {
    for (const s of this.slots) {
      const col = s?.placed.tree.bySurface;
      if (!col || !s.built) continue;
      for (const row of s.built.rows.values()) if ((row[col] ?? "") === session && remoteMachine(row) === undefined) return row;
    }
    return undefined;
  }

  /** Open a lane's terminal by its name (its session or its row's label), as a click on its row: false when no session row names it. */
  async openLane(lane: string): Promise<boolean> {
    const at = this.laneRow(lane);
    if (!at) return false;
    const r = this.rowOf(at.slot, at.id);
    if (r && r.session !== "" && !(r.machine === undefined && this.d.tabs?.isOpen(r.session)) && !this.d.attach?.available()) {
      // nothing would open: said, never silent
      this.d.log(`lane ${lane}: this cockpit offers no session attach: no terminal opened`);
      this.d.status?.(`${r.label}: this cockpit offers no session attach`);
      return true;
    }
    await this.click(at.slot, at.id);
    return true;
  }

  /** A lane's state as its Sessions row says (the module's state column): undefined when no row names it or the row has no state. */
  stateOfLane(lane: string): "running" | "not-started" | undefined {
    const at = this.laneRow(lane);
    const row = at ? this.slots[at.slot]?.built?.rows.get(at.id) : undefined;
    const st = row ? stateOf(row) : "";
    // a conversation open in a tab here runs, whatever the module's word (as its row says)
    if (at && this.tabHereOf(at.slot, at.id)) return "running";
    return st === "" ? undefined : st === "stopped" ? "not-started" : "running";
  }

  /** Whether the lane's Sessions row offers Start (its row's Start button). */
  canStartLane(lane: string): boolean {
    const at = this.laneRow(lane);
    const s = at ? this.slots[at.slot] : undefined;
    const row = at ? s?.built?.rows.get(at.id) : undefined;
    if (!s || !row || !isStopped(row) || (at && this.tabHereOf(at.slot, at.id))) return false;
    return offeredActs(s.placed, row, this.d.host).some((x) => x.act.id === "start");
  }

  /** The lane's Sessions row's Start, as its button (confirmed when the act asks): false when no row names the lane. */
  async startLane(lane: string): Promise<boolean> {
    const at = this.laneRow(lane);
    if (!at) return false;
    await this.button(at.slot, at.id, "start");
    return true;
  }

  /** Whether this row's conversation is open in a tab here (never another machine's). */
  private tabHereOf(slot: number, nodeId: string): boolean {
    const r = this.rowOf(slot, nodeId);
    return !!r && r.session !== "" && r.machine === undefined && (this.d.tabs?.isOpen(r.session) ?? false);
  }

  /** Whether a Sessions row names this lane (its session or its label): what openLane would click. */
  hasLane(lane: string): boolean {
    return this.laneRow(lane) !== undefined;
  }

  /** The row that names the lane: this PC's first, another machine's only when no row of this PC names it. */
  private laneRow(lane: string): { slot: number; id: string } | undefined {
    let other: { slot: number; id: string } | undefined;
    for (let i = 0; i < this.slots.length; i++) {
      const s = this.slots[i];
      if (!s?.placed.tree.bySurface || !s.built) continue;
      for (const [id, row] of s.built.rows) {
        if ((row[s.placed.tree.bySurface] ?? "") !== lane && (row[s.placed.tree.label] ?? "") !== lane) continue;
        if (remoteMachine(row) === undefined) return { slot: i, id };
        other ??= { slot: i, id };
      }
    }
    return other;
  }

  /** Read the slot's rows every DETACH_POLL_MS until its row no longer says attached (or is gone): false after DETACH_LIMIT_MS. */
  private async untilDetached(slot: number, nodeId: string): Promise<boolean> {
    const wait = this.d.wait ?? ((ms: number) => new Promise<void>((r) => void this.clock.setTimeout(r, ms)));
    for (let waited = 0; ; waited += DETACH_POLL_MS) {
      await this.refresh(slot);
      const row = this.slots[slot]?.built?.rows.get(nodeId);
      if (!row || !attachedOnRow(row)) return true;
      if (waited >= DETACH_LIMIT_MS) return false;
      await wait(DETACH_POLL_MS);
    }
  }

  /**
   * A click (or Enter) on a session row: its tab when it is open in one here; else its terminal (the one attached here, or a new one
   * running the module's attach line). A stopped session is never started: the status bar says there is nothing to attach.
   */
  async click(slot: number, nodeId: string): Promise<void> {
    const r = this.rowOf(slot, nodeId);
    if (!r || r.session === "" || r.stale) return;
    const { row, label, session, machine } = r;
    if (machine !== undefined) {
      // another machine's session: the module's attach does the ssh; nothing of this PC's tabs or takes is read for it
      if (!this.d.attach?.available() || isStopped(row)) return;
      await this.d.attach.attach(session, label, `${this.terminalTitle(session, label, row)} @${machine}`, machine);
      this.render();
      return;
    }
    const at = this.d.tabs?.isOpen(session) ? (this.d.tabs.openAt?.(session) ?? "here") : undefined;
    if (at !== undefined && at !== "cut-off") {
      if (!this.d.tabs?.focus(session)) this.d.status?.(at === "elsewhere" ? `${label} is ${OPEN_ELSEWHERE}.` : `${label} is open in a tab here`);
      return;
    }
    const attach = this.d.attach;
    if (!attach?.available()) return;
    // the conversation's window lost its connection: ended first when idle, else nothing opens
    if (at === "cut-off")
      return this.whileOpening(session, label, async () => {
        if (await this.d.tabs?.freeCutOff?.(session, label)) await attach.attach(session, label, this.terminalTitle(session, label, row));
      });
    // a lane that is not started has no click (its row has no command); a click that comes anyway starts nothing
    if (isStopped(row)) {
      this.d.log(`session ${session}: ${label} is stopped: nothing to open`);
      this.d.status?.(`${label} is stopped: nothing to open`);
      return;
    }
    // a conversation a closed window left holds the session (its tmux session is gone): ended first when idle, else nothing opens.
    // A session the list says is taken is open as a conversation (no tmux session): never attached blindly
    const scope = this.d.surface?.();
    const hold = scope?.held.get(session);
    const taken = hold?.state === "held" ? holdText(hold, scope?.isMe) : undefined;
    return this.whileOpening(session, label, async () => {
      if (!attach.isAttached(session) && this.d.tabs?.freeLeft && !(await this.d.tabs.freeLeft(session, label, taken))) return;
      await attach.attach(session, label, this.terminalTitle(session, label, row));
    });
  }

  /** Run one act on a row now (the person has chosen, and confirmed when it asks). */
  private async run(slot: number, nodeId: string, act: number, row: Row): Promise<void> {
    const s = this.slots[slot];
    const decl = s?.placed.acts[act];
    const hb = this.d.host;
    if (!s || !decl || !hb) return;
    const k = `${nodeId}|${act}`;
    const at = this.now();
    const cur = s.states.get(k);
    // a new act on the row replaces what an earlier act left
    for (const other of [...s.states.keys()]) if (other.startsWith(`${nodeId}|`) && other !== k && s.states.get(other)?.phase !== "running") s.states.delete(other);
    if (cur && cur.until > at && cur.phase === "running") return;
    // the host checks `when` again on the row as it is now: if it no longer holds, nothing runs and the row says so
    const now = s.built?.rows.get(nodeId);
    if (!now || !whenAllows(decl, now)) {
      s.states.set(k, { phase: "failed", text: `Failed · ${decl.label} is no longer offered on this row`, until: Number.MAX_SAFE_INTEGER, row: JSON.stringify(now ?? null) });
      this.render();
      return;
    }
    const started = at;
    s.states.set(k, { phase: "running", text: "Running · 0 s", until: Number.MAX_SAFE_INTEGER });
    this.render();
    this.ticking(slot, k, started);
    let result: NodeState & { until: number };
    // Failed stays until a read shows a change for the row, or an act on the row is chosen again (never just a few seconds:
    // a failure that vanished is a failure missed); Done keeps its 8 s
    const failed = (text: string): NodeState & { until: number } => ({ phase: "failed", text, until: Number.MAX_SAFE_INTEGER, row: JSON.stringify(row) });
    try {
      const r = await performHostAct(hb, decl, row);
      if ("refused" in r) result = failed(`Failed · ${r.refused}`);
      else if (r.kind === "terminal") result = { phase: "done", text: r.terminal === "opened" ? "Opened a terminal" : "Showed the terminal", until: this.now() + OUTCOME_MS };
      else {
        this.d.log(`host act ${decl.package}/${decl.id}: ${r.ok ? "done" : "failed"}: ${r.line} (${r.command})`);
        result = r.ok ? { phase: "done", text: `Done${r.line ? ` · ${r.line}` : ""}`, until: this.now() + OUTCOME_MS } : failed(`Failed · ${r.line}`);
      }
    } catch (e) {
      result = failed(`Failed · ${e instanceof Error ? e.message : String(e)}`);
    }
    s.states.set(k, result);
    this.render();
    this.clock.setTimeout(() => this.settle(slot), OUTCOME_MS + 1);
    // the acts of this package that read afterAct: its sources are read again
    if (decl.kind === "plain") hb.sources?.trigger("afterAct", decl.package);
  }

  /** "Running · n s" counts while the act runs. */
  private ticking(slot: number, k: string, started: number): void {
    const step = () => {
      const st = this.slots[slot]?.states.get(k);
      if (!st || st.phase !== "running") return;
      const s = this.slots[slot] as Slot;
      s.states.set(k, { phase: "running", text: `Running · ${Math.floor((this.now() - started) / 1000)} s`, until: st.until });
      this.render();
      this.clock.setTimeout(step, 1000);
    };
    this.clock.setTimeout(step, 1000);
  }

  /** Expired confirm and outcome states leave the descriptions. */
  private settle(slot: number): void {
    const s = this.slots[slot];
    if (!s) return;
    for (const [k, v] of s.states) if (v.until <= this.now()) s.states.delete(k);
    this.render();
  }

  dispose(): void {
    for (const s of this.slots) s?.watch?.dispose();
    this.slots = Array.from({ length: SLOT_COUNT }, () => undefined);
  }
}
