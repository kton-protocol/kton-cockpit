// The VS Code adapter: implements UiHost and activates the workbench. Kept thin; the behaviour is in
// src/ui/controller.ts and tested without VS Code. Ids live under `ktonWorkbench.` so the recorder
// extension (its own `kton.` commands and `kton` view container) can run beside it.

import { OpenedRefs, type RefPickItem } from "./ui/refs.js";
import { viewerStoreOf } from "./ui/viewer-store.js";
import { attachState, endIfMarked, endOwnAttach, ownRecordKept, parentOf, processState, startOf, type ProcessState } from "./sessions/end-process.js";
import { findReconnected } from "./sessions/reconnect.js";
import { AnswerPresence, heartbeatPath, oldWindowText, OpenTabs } from "./sessions/open-tabs.js";
import { AwayMark, claimEnd, endedChat, EndedChats, EndedGuard, endsAtStart, liveAgainText, pruneMarks, tellEnded, WaitsForMessage, windowAway, type EndedChat, type KeptEnds, type RanHere } from "./sessions/window-marks.js";
import { tabShellArgs, writePass } from "./sessions/tab-shell.js";
import { CHAT_POLL_MS, endLateChat, linuxProcs, ownChats, realTicks, resumedId, resumes, runsElsewhere, watchChat } from "./sessions/chat-tab.js";
import { NO_ANSWER, awaitHandedChat, chatViewTypes, chatWindow, handoffFiles, LateHandoffs, openChatWhenReady, releasedSince, within, settingsReader, WindowSettings } from "./sessions/chat-handoff.js";
import { CHAT_WINDOW_LATE_LOG, CHAT_WINDOW_LOG, closeRestoredChats, cockpitConfigFound, endedWindow, quietWindow, refusedWindow, workbenchAtStart, workbenchAtWaitEnd, type QuietBy, type QuietWindow } from "./sessions/chat-window.js";

/**
 * The agent extension's chat (settings kton.sessions.chat.*): its command that opens a chat on a conversation id, the extension
 * (when set, it must be installed) and a text in its chat tabs' view type. Undefined when no command is set: the terminal tab.
 */
function chatSettings(): { extension: string; open: string; viewType: string; settleMs: number } | undefined {
  const s = windowSettings.now().chat;
  return s.open && (!s.extension || vscode.extensions.getExtension(s.extension)) ? s : undefined;
}
/** This window's cockpit and chat settings: its own, the opening window's carried ones where it sets none, else the package defaults. */
const windowSettings = new WindowSettings((section) => settingsReader(vscode.workspace.getConfiguration(section)));
/** The hand-off files for a second window, in the global storage every window of the user shares. */
function chatHandoffs(ctx: vscode.ExtensionContext): import("./sessions/chat-handoff.js").HandoffFiles {
  return handoffFiles(join(ctx.globalStorageUri.fsPath, "chat-handoff"));
}
/** The view types of that extension's chat tabs: as set, else as the extension declares them. */
function chatTypes(cs: { readonly extension: string; readonly viewType: string } | undefined): string[] {
  if (!cs) return [];
  const manifest = cs.extension ? (vscode.extensions.getExtension(cs.extension)?.packageJSON as { activationEvents?: unknown } | undefined) : undefined;
  return chatViewTypes(cs.viewType, manifest?.activationEvents);
}
/** A tab of that extension's chat (a webview tab whose view type has one of the texts). */
function isChatTab(t: vscode.Tab, types: readonly string[]): boolean {
  const input = t.input;
  return input instanceof vscode.TabInputWebview && types.some((x) => input.viewType.includes(x));
}
// what the person opened lives as long as the extension: a rebuild of the workbench (a settings change) gets it again; never written to disk
const openedRefs = new OpenedRefs();
import { lateNotice } from "./transport/late.js";
import { SupportWriter, withProblems } from "./support/view-now.js";
import { GUARD_MODES, type GuardMode } from "./composition/area.js";
import { AskGate, gated, gatedBackground } from "./transport/gate.js";
import { StartLog } from "./transport/start-log.js";
import { CachedRead, readStartupKey, settleDoctor } from "./startup-cache.js";
import { indexStatusText } from "./ui/index-status.js";
import * as vscode from "vscode";
import { VsHostActions } from "./host-actions-vscode.js";
import { HOST_CONFIG_PATH, parseHostConfig, sessionHomeEnv, type HostConfig } from "./host-actions.js";
import { fireRedraw, VsSideBar } from "./side-bar-vscode.js";
import { randomBytes } from "node:crypto";
import { existsSync, readFileSync, rmSync } from "node:fs";
import { hostname, tmpdir } from "node:os";
import { activationRecords, HEARTBEAT_MS } from "./sessions/record-file.js";
import { attachShell } from "./sessions/attach.js";
import { eventsLog } from "./sessions/events-log.js";
import { linuxProc, sampleTree } from "./sessions/activity.js";
import { StatusLine, type StatusOptions } from "./ui/status-line.js";
import { runStatus, statusArgv, statusRun, statusText, type StatusCockpit } from "./sessions/status-command.js";
const STATUS_SCHEME = "kton-status";
import { execFile } from "node:child_process";
import { join } from "node:path";
import { inside, writeTree } from "./packages/store.js";
import { applyLanguage, showOptions, signedUri } from "./ui/signed.js";
import { existsInAnyFolder } from "./ui/commits.js";
import { approvalStaleness, changesBetween, commitFact, recentCommits, headCommit, textAtCommit, readAtCommit, reviewedState, sourceUri, SRC_SCHEME, targetOf, type SourceTarget } from "./ui/sources.js";
import { ART_SCHEME, artifactOf, artifactUri, readArtifact, showAs, THUMB_MAX_BYTES, type ArtifactTarget } from "./ui/artifacts.js";

const artifactsDir = (): string => vscode.workspace.getConfiguration("kton").get<string>("artifacts.dir") ?? "";
const sourcesDir = (): string => vscode.workspace.getConfiguration("kton").get<string>("sources.dir") ?? "";
/** kton.sources.aliases: a data repository name → its mirror folder's name, where the two differ */
const sourceAliases = (): Record<string, string> => {
  const a = vscode.workspace.getConfiguration("kton").get<Record<string, unknown>>("sources.aliases") ?? {};
  return Object.fromEntries(Object.entries(a).filter((e): e is [string, string] => typeof e[1] === "string"));
};

/** Run artifacts, read-only: every read checks the bytes against the hash the URI carries (from the claim). */
class ArtifactFs implements vscode.FileSystemProvider {
  private readonly emitter = new vscode.EventEmitter<vscode.FileChangeEvent[]>();
  readonly onDidChangeFile = this.emitter.event;
  private async bytes(uri: vscode.Uri): Promise<Uint8Array> {
    const t = artifactOf({ path: uri.path, query: uri.query });
    if (typeof t === "string") throw vscode.FileSystemError.FileNotFound(`not shown: ${t}`);
    const r = await readArtifact(artifactsDir(), t);
    if (!("bytes" in r)) throw vscode.FileSystemError.NoPermissions(r.why);
    return r.bytes;
  }
  async stat(uri: vscode.Uri): Promise<vscode.FileStat> {
    const b = await this.bytes(uri);
    return { type: vscode.FileType.File, ctime: 0, mtime: 0, size: b.byteLength, permissions: vscode.FilePermission.Readonly };
  }
  readFile(uri: vscode.Uri): Promise<Uint8Array> {
    return this.bytes(uri);
  }
  watch(): vscode.Disposable {
    return new vscode.Disposable(() => undefined);
  }
  readDirectory(): never {
    throw vscode.FileSystemError.NoPermissions("read-only");
  }
  createDirectory(): never {
    throw vscode.FileSystemError.NoPermissions("read-only");
  }
  writeFile(): never {
    throw vscode.FileSystemError.NoPermissions("read-only");
  }
  delete(): never {
    throw vscode.FileSystemError.NoPermissions("read-only");
  }
  rename(): never {
    throw vscode.FileSystemError.NoPermissions("read-only");
  }
}

const STALE_TITLE = " (stale: the last poll failed)";
import { compositionPage, leafPage, restoredKey } from "./composition/page.js";
import { loadVendored } from "./packages/vendored.js";
import { loadBuiltin } from "./composition/qm-area.js";
import { startMermaidServer } from "./composition/mermaid-server.js";
import type { Subject } from "./composition/slots.js";
import type { LeafViewer, LoadedViewer, MirrorPackage, ViewerTree } from "./packages/model.js";
import { CliTransport } from "./transport/cli.js";
import { claimAtStart, openClaimed } from "./sessions/open-request.js";
import { idlePolicy } from "./poll.js";
import { StdioTransport } from "./transport/stdio.js";
import { claimKeyId, readIdentityHint, type WindowIdentity, personNameOf } from "./identity.js";
import type { DoctorReport, TemplateInfo } from "./transport/port.js";
import { loadQueries } from "./ui/queries.js";
import { TreeSurfaces } from "./ui/surfaces.js";
import { CMD, DEFAULT_CONFIG, Workbench } from "./ui/controller.js";
import { isRemovedTrace, isTrace, TraceReader } from "./trace/reader.js";
import type { EvidenceItem, EvidencePick } from "./ui/evidence.js";
import { traceTitle, tracePage } from "./trace/view.js";
import { assertionsOf } from "./trace/assertions.js";
import { artifactImagePage, signDialogPage } from "./ui/pages.js";
import { workbenchCommands } from "./ui/commands.js";
import { isKeyId } from "./ui/archive.js";
import type { ProblemsList, StatusId, TreeNode, UiHost, ViewId } from "./ui/host.js";
import { TreeRedraw } from "./ui/redraw-guard.js";

class Tree implements vscode.TreeDataProvider<TreeNode> {
  private readonly redraw = new TreeRedraw();
  private readonly changed = new vscode.EventEmitter<TreeNode | TreeNode[] | undefined>();
  readonly onDidChangeTreeData = this.changed.event;
  set(nodes: readonly TreeNode[]): void {
    // a refresh redraws only what changed (src/ui/redraw-guard.ts): a redraw between mouse-down and mouse-up loses the click
    fireRedraw(this.changed, this.redraw.set(nodes));
  }
  getChildren(n?: TreeNode): TreeNode[] {
    return this.redraw.children(n);
  }
  getTreeItem(el: TreeNode): vscode.TreeItem {
    const n = this.redraw.node(el);
    const it = new vscode.TreeItem(n.label, n.children && n.children.length ? (n.collapsed ? vscode.TreeItemCollapsibleState.Collapsed : vscode.TreeItemCollapsibleState.Expanded) : vscode.TreeItemCollapsibleState.None);
    it.id = n.id;
    if (n.description !== undefined) it.description = n.description;
    if (n.tooltip !== undefined) it.tooltip = n.tooltip;
    if (n.contextValue !== undefined) it.contextValue = n.contextValue;
    if (n.accessibilityLabel !== undefined) it.accessibilityInformation = { label: n.accessibilityLabel };
    if (n.icon) it.iconPath = new vscode.ThemeIcon(n.icon);
    if (n.disabled) {
      it.description = n.description ?? "disabled";
      it.iconPath = new vscode.ThemeIcon("circle-slash");
    } else if (n.command) {
      it.command = { command: n.command.id, title: n.label, arguments: [...n.command.args] };
    }
    return it;
  }
}

/** The scheme of a declaration shown read-only. */
const DECL_SCHEME = "kton-decl";
const SIGNED_SCHEME = "kton-signed";

/** the tab type of a package's view: the one type a window reload brings back (package.json's onWebviewPanel) */
const VIEW_TAB = "ktonWorkbench.view";

class VsHost implements UiHost {
  reviewedState(repo: string, head: string, reviewOf: (sha: string) => string | undefined, base?: string) {
    return reviewedState(sourcesDir(), repo, head, reviewOf, sourceAliases(), 50, base);
  }
  changesBetween(repo: string, from: string, to: string, path: string) {
    return changesBetween(sourcesDir(), repo, from, to, path, sourceAliases());
  }
  sourceHead(repo: string) {
    return headCommit(sourcesDir(), repo, sourceAliases());
  }
  sourceText(repo: string, commit: string, path: string) {
    return textAtCommit(sourcesDir(), repo, commit, path, sourceAliases());
  }
  approvalStaleness(repo: string, approved: string, head: string, paths: readonly string[]) {
    return approvalStaleness(sourcesDir(), repo, approved, head, paths, sourceAliases());
  }
  /** Declarations shown read-only (scheme kton-decl): the text by its path, as the shell checked and loaded it. */
  readonly texts = new Map<string, string>();
  async openText(title: string, text: string, language: string): Promise<string> {
    const path = `/${title.replace(/[^A-Za-z0-9._\/@-]/g, "_")}`;
    this.texts.set(path, text);
    const doc = await vscode.workspace.openTextDocument(vscode.Uri.from({ scheme: DECL_SCHEME, path }));
    await vscode.languages.setTextDocumentLanguage(doc, language).then(undefined, () => undefined);
    await vscode.window.showTextDocument(doc, { preview: true, viewColumn: vscode.ViewColumn.Beside, preserveFocus: true });
    return `Opened ${title} (read-only)`;
  }
  /** The verified bytes of signed versions, by hash: what the kton-signed documents show. Never written, never the working file. */
  readonly signedBytes = new Map<string, Buffer>();
  get repoRoot(): string | undefined {
    return vscode.workspace.workspaceFolders?.[0]?.uri.fsPath;
  }
  private signedUriOf(name: string, hex: string, bytes: Buffer): vscode.Uri {
    this.signedBytes.set(hex, bytes);
    const u = signedUri(name, hex);
    return vscode.Uri.from({ scheme: SIGNED_SCHEME, path: u.path, query: u.query });
  }
  async openSigned(a: { title: string; name: string; hex: string; bytes: Buffer; beside: boolean }): Promise<string> {
    const opened = await vscode.workspace.openTextDocument(this.signedUriOf(a.title, a.hex, a.bytes)); // the tab shows the path's last segment: the title
    const doc = await applyLanguage(opened, a.name, vscode.extensions.all, (d, id) => vscode.languages.setTextDocumentLanguage(d, id)); // highlighting by the original file name
    await vscode.window.showTextDocument(doc, showOptions(a.beside, vscode.ViewColumn)); // beside only when the Claim page is wide enough; it is never replaced
    return `Opened ${a.title} (read-only)`;
  }
  async compareSigned(a: { title: string; name: string; hex: string; bytes: Buffer; working: string; beside: boolean }): Promise<string> {
    const left = this.signedUriOf(a.title, a.hex, a.bytes);
    const shown = await applyLanguage(await vscode.workspace.openTextDocument(left), a.name, vscode.extensions.all, (d, id) => vscode.languages.setTextDocumentLanguage(d, id));
    await vscode.commands.executeCommand("vscode.diff", shown.uri, vscode.Uri.file(a.working), a.title, showOptions(a.beside, vscode.ViewColumn));
    return `Opened ${a.title}`;
  }
  async openSource(t: SourceTarget): Promise<string> {
    const r = await readAtCommit(sourcesDir(), t, sourceAliases());
    if (!("bytes" in r)) return r.why;
    const u = sourceUri(t);
    const doc = await vscode.workspace.openTextDocument(vscode.Uri.from({ scheme: SRC_SCHEME, path: u.path, query: u.query, fragment: u.fragment }));
    const line = Math.max(0, (t.line ?? 1) - 1);
    // beside the view, without taking the focus: the decision view stays open (its session's looked-at list)
    await vscode.window.showTextDocument(doc, { preview: true, viewColumn: vscode.ViewColumn.Beside, preserveFocus: true, selection: new vscode.Range(line, 0, line, 0) });
    if (t.diff) return `Opened the change of ${t.repo} ${t.commit.slice(0, 12)}${t.path ? ` to ${t.path}` : ""} (read-only)`;
    return `Opened ${t.repo}:${t.path}${t.line ? `#L${t.line}` : ""} at ${t.commit.slice(0, 12)} (read-only)`;
  }
  /** A thumbnail: the artifact's bytes as a data URL, only after they hash to its sha256, and only up to THUMB_MAX_BYTES. */
  async artifactThumb(t: ArtifactTarget): Promise<string | undefined> {
    if (!artifactsDir()) return undefined;
    const r = await readArtifact(artifactsDir(), t);
    if (!("bytes" in r) || r.bytes.byteLength > THUMB_MAX_BYTES || !/^image\/(png|jpeg|gif|webp)$/.test(t.mediaType ?? "")) return undefined;
    return `data:${t.mediaType};base64,${r.bytes.toString("base64")}`;
  }
  private readonly traces = new TraceReader();
  /** A trace: the calls it made, in its own editor tab (reused for the same trace); a removed one only says so. */
  private async openTrace(t: ArtifactTarget): Promise<string> {
    const r = await this.traces.read(artifactsDir(), t);
    if (!("trace" in r)) {
      this.out.appendLine(`trace not shown: ${r.why}`);
      return r.why;
    }
    const key = `trace:${t.sha256}`;
    // the page asks for the frame of the selected call; only that jpeg is read, checked, and sent as a data URL
    const onMessage = (m: unknown): void => {
      const msg = m as { kind?: unknown; index?: unknown; selector?: unknown };
      if (msg?.kind === "follow" && typeof msg.selector === "string" && msg.selector.length <= 500) {
        void this.panels.get(key)?.webview.postMessage({ kind: "element", input: msg.selector, ...r.source.follow(msg.selector) });
        return;
      }
      if (msg?.kind !== "frame" || typeof msg.index !== "number" || !Number.isInteger(msg.index)) return;
      void this.panels.get(key)?.webview.postMessage({ kind: "frame", index: msg.index, ...r.source.frame(msg.index) });
    };
    // the assertions record and the mapping: artifacts of this run, each read hash-checked against its claim
    const text = async (ref: { name: string; sha256: string } | undefined): Promise<string | undefined> => {
      if (!ref) return undefined;
      const f = await readArtifact(artifactsDir(), { run: t.run, name: ref.name, sha256: ref.sha256 });
      if (!("bytes" in f)) {
        this.out.appendLine(`trace assertions not used: ${f.why}`);
        return undefined;
      }
      return f.bytes.toString("utf8");
    };
    const marks = await assertionsOf(await text(t.assertions), t.mapping ? await text(t.mapping) : undefined, !!t.mapping, r.trace, t);
    this.showPanel(key, traceTitle(t.test, t.sha256, t.unit), tracePage(t.test, r.trace, randomBytes(16).toString("base64"), t.unit, marks), onMessage, true, vscode.ViewColumn.Beside);
    return `Opened the trace of ${t.test ?? t.run} (${r.trace.calls.length} calls, hash checked)`;
  }
  /** A run artifact: checked against its sha256 before anything is shown; an image in the preview, text read-only. */
  async openArtifact(t: ArtifactTarget): Promise<string> {
    if (isRemovedTrace(t) || isTrace(t)) return this.openTrace(t);
    const r = await readArtifact(artifactsDir(), t);
    if (!("bytes" in r)) {
      this.out.appendLine(`run artifact not shown: ${r.why}`);
      return r.why;
    }
    const u = artifactUri(t);
    const uri = vscode.Uri.from({ scheme: ART_SCHEME, path: u.path, query: u.query });
    const what = `${t.run}/${t.name} (${t.sha256.slice(0, 19)}…, ${r.bytes.byteLength} bytes, hash checked)`;
    const how = showAs(t);
    if (how === "image") {
      this.showPanel(`artifact:${t.sha256}`, t.name.split("/").pop() ?? t.name, artifactImagePage(`${t.run}: ${t.name.split("/").pop() ?? t.name}`, what, t.mediaType ?? "image/png", r.bytes.toString("base64"), randomBytes(16).toString("base64")), undefined, true, vscode.ViewColumn.Beside);
      return `Opened ${what}`;
    }
    if (how === "text") {
      const doc = await vscode.workspace.openTextDocument(uri);
      await vscode.window.showTextDocument(doc, { preview: true, viewColumn: vscode.ViewColumn.Beside, preserveFocus: true });
      return `Opened ${what}`;
    }
    // a trace or a video: no viewer here; its hash and size, and where a trace viewer can open it
    const text = `Shown ${what}: open it with the Playwright trace viewer (npx playwright show-trace <file>) from ${artifactsDir()}/${t.run}/${t.name}`;
    void vscode.window.showInformationMessage(text);
    return text;
  }
  private readonly status = new Map<StatusId, vscode.StatusBarItem>();
  private readonly panels = new Map<string, vscode.WebviewPanel>();
  /** The latest handler per panel: a rebuilt workbench (changed setting) takes over open panels. */
  private readonly handlers = new Map<string, (msg: unknown) => void>();
  readonly trees: Record<ViewId, Tree> = { home: new Tree(), inbox: new Tree(), decisions: new Tree(), archive: new Tree() };
  /** Home, Inbox and Decisions, once created (the Decisions view shows a count badge; a quiet window shows its line in each) */
  readonly views = new Map<ViewId, vscode.TreeView<TreeNode>>();
  readonly out = vscode.window.createOutputChannel("kton cockpit workbench");
  /** host@1: the window's host-action config and what runs a line it maps */
  readonly hostActions = new VsHostActions((l) => this.out.appendLine(`${new Date().toISOString()} ${l}`));
  /** the side-bar trees of placed compositions (six slot views in the kton workbench container) */
  sideBar!: VsSideBar;

  /** The window's ask queue on screen: a status bar item and the views' banner, refreshed each second while it builds. */
  private indexTimer: ReturnType<typeof setInterval> | undefined;
  private indexGate: AskGate | undefined;
  watchIndex(gate: AskGate): void {
    if (this.quietAs) return;
    this.indexGate = gate;
    gate.onChange(() => this.showIndex());
    if (!this.indexTimer) {
      this.indexTimer = setInterval(() => this.showIndex(true), 2000);
      this.ctx.subscriptions.push({ dispose: () => this.indexTimer && clearInterval(this.indexTimer) });
    }
    this.showIndex();
  }
  private lastIndexText = "";
  private showIndex(tick = false): void {
    const g = this.indexGate;
    if (!g) return;
    const st = g.state();
    const t = indexStatusText(st, Date.now());
    const s = this.status.get("index");
    if (s) {
      if (t) {
        s.text = t.text;
        s.tooltip = t.tooltip;
        s.show();
      } else s.hide();
    }
    // the views: on a change, and each tick while something waits (a panel opened since gets it too)
    const text = JSON.stringify(st);
    if (!tick || st.buildingSince !== undefined || st.queued > 0 || text !== this.lastIndexText) {
      this.lastIndexText = text;
      for (const p of this.panels.values()) void p.webview.postMessage({ type: "kton-workbench:index", state: st });
    }
  }

  /** the Mermaid frame's URL as the webview reaches it (asExternalUri of 127.0.0.1), once the server runs */
  mermaidFrame: string | undefined;
  /** per-window view state (CompositionUi.memo): VS Code's workspace state of this window, never a registry */
  readonly memo = {
    get: (key: string): unknown => this.ctx.workspaceState.get(key),
    set: (key: string, value: unknown): void => void this.ctx.workspaceState.update(key, value),
  };
  /** the support file (kton.support.viewFile): the active composition panel's view, debounced; empty setting: none */
  private readonly supportWriter = new SupportWriter(() => vscode.workspace.getConfiguration("kton").get<string>("support.viewFile") ?? "");
  private readonly supportBuild = new Map<string, () => Record<string, unknown>>();
  private supportActive = "";
  support(key: string, build: () => Record<string, unknown>): void {
    this.supportBuild.set(key, build);
    if (!this.supportActive || this.supportActive === key) {
      this.supportActive = key;
      this.supportWriter.changed(() => withProblems(build(), this.problemsNow));
    }
  }
  /** the window's visible problems: they go into the support file with whatever view is in front */
  private problemsNow: { count: number; items: Array<{ kind: string; where: string; message: string }> } = { count: 0, items: [] };
  setProblems(v: { count: number; items: Array<{ kind: string; where: string; message: string }> }): void {
    this.problemsNow = { count: v.count, items: [...v.items] };
    const b = this.supportBuild.get(this.supportActive);
    this.supportWriter.changed(() => withProblems(b?.(), this.problemsNow));
  }
  constructor(private readonly ctx: vscode.ExtensionContext) {
    const order: StatusId[] = ["surface", "identity", "mode", "decisions", "poll", "jobs", "index", "slots", "transport", "warning", "problems"];
    order.forEach((id, i) => {
      const s = vscode.window.createStatusBarItem(`ktonWorkbench.${id}`, vscode.StatusBarAlignment.Left, 100 - i);
      s.name = `kton workbench ${id}`;
      ctx.subscriptions.push(s);
      this.status.set(id, s);
    });
    this.quietItem = vscode.window.createStatusBarItem("ktonWorkbench.conversation", vscode.StatusBarAlignment.Left, 101);
    this.quietItem.name = "kton workbench conversation";
    ctx.subscriptions.push(this.out, this.hostActions, this.quietItem);
  }
  /**
   * A conversation window (opened by Open conversation: its opening marker or its hand-off) is quiet: every workbench status
   * item hidden and one item saying what the window is for, each workbench view one line instead of its contents (no buttons:
   * kton.quiet), no badge, no panel, and no toast, status or tree from work still in flight (the guards below). The hand-off's
   * own notices (a refused open, a chat that did not resume) still show.
   */
  private quietAs: QuietWindow | undefined;
  private quietFor: string | undefined;
  private readonly quietItem: vscode.StatusBarItem;
  get quiet(): boolean {
    return this.quietAs !== undefined;
  }
  beQuiet(session: string): void {
    this.quietAs = quietWindow(session);
    this.quietFor = session;
    this.indexGate = undefined;
    this.statusLine.set("");
    for (const t of Object.values(this.trees)) t.set([]);
    for (const p of [...this.panels.values()]) p.dispose();
    this.applyQuiet();
  }
  /** the conversation this window was opened for did not open: quiet still, and it says so */
  quietRefused(session: string, why: string): void {
    this.quietAs = refusedWindow(session, why);
    this.applyQuiet();
    const types = chatTypes(chatSettings());
    if (types.length)
      void closeRestoredChats<vscode.Tab>(session, {
        tabs: () => vscode.window.tabGroups.all.flatMap((g) => g.tabs.filter((t) => isChatTab(t, types))),
        close: (tabs) => vscode.window.tabGroups.close(tabs),
        wait: (ms) => new Promise((r) => setTimeout(r, ms)),
        log: (l) => this.log(l),
      });
    else this.log(`session ${session}: the type of a conversation tab is not known (kton.sessions.chat.extension, .openCommand or .viewType), so one VS Code restored here stays open`);
  }
  /** a warning of the conversation's own tabs: shown in a quiet window too */
  quietWarning(text: string): void {
    void vscode.window.showWarningMessage(text);
  }
  /** an opening marker with no hand-off after it: the window is a workbench after all */
  endQuiet(): void {
    this.quietAs = undefined;
    this.applyQuiet();
  }
  /** the quiet state on screen; again once the views exist (activate) */
  applyQuiet(): void {
    const q = this.quietAs;
    if (q) {
      for (const s of this.status.values()) s.hide();
      this.quietItem.text = q.statusText;
      this.quietItem.tooltip = q.statusTooltip;
      this.quietItem.show();
    } else this.quietItem.hide();
    for (const v of this.views.values()) {
      v.message = q?.viewLine ?? "";
      if (q) v.badge = undefined;
    }
    this.sideBar?.setQuiet(q !== undefined);
    void vscode.commands.executeCommand("setContext", "kton.quiet", q !== undefined);
  }
  setStatus(id: StatusId, text: string, tooltip?: string, command?: string, tone?: "warning" | "error"): void {
    if (this.quietAs) return;
    const s = this.status.get(id);
    if (!s) return;
    if (text === "") {
      s.hide();
      return;
    }
    s.text = text;
    s.tooltip = tooltip;
    s.command = command;
    // the item in the status bar's warning colour (the own-key warning, a failed identity check); no tone: the plain item
    s.backgroundColor = tone === "warning" ? new vscode.ThemeColor("statusBarItem.warningBackground") : tone === "error" ? new vscode.ThemeColor("statusBarItem.errorBackground") : undefined;
    s.show();
  }
  setTree(view: ViewId, nodes: readonly TreeNode[]): void {
    if (this.quietAs) return;
    this.trees[view].set(nodes);
  }
  setBadge(view: "decisions" | "home", count: number, tooltip: string): void {
    const v = this.views.get(view);
    if (!v || this.quietAs) return;
    // a badge set again unchanged is left alone; a badge never redraws the rows
    const next = count > 0 ? { value: count, tooltip } : undefined;
    if (v.badge?.value !== next?.value || v.badge?.tooltip !== next?.tooltip) v.badge = next;
  }
  openPanels(): string[] {
    return [...this.panels.keys()];
  }
  showPanel(key: string, title: string, html: string, onMessage?: (msg: unknown) => void, reveal = true, column: vscode.ViewColumn = vscode.ViewColumn.Active): void {
    if (this.quietAs) return;
    if (onMessage) this.handlers.set(key, onMessage);
    else this.handlers.delete(key);
    let p = this.panels.get(key);
    if (!p) {
      p = vscode.window.createWebviewPanel("ktonWorkbench.panel", title, { viewColumn: column, preserveFocus: column === vscode.ViewColumn.Beside }, { enableScripts: !!onMessage, localResourceRoots: [] });
      const panel = p;
      this.panels.set(key, panel);
      panel.onDidDispose(() => {
        this.panels.delete(key);
        this.handlers.delete(key);
      });
      panel.webview.onDidReceiveMessage((m: unknown) => this.handlers.get(key)?.(m));
    }
    p.title = title;
    p.webview.html = html;
    if (reveal) p.reveal(undefined, column === vscode.ViewColumn.Beside);
  }
  private viewerStore(): vscode.Uri {
    return viewerStoreOf(vscode.Uri, this.ctx.globalStorageUri);
  }
  private viewRoots(): vscode.Uri[] {
    return [vscode.Uri.joinPath(this.ctx.extensionUri, "media", "kton-web"), this.viewerStore(), vscode.Uri.joinPath(this.ctx.extensionUri, "media", "workbench", "design")];
  }
  /** A composition's panel, new or brought back by a reload, under its key. */
  private keepComposition(key: string, panel: vscode.WebviewPanel): void {
    this.panels.set(key, panel);
    panel.onDidDispose(() => {
      this.panels.delete(key);
      this.handlers.delete(key);
      this.restored.delete(key);
      this.filling.delete(key);
      this.supportBuild.delete(key);
      if (this.supportActive === key) this.supportActive = "";
    });
    // the support file follows the panel in front
    panel.onDidChangeViewState((e) => {
      if (!e.webviewPanel.active) return;
      this.supportActive = key;
      const b = this.supportBuild.get(key);
      if (b) this.supportWriter.changed(() => withProblems(b(), this.problemsNow));
    });
    panel.webview.onDidReceiveMessage((m: unknown) => this.handlers.get(key)?.(m));
  }
  /** view tabs a reload brought back: waiting for the workbench, and taken by it but not filled yet */
  private readonly restored = new Set<string>();
  private readonly filling = new Set<string>();
  takeRestored(): string[] {
    const keys = [...this.restored];
    this.restored.clear();
    for (const k of keys) this.filling.add(k);
    return keys;
  }
  /**
   * VS Code brings a view's tab back after a window reload, a hidden one when the person first looks at it. The tab waits
   * under its key until the workbench fills it. A tab without a key, one whose view is open already, and any in a chat window close.
   */
  restoreTab(panel: vscode.WebviewPanel, state: unknown): boolean {
    const key = restoredKey(state);
    if (this.quietAs || !key || this.panels.has(key)) {
      panel.dispose();
      return false;
    }
    panel.webview.options = { enableScripts: true, localResourceRoots: this.viewRoots() };
    panel.webview.html = `<!doctype html><html lang="en"><head><meta charset="utf-8"><meta http-equiv="Content-Security-Policy" content="default-src 'none'"></head><body><p>This view comes back once the cockpit has been read.</p></body></html>`;
    this.keepComposition(key, panel);
    this.restored.add(key);
    if (panel.active) this.supportActive = key;
    return true;
  }
  /**
   * A composition panel: the vendored kton-web frame, a CSP the host owns, and exactly the viewer trees the
   * plan uses, written (already checked against their tree ids) to a folder named by tree id.
   */
  showComposition(key: string, title: string, viewers: readonly LoadedViewer[], onMessage: (msg: unknown) => void, restorable = false): ReturnType<UiHost["showComposition"]> {
    if (this.quietAs) return { post: () => undefined, urls: new Map() };
    const kit = vscode.Uri.joinPath(this.ctx.extensionUri, "media", "kton-web");
    const design = vscode.Uri.joinPath(this.ctx.extensionUri, "media", "workbench", "design");
    const store = this.viewerStore();
    // the trees first, each path checked to stay under its tree's folder (F1 on #174): a refusal opens no panel
    const written = viewers.map((v) => {
      const dir = join(store.fsPath, v.tree.replace(/^sha256:/, ""));
      writeTree(dir, v.files);
      return { v, module: inside(dir, String(v.decl["module"])) };
    });
    this.handlers.set(key, onMessage);
    this.restored.delete(key); // opened by a click before the first poll filled it
    let p = this.panels.get(key);
    if (!p) {
      p = vscode.window.createWebviewPanel(restorable ? VIEW_TAB : "ktonWorkbench.composition", title, vscode.ViewColumn.Active, { enableScripts: true, retainContextWhenHidden: false, localResourceRoots: this.viewRoots() });
      this.keepComposition(key, p);
    }
    const webview = p.webview;
    const urls = new Map<string, string>();
    for (const { v, module } of written) urls.set(v.module, webview.asWebviewUri(vscode.Uri.file(module)).toString());
    p.title = title;
    webview.html = compositionPage(title, randomBytes(16).toString("base64url"), {
      cspSource: webview.cspSource,
      frame: webview.asWebviewUri(vscode.Uri.joinPath(kit, "viewers", "compose", "frame.js")).toString(),
      css: webview.asWebviewUri(vscode.Uri.joinPath(kit, "base", "style", "compose.css")).toString(),
      design: { css: webview.asWebviewUri(vscode.Uri.joinPath(design, "workbench.css")).toString(), js: webview.asWebviewUri(vscode.Uri.joinPath(design, "frame-design.js")).toString() },
      ...(this.mermaidFrame ? { mermaidFrame: this.mermaidFrame } : {}),
      ...(restorable ? { restoreKey: key } : {}),
    });
    // a tab a reload brought back is filled where it stands: it neither comes to the front nor takes the keyboard
    if (!this.filling.delete(key)) p.reveal();
    const panel = p;
    return {
      post: (m) => void panel.webview.postMessage(m),
      urls,
      onVisible: (cb) => void panel.onDidChangeViewState((e) => cb(e.webviewPanel.visible)),
      onClosed: (cb) => void panel.onDidDispose(cb),
    };
  }
  /** A leaf: the vendored viewer's own page (its tree was checked against the package's pin at load). */
  showLeaf(key: string, title: string, leaf: LeafViewer, onMessage: (msg: unknown) => void): { post: (msg: unknown) => void } {
    if (this.quietAs) return { post: () => undefined };
    const kit = vscode.Uri.joinPath(this.ctx.extensionUri, "media", "kton-web");
    this.handlers.set(key, onMessage);
    let p = this.panels.get(key);
    if (!p) {
      p = vscode.window.createWebviewPanel("ktonWorkbench.leaf", title, vscode.ViewColumn.Active, { enableScripts: true, localResourceRoots: [kit] });
      const panel = p;
      this.panels.set(key, panel);
      panel.onDidDispose(() => {
        this.panels.delete(key);
        this.handlers.delete(key);
      });
      panel.webview.onDidReceiveMessage((m: unknown) => this.handlers.get(key)?.(m));
    }
    const dir = vscode.Uri.joinPath(kit, ...leaf.dir.replace(/^kton-web\//, "").split("/"));
    const html = readFileSync(vscode.Uri.joinPath(dir, "index.html").fsPath, "utf8");
    p.title = title;
    p.webview.html = leafPage(html, randomBytes(16).toString("base64url"), p.webview.cspSource, `${p.webview.asWebviewUri(dir).toString()}/`);
    p.reveal();
    const panel = p;
    return { post: (m) => void panel.webview.postMessage(m) };
  }
  /** The sign dialogs after their Sign was pressed, by dialog id: each shows "Signing…" and then its own outcome. */
  private readonly signing = new Map<string, vscode.WebviewPanel>();
  signDialog(dialogId: string, title: string, detail: string, person: string, view?: Parameters<UiHost["signDialog"]>[4]): Promise<boolean | { readonly note: string }> {
    return new Promise((resolve) => {
      const panel = vscode.window.createWebviewPanel("ktonWorkbench.sign", title, vscode.ViewColumn.Active, { enableScripts: true, localResourceRoots: [] });
      let done = false;
      panel.webview.onDidReceiveMessage((m: unknown) => {
        const o = m as { type?: unknown; confirmed?: unknown; note?: unknown };
        // a clean success closes itself (the page asks after its 2 s, unless kept open): back to the Decisions view
        if (done && o?.type === "close" && this.signing.get(dialogId) === panel && this.closing.has(dialogId)) {
          const back = this.back.has(dialogId);
          panel.dispose();
          if (!back) void vscode.commands.executeCommand(archiveKey() ? "ktonWorkbench.home.focus" : "ktonWorkbench.decisions.focus");
          return;
        }
        if (done) return;
        done = true;
        if (o?.type === "sign" && o.confirmed === true) {
          // Signed only after this: the panel stays to show the outcome (S7.3).
          this.signing.set(dialogId, panel);
          // a dialog with a note field gives the note typed into it (the controller signs it in its field)
          resolve(view && "plan" in view && view.note ? { note: typeof o.note === "string" ? o.note : "" } : true);
        } else {
          resolve(false);
          panel.dispose();
        }
      });
      // VS Code may tell that the dialog left the front just before it tells that it was closed
      let leftFront = 0;
      panel.onDidChangeViewState((e) => void (leftFront = e.webviewPanel.active ? 0 : Date.now()));
      panel.onDidDispose(() => {
        const to = this.back.get(dialogId);
        this.back.delete(dialogId);
        // someone who went elsewhere meanwhile is left there
        if (to !== undefined && (leftFront === 0 || Date.now() - leftFront < 500)) this.panels.get(to)?.reveal();
        if (this.signing.get(dialogId) === panel) {
          this.signing.delete(dialogId);
          this.closing.delete(dialogId);
        }
        if (!done) {
          done = true;
          resolve(false);
        }
      });
      panel.webview.html = signDialogPage(title, detail, person, randomBytes(16).toString("base64url"), view);
    });
  }
  /** by a signed dialog's id: the view that comes to the front when it closes */
  private readonly back = new Map<string, string>();
  afterSigning(dialogId: string, key: string): void {
    if (this.signing.has(dialogId) && this.panels.has(key)) this.back.set(dialogId, key);
  }
  activePanel(): string | undefined {
    return [...this.panels].find(([, p]) => p.active)?.[0];
  }
  /** The sign dialogs told a clean success: only these may ask to close themselves. */
  private readonly closing = new Set<string>();
  signOutcome(dialogId: string, ok: boolean, text: string, note?: { readonly text: string; readonly tone: "muted" | "warning" }, opts?: { readonly close?: boolean }): void {
    const panel = this.signing.get(dialogId);
    if (!panel) return;
    const close = ok && opts?.close === true;
    if (close) this.closing.add(dialogId);
    void panel.webview.postMessage({ type: "outcome", ok, text, ...(note ? { note } : {}), ...(close ? { close: true } : {}) });
  }
  closePanel(key: string): void {
    this.panels.get(key)?.dispose();
  }
  /** A stale panel says so in its title (the last ui list poll failed); it stays open and usable. */
  markStale(key: string, stale: boolean): void {
    const p = this.panels.get(key);
    if (!p) return;
    const base = p.title.endsWith(STALE_TITLE) ? p.title.slice(0, -STALE_TITLE.length) : p.title;
    p.title = stale ? `${base}${STALE_TITLE}` : base;
  }
  pick(title: string, items: readonly string[], preselect?: string): Promise<string | undefined> {
    if (preselect === undefined || !items.includes(preselect)) return Promise.resolve(vscode.window.showQuickPick([...items], { title }));
    // the default is the active item (Enter takes it), listed first and said so; the value picked is the item itself
    return new Promise((resolve) => {
      const qp = vscode.window.createQuickPick<vscode.QuickPickItem>();
      qp.title = title;
      qp.items = items.map((label) => (label === preselect ? { label, description: "default" } : { label }));
      qp.activeItems = qp.items.filter((x) => x.label === preselect);
      let done = false;
      const end = (v: string | undefined) => {
        if (done) return;
        done = true;
        resolve(v);
        qp.dispose();
      };
      qp.onDidAccept(() => end(qp.selectedItems[0]?.label ?? qp.activeItems[0]?.label));
      qp.onDidHide(() => end(undefined));
      qp.show();
    });
  }
  showProblems(v: ProblemsList): void {
    type Q = vscode.QuickPickItem & { key?: string };
    const qp = vscode.window.createQuickPick<Q>();
    qp.title = "Workbench problems";
    qp.matchOnDescription = true;
    qp.matchOnDetail = true;
    qp.buttons = [
      { iconPath: new vscode.ThemeIcon("copy"), tooltip: "Copy all" },
      { iconPath: new vscode.ThemeIcon("output"), tooltip: "Open the log" },
    ];
    const render = () => {
      const items = v.view();
      if (items.length === 0) {
        qp.hide();
        return;
      }
      qp.items = items.map((i): Q => ({
        label: i.label,
        description: i.description,
        detail: i.detail,
        key: i.key,
        buttons: [
          { iconPath: new vscode.ThemeIcon("copy"), tooltip: "Copy details" },
          { iconPath: new vscode.ThemeIcon("close"), tooltip: "Hide until it changes" },
        ],
      }));
    };
    qp.onDidTriggerButton((b) => (b.tooltip === "Copy all" ? v.copyAll() : v.openLog()));
    qp.onDidTriggerItemButton((e) => {
      const key = (e.item as Q).key;
      if (!key) return;
      if (e.button.tooltip === "Copy details") v.copy(key);
      else {
        v.hide(key);
        render();
      }
    });
    qp.onDidAccept(() => {
      const key = qp.selectedItems[0]?.key;
      if (key) v.copy(key);
      qp.hide();
    });
    qp.onDidHide(() => qp.dispose());
    render();
    qp.show();
  }
  async copyText(text: string): Promise<void> {
    await vscode.env.clipboard.writeText(text);
  }
  copyResult(r: { readonly ok: true } | { readonly ok: false; readonly reason: string }, text: string): void {
    // code-server may resolve a refused write silently, so even a success offers the text
    const show = async () => void (await this.openText("Details", text, "plaintext"));
    if (r.ok) {
      void vscode.window.showInformationMessage("Details copied", "Show details").then((a) => (a === "Show details" ? show() : undefined));
      return;
    }
    void vscode.window.showErrorMessage(`Could not copy: ${r.reason}`, "Open the log", "Show details").then((a) => (a === "Open the log" ? this.openLog() : a === "Show details" ? show() : undefined));
  }
  openLog(): void {
    this.out.show(true);
  }
  pickEvidence(pick: EvidencePick, o: { many: boolean }): Promise<readonly EvidenceItem[] | undefined> {
    return new Promise((resolve) => {
      type Q = vscode.QuickPickItem & { item?: EvidenceItem };
      const qp = vscode.window.createQuickPick<Q>();
      qp.title = pick.title;
      qp.placeholder = pick.placeholder;
      qp.canSelectMany = o.many;
      qp.matchOnDescription = true;
      qp.items = pick.items.map((item): Q =>
        item.kind === "separator" ? { label: item.label, kind: vscode.QuickPickItemKind.Separator } : { label: item.label, ...(item.description ? { description: item.description } : {}), item },
      );
      let done = false;
      const end = (v: readonly EvidenceItem[] | undefined) => {
        if (done) return;
        done = true;
        resolve(v);
        qp.dispose();
      };
      qp.onDidAccept(() => end(qp.selectedItems.map((x) => x.item).filter((x): x is EvidenceItem => !!x)));
      qp.onDidHide(() => end(undefined));
      qp.show();
    });
  }
  postToPanel(key: string, msg: unknown): void {
    void this.panels.get(key)?.webview.postMessage(msg);
  }
  async pickFile(): Promise<string | undefined> {
    const folder = vscode.workspace.workspaceFolders?.[0];
    const got = await vscode.window.showOpenDialog({ canSelectMany: false, canSelectFolders: false, ...(folder ? { defaultUri: folder.uri } : {}), openLabel: "Pick file" });
    const uri = got?.[0];
    if (!uri) return undefined;
    const inside = vscode.workspace.getWorkspaceFolder(uri);
    if (!inside) {
      void vscode.window.showErrorMessage("That file is outside the workspace; pick one inside it.");
      return undefined;
    }
    return vscode.workspace.asRelativePath(uri, false);
  }
  async fileExists(path: string): Promise<boolean> {
    // the pick gives the path relative to the folder that holds the file: any workspace folder may be that one
    const folders = vscode.workspace.workspaceFolders ?? [];
    return existsInAnyFolder(folders.map((f) => f.uri.toString()), path, async (folder, rel) => {
      try {
        return ((await vscode.workspace.fs.stat(vscode.Uri.joinPath(vscode.Uri.parse(folder), rel))).type & vscode.FileType.File) !== 0;
      } catch {
        return false;
      }
    });
  }
  recentCommits(repo: string, branch: string | undefined, n: number) {
    return recentCommits(sourcesDir(), repo, branch, n, sourceAliases());
  }
  commitFact(repo: string, sha: string) {
    return commitFact(sourcesDir(), repo, sha, sourceAliases());
  }
  pickReference(title: string, placeholder: string, items: readonly RefPickItem[], active?: string): Promise<string | undefined> {
    return new Promise((resolve) => {
      type Q = vscode.QuickPickItem & { hex?: string };
      const qp = vscode.window.createQuickPick<Q>();
      qp.title = title;
      qp.placeholder = placeholder;
      qp.matchOnDescription = true;
      qp.matchOnDetail = true;
      qp.items = items.map((it): Q => (it.kind === "separator" ? { label: it.label, kind: vscode.QuickPickItemKind.Separator } : { label: it.label, ...(it.description ? { description: it.description } : {}), ...(it.detail ? { detail: it.detail } : {}), ...(it.hex ? { hex: it.hex } : {}) }));
      let done = false;
      const end = (v: string | undefined) => {
        if (done) return;
        done = true;
        resolve(v);
        qp.dispose();
      };
      const pre = active ? qp.items.find((i) => (i as Q).hex === active) : undefined;
      if (pre) qp.activeItems = [pre];
      qp.onDidAccept(() => end(qp.selectedItems[0]?.hex));
      qp.onDidHide(() => end(undefined));
      qp.show();
    });
  }
  async verifyArtifact(t: ArtifactTarget): Promise<"ok" | "no-folder" | { why: string }> {
    if (!artifactsDir()) return "no-folder";
    const r = await readArtifact(artifactsDir(), t);
    return "bytes" in r ? "ok" : { why: r.why };
  }
  input(prompt: string, value?: string): Promise<string | undefined> {
    return Promise.resolve(vscode.window.showInputBox(value === undefined ? { prompt } : { prompt, value }));
  }
  toast(text: string, button: string): Promise<boolean> {
    if (this.quietAs) return Promise.resolve(false);
    return Promise.resolve(vscode.window.showInformationMessage(text, button)).then((a) => a === button);
  }
  openInbox(): void {
    if (this.quietAs) return;
    void vscode.commands.executeCommand("ktonWorkbench.inbox.focus");
  }
  info(text: string): void {
    if (!this.quietAs) void vscode.window.showInformationMessage(text);
  }
  okNotice(text: string): void {
    if (!this.quietAs) void vscode.window.showInformationMessage(text, "OK");
  }
  /** the hand-off's own notices: shown in a quiet window too */
  private notice(text: string): void {
    void vscode.window.showInformationMessage(text);
  }
  warn(text: string): void {
    if (!this.quietAs) void vscode.window.showWarningMessage(text);
  }
  error(text: string): void {
    if (!this.quietAs) void vscode.window.showErrorMessage(text);
  }
  progress<T>(title: string, work: () => Promise<T>): Promise<T> {
    if (this.quietAs) return work();
    return Promise.resolve(vscode.window.withProgress({ location: vscode.ProgressLocation.Notification, title }, () => work()));
  }
  /** the status bar message shown now: a new one replaces it, an empty text clears it */
  readonly statusLine = new StatusLine({ show: (text, ms) => (ms === undefined ? vscode.window.setStatusBarMessage(text) : vscode.window.setStatusBarMessage(text, ms)), front: () => this.inFront() });
  /** Over SSH a window that is cut off keeps its last state: in front only while it answers. */
  inFront(): boolean {
    return vscode.window.state.focused && (this.answering?.presence().present ?? true);
  }
  statusMessage(text: string, o?: StatusOptions): void {
    if (!this.quietAs) this.statusLine.set(text, o);
  }
  waitNotice(text: string): { close(): void } {
    if (this.quietAs) return { close: () => undefined };
    let close: () => void = () => undefined;
    const done = new Promise<void>((r) => (close = r));
    void vscode.window.withProgress({ location: vscode.ProgressLocation.Notification, title: text }, () => done);
    return { close };
  }
  warning(text: string): void {
    if (!this.quietAs) void vscode.window.showWarningMessage(text);
  }
  /** A session opened here: a terminal in the editor area running the module's command line in the session's folder. */
  sessionTab(o: { title: string; tooltip: string; cwd: string; program: string; args: readonly string[]; env?: Readonly<Record<string, string>> }): import("./sessions/open-tabs.js").OpenedTab {
    const shell = process.env["SHELL"] || "/bin/sh";
    const shellArgs = tabShellArgs({ pass: writePass(tmpdir()), program: o.program, args: o.args, ...(o.env ? { env: o.env } : {}) });
    // not transient: a reload reconnects it, and the next activation adopts it (src/sessions/open-tabs.ts releaseStale). A restart of
    // VS Code runs the command line anew: it then starts nothing (src/sessions/tab-shell.ts)
    const term = vscode.window.createTerminal({ name: o.title, cwd: o.cwd, shellPath: shell, shellArgs, location: vscode.TerminalLocation.Editor, iconPath: new vscode.ThemeIcon("comment-discussion") });
    this.ownTerminals.add(term);
    term.show();
    return this.tabOf(term);
  }
  /** A terminal of this window as a session tab (its process, close and end). */
  private tabOf(term: vscode.Terminal): import("./sessions/open-tabs.js").OpenedTab {
    const closed: Array<(exit: import("./sessions/open-tabs.js").TabExit) => void> = [];
    const sub = vscode.window.onDidCloseTerminal((t) => {
      if (t !== term) return;
      sub.dispose();
      const exit = { code: t.exitStatus?.code, by: t.exitStatus?.reason === vscode.TerminalExitReason.Process ? ("process" as const) : ("closed" as const) };
      for (const f of closed) f(exit);
    });
    return { pid: Promise.resolve(term.processId), close: () => term.dispose(), onClosed: (f) => void closed.push(f), show: () => term.show() };
  }
  isWeb(): boolean {
    return vscode.env.uiKind === vscode.UIKind.Web;
  }
  /** The chat on a conversation in this window (the window is on the session's folder): as a chat window opens a handed-off one. */
  async sessionChatHere(id: string, session: string): Promise<import("./sessions/open-tabs.js").OpenedTab> {
    const cs = chatSettings();
    if (!cs) throw new Error("no chat is set in this window (kton.sessions.chat)");
    this.opensHere(id);
    // watched before the open: what resumes the conversation now is never the chat's own, save a restored tab's of this window
    const tab = chatWindow({ files: chatHandoffs(this.ctx), settings: windowSettings, openFolder: async () => undefined, kill: (pid, i) => void endIfMarked(pid, i), log: (l) => this.log(l), now: () => Date.now() }).watch(id, true);
    const r = await this.openChat(cs, id, session);
    if (r !== "resumed" && r !== "already open") {
      tab.close();
      throw new Error(`the chat did not resume it (${r})`);
    }
    return tab;
  }
  /** Whether the window answers a question within 10 s: one closed over SSH never does, while this process runs on. */
  async windowAnswers(): Promise<boolean> {
    const answer = vscode.commands.getCommands(true);
    if ((await within(answer, 10_000)) !== NO_ANSWER) return true;
    // a window whose connection is back answers what waited: looked at then, not at the next question
    void answer.then(() => this.answering?.look(), () => undefined);
    return false;
  }
  private answering: AnswerPresence | undefined;
  /** First in activate; the answer is called once the window knows which session it was opened for (window-marks.ts endsAtStart). */
  windowStarts(): (opened: string | undefined) => void {
    return endsAtStart(this.endedChats, this.endedGuard, () => void this.answerPresence());
  }
  /** Desktop VS Code on another machine or in a container: its extension process outlives a window that was cut off. */
  answerPresence(): import("./sessions/open-tabs.js").ClientPresence | undefined {
    if (!vscode.env.remoteName || this.isWeb()) return undefined;
    this.countCloses();
    return (this.answering ??= new AnswerPresence(() => this.windowAnswers(), Date.now, undefined, (present) => {
      try {
        (this.awayMark ??= new AwayMark(chatHandoffs(this.ctx), process.pid, startOf(process.pid))).tell(present);
      } catch (e) {
        this.log(`sessions: the mark that this window ${present ? "answers again" : "does not answer"} was not written: ${e instanceof Error ? e.message : String(e)}`);
      }
      this.endedChats.look(present);
      this.statusLine.focused(present && vscode.window.state.focused);
    })).presence();
  }
  private awayMark: AwayMark | undefined;
  viewAway(pid: number): boolean {
    return windowAway(chatHandoffs(this.ctx), pid, { parent: parentOf, start: startOf }, Date.now());
  }
  claimEnd(pid: number, start?: string, ended?: EndedChat): boolean {
    return claimEnd(join(this.ctx.globalStorageUri.fsPath, "chat-handoff"), pid, start, ended);
  }
  endedTo(pid: number, start: string): EndedChat["to"] | undefined {
    return endedChat(chatHandoffs(this.ctx), pid, start)?.to;
  }
  private readonly endedChats = new EndedChats({
    chats: () => ownChats(undefined).map((pid) => ({ pid, start: startOf(pid), id: resumedId(linuxProcs.argv(pid) ?? []) })),
    ended: (pid, start) => endedChat(chatHandoffs(this.ctx), pid, start),
    closes: () => this.chatsClosed,
    store: { get: () => this.ctx.workspaceState.get<RanHere>("kton.chatsHere") ?? {}, set: (v) => void this.ctx.workspaceState.update("kton.chatsHere", v) },
    tell: (e, closes, id) => this.endedHere(e, closes, id),
  });
  private endedHere(e: EndedChat, closes: number, id: string | undefined, say = true): void {
    if (this.quietAs && this.quietFor === e.session) {
      this.quietAs = endedWindow(e);
      this.applyQuiet();
    }
    if (say) this.sayEnded(e, closes);
    if (id !== undefined) this.endedGuard.watch(id, e, closes);
  }
  /** This VS Code of the person: kept on their computer, so the windows of another one have another. */
  private desk(): string {
    const known = this.ctx.globalState.get<string>("kton.desk");
    if (known) return known;
    const made = randomBytes(8).toString("hex");
    void this.ctx.globalState.update("kton.desk", made);
    return made;
  }
  /** A desktop's conversation window takes a hand-off that comes while it is open (chat-handoff.ts LateHandoffs). */
  takeLateHandoffs(folder: string, waiting: () => boolean): vscode.Disposable {
    if (this.isWeb()) return { dispose: () => undefined };
    this.countCloses();
    const late = new LateHandoffs({
      folder,
      files: chatHandoffs(this.ctx),
      by: () => this.desk(),
      listens: () => !waiting() && (this.quiet || this.endedGuard.watches()),
      answers: async () => (await within(vscode.commands.getCommands(true), 3000)) !== NO_ANSWER,
      now: () => Date.now(),
      open: (h) => void this.openAgain(h.id, h.session, folder).catch((e: unknown) => this.log(`session ${h.session}: its conversation did not open here again: ${e instanceof Error ? e.message : String(e)}`)),
      closes: () => this.chatsClosed,
      released: (h, tabThere) => (this.waits.stop(), this.endedHere({ session: h.session, to: "terminal" }, -1, h.id, tabThere)),
      log: (l) => this.log(l),
    });
    const t = realTicks.every(CHAT_POLL_MS, () => (void late.look(), this.waits.look()));
    return { dispose: () => (t.stop(), this.waits.stop()) };
  }
  private readonly waits = new WaitsForMessage({
    files: { write: (n, x) => chatHandoffs(this.ctx).write(n, x), read: (n) => chatHandoffs(this.ctx).read(n), remove: (n) => chatHandoffs(this.ctx).remove(n) },
    now: () => Date.now(),
    over: (id) => ownChats(id).length > 0 || !vscode.window.tabGroups.all.some((g) => g.tabs.some((t) => isChatTab(t, chatTypes(chatSettings())))),
    closes: () => this.chatsClosed,
    there: () => this.answering?.presence().present ?? true,
  });
  /** The chat's command brings a tab the conversation still has here to the front and starts nothing: the next message does. */
  private async openAgain(id: string, session: string, folder: string): Promise<void> {
    const closes = this.chatsClosed;
    windowSettings.takeOpening(chatHandoffs(this.ctx), folder, Date.now());
    this.opensHere(id);
    if (this.quietAs) this.beQuiet(session);
    // the message that the tab is not live is not true any more: to the bell with it
    await within(vscode.commands.executeCommand("notifications.hideToasts"), 10_000);
    const cs = chatSettings();
    if (!cs) return this.log(`session ${session}: no chat is set in this window; no chat opened`);
    await within(vscode.commands.executeCommand(cs.open, id, undefined, undefined, undefined, undefined, { programmatic: "honor-preferred-location" }), 10_000);
    for (let n = 0; n < 5 && !ownChats(id).length; n++) await new Promise((r) => setTimeout(r, CHAT_POLL_MS));
    if (ownChats(id).length) return;
    this.waits.start(id, closes);
    void vscode.window.showInformationMessage(liveAgainText(session), "OK");
  }
  private readonly endedGuard = new EndedGuard({
    own: (id) => ownChats(id),
    elsewhere: (id) => runsElsewhere(id),
    end: (pid, id) => void endIfMarked(pid, id),
    again: (e, closes) => this.sayEnded(e, closes),
    every: (f) => realTicks.every(CHAT_POLL_MS, f),
    log: (l) => this.log(l),
    store: { get: () => this.ctx.workspaceState.get<KeptEnds>("kton.endedChats") ?? {}, set: (v) => void this.ctx.workspaceState.update("kton.endedChats", v) },
    now: () => Date.now(),
  });
  /** This window opens the conversation itself: an end of it that was not told yet is told first, and its chat is not ended any more. */
  private opensHere(id: string): void {
    this.endedChats.look(true);
    this.endedGuard.wanted(id);
  }
  /** VS Code puts a message in place of the same one still on screen: said at that moment, never twice beside each other. */
  private sayEnded(e: EndedChat, closes: number): void {
    void this.tellEnded(e, closes).catch((x: unknown) => this.log(`session ${e.session}: the message about its ended conversation failed: ${x instanceof Error ? x.message : String(x)}`));
  }
  private chatsClosed = 0;
  private counting: vscode.Disposable | undefined;
  private countCloses(): void {
    if (this.counting) return;
    this.counting = vscode.window.tabGroups.onDidChangeTabs((c) => void (this.chatsClosed += c.closed.length ? c.closed.filter((t) => isChatTab(t, chatTypes(chatSettings()))).length : 0));
    this.ctx.subscriptions.push(this.counting);
  }
  private readonly tabTexts = new Map<string, object>();
  /** Said in a quiet window too (src/sessions/window-marks.ts tellEnded). */
  private tellEnded(e: EndedChat, closes: number): Promise<void> {
    const types = chatTypes(chatSettings());
    return tellEnded<vscode.Tab>(e, closes, {
      chats: () => vscode.window.tabGroups.all.flatMap((g) => g.tabs.filter((t) => isChatTab(t, types))),
      closes: () => this.chatsClosed,
      ask: (text, button) => vscode.window.showErrorMessage(text, button),
      close: (tab) => vscode.window.tabGroups.close(tab),
      live: () => !this.endedGuard.watches(e.session),
      standing: this.tabTexts,
      hide: () => within(vscode.commands.executeCommand("notifications.hideToasts"), 10_000),
      log: (l) => this.log(l),
    });
  }
  /** End this window's own chats on a conversation (a restored tab starts one by itself); the first one's pid, to wait for. */
  endOwnChat(id: string): number | undefined {
    const own = ownChats(id);
    for (const pid of own) endIfMarked(pid, id);
    return own[0];
  }
  /** The session went back while this window did not answer: a chat that starts here when it is back is ended (src/sessions/chat-tab.ts). */
  endLateChat(id: string, session: string, stop: () => boolean): void {
    void endLateChat({ id, session, stop, back: () => vscode.commands.getCommands(true), kill: (pid) => void endIfMarked(pid, id), log: (l) => this.log(l) }).then(
      (r) => {
        if (r === "ended") this.info(`${session} runs in its terminal: the chat that started late here was closed. Open the conversation again to use it here.`);
      },
      (e: unknown) => this.log(`session ${session}: the look for a late chat failed: ${e instanceof Error ? e.message : String(e)}`),
    );
  }
  /** Open the chat on a conversation here: activate the chat's extension, wait for its command, run it, check a process resumes the id. */
  private openChat(cs: { extension: string; open: string; settleMs: number }, id: string, session: string, handedBack?: () => boolean): ReturnType<typeof openChatWhenReady> {
    return openChatWhenReady({
      id,
      session,
      ...(handedBack ? { handedBack } : {}),
      extension: cs.extension,
      activate: async (x) => {
        const ext = vscode.extensions.getExtension(x);
        if (!ext) return false;
        await ext.activate();
        return true;
      },
      command: cs.open,
      commands: () => vscode.commands.getCommands(true),
      // the call shape of the chat's open command: the conversation id, no prompt, the chat where it prefers to open
      run: () => vscode.commands.executeCommand(cs.open, id, undefined, undefined, undefined, undefined, { programmatic: "honor-preferred-location" }),
      log: (l) => this.log(l),
      say: (text) => this.info(text),
      timings: { settleMs: cs.settleMs },
    });
  }
  /**
   * A session shown in a terminal of this window (a click on its row): the module's attach line, its error output kept in a file so
   * the status bar can say why when it ends with an error (the terminal keeps the screen; only stderr goes to the file).
   */
  /** the terminals this activation opened or adopted: a reconnected one is never matched against them */
  private readonly ownTerminals = new WeakSet<vscode.Terminal>();
  /** This window's terminal that is a recorded one (a reload reconnected it, maybe after the start): src/sessions/reconnect.ts. */
  private terminalOf(pid: number, what: string, name: string | undefined): Promise<vscode.Terminal | undefined> {
    return findReconnected<vscode.Terminal>({ pid, name, what }, {
      terminals: () => vscode.window.terminals,
      pidOf: (t) => Promise.resolve(t.processId),
      nameOf: (t) => t.name,
      onOpen: (f) => vscode.window.onDidOpenTerminal(f),
      ours: (t) => this.ownTerminals.has(t),
      setTimer: (f, ms) => {
        const h = setTimeout(f, ms);
        return { cancel: () => clearTimeout(h) };
      },
      log: (l) => this.log(l),
    });
  }
  async reconnectedTerminal(pid: number, session: string, name?: string): Promise<import("./sessions/attach.js").AttachedTerminal | undefined> {
    const t = await this.terminalOf(pid, `session ${session}: attach terminal`, name);
    if (!t) return undefined;
    this.ownTerminals.add(t);
    const env = (t.creationOptions as vscode.TerminalOptions).env;
    const err = env?.["KTON_ATTACH_ERR"];
    return this.attachedOf(t, typeof err === "string" && err ? err : undefined);
  }
  async reconnectedTab(pid: number, mark: string): Promise<import("./sessions/open-tabs.js").OpenedTab | undefined> {
    const t = await this.terminalOf(pid, `conversation ${mark}`, undefined);
    if (!t) return undefined;
    this.ownTerminals.add(t);
    return this.tabOf(t);
  }
  /** End this activation's own attach terminal as the window closes (synchronous; its command line is not checked: the pid is ours). */
  endOwnAttach(pid: number, session: string, start?: string): import("./sessions/open-tabs.js").Ended {
    this.trace(`session ${session}: end own attach process ${pid} (start ${start ?? "unrecorded"}): signalling`);
    const r = endOwnAttach(pid, undefined, start);
    const line = `session ${session}: SIGTERM to ${r.signalled.length ? r.signalled.join(", ") : "nothing"} (${r.ended}${r.error ? `: ${r.error}` : ""})`;
    this.trace(line);
    this.log(line);
    return r.ended;
  }
  attachTerminalState(pid: number, session: string, start?: string): ProcessState {
    return attachState(pid, session, undefined, start);
  }
  tabProcessState(pid: number, mark: string, start?: string): ProcessState {
    return processState(pid, mark, undefined, start);
  }
  sessionTerminal(o: { readonly name: string; readonly argv: readonly string[]; readonly env: Readonly<Record<string, string>>; readonly cwd?: string }): import("./sessions/attach.js").AttachedTerminal {
    // the line through /bin/sh with its error kept in a file, or directly on Windows (attachShell)
    const sh = attachShell(process.platform, o.argv, join(tmpdir(), `kton-attach-${randomBytes(6).toString("hex")}.err`));
    // not transient: a reload reconnects it, and the next activation adopts it (src/sessions/attach.ts)
    const term = vscode.window.createTerminal({
      name: o.name,
      shellPath: sh.shellPath,
      shellArgs: sh.shellArgs,
      env: { ...o.env, ...(sh.errFile !== undefined ? { KTON_ATTACH_ERR: sh.errFile } : {}) },
      ...(o.cwd !== undefined ? { cwd: o.cwd } : {}),
      iconPath: new vscode.ThemeIcon("terminal"),
    });
    this.ownTerminals.add(term);
    term.show();
    return this.attachedOf(term, sh.errFile);
  }
  /** A terminal of this window as a session's attach terminal: its end reads the wrapper's error line and exit code (when it has the files). */
  private attachedOf(term: vscode.Terminal, errFile: string | undefined): import("./sessions/attach.js").AttachedTerminal {
    const closed: Array<(exit: import("./sessions/attach.js").AttachExit) => void> = [];
    const sub = vscode.window.onDidCloseTerminal((t) => {
      if (t !== term) return;
      sub.dispose();
      let error = "";
      try {
        if (errFile === undefined) throw new Error("no error file");
        error = (readFileSync(errFile, "utf8").split(/\r?\n/).find((l) => l.trim() !== "") ?? "").trim().slice(0, 300);
      } catch {
        // nothing written: no error
      }
      let code = t.exitStatus?.code;
      try {
        if (errFile === undefined) throw new Error("no error file");
        const c = Number(readFileSync(`${errFile}.code`, "utf8").trim());
        if (Number.isInteger(c)) code = c;
      } catch {
        // the terminal was closed before the line ended: no code of its own
      }
      if (errFile !== undefined) {
        rmSync(errFile, { force: true });
        rmSync(`${errFile}.code`, { force: true });
      }
      const exit = { code, by: t.exitStatus?.reason === vscode.TerminalExitReason.Process ? ("process" as const) : ("closed" as const), ...(error ? { error } : {}) };
      for (const f of closed) f(exit);
    });
    return { pid: Promise.resolve(term.processId), show: () => term.show(), close: () => term.dispose(), onClosed: (f) => void closed.push(f) };
  }
  /**
   * The agent extension's chat in a second window (a new browser tab) on the lane's folder: the hand-off file tells that window
   * to open the chat; this one watches the chat's process and hands back when it is gone. Undefined when no chat is set (the
   * terminal tab is used then).
   */
  sessionChat(): import("./sessions/chat-handoff.js").ChatWindow | undefined {
    if (!chatSettings()) return undefined;
    return chatWindow({
      files: chatHandoffs(this.ctx),
      settings: windowSettings,
      openFolder: (dir) => vscode.commands.executeCommand("vscode.openFolder", vscode.Uri.file(dir), { forceNewWindow: true }),
      kill: (pid, id) => void endIfMarked(pid, id),
      log: (l) => this.log(l),
      now: () => Date.now(),
      by: () => this.desk(),
    });
  }
  /** The folder each session opened in last, in this window's workspace state. */
  readonly sessionDirs = {
    get: (session: string): string | undefined => (this.ctx.workspaceState.get("kton.sessionDirs") as Record<string, string> | undefined)?.[session],
    set: (session: string, dir: string): void => void this.ctx.workspaceState.update("kton.sessionDirs", { ...((this.ctx.workspaceState.get("kton.sessionDirs") as Record<string, string> | undefined) ?? {}), [session]: dir }),
  };
  /** A chat that ran on over a reload: watched again while its process (same start time) still resumes the conversation. */
  adoptChat(id: string, pid: number, start?: string): import("./sessions/open-tabs.js").OpenedTab | undefined {
    if (start !== undefined && startOf(pid) !== start) return undefined;
    if (processState(pid, id, undefined, start) !== "runs" || !resumes(linuxProcs.argv(pid) ?? [], id)) return undefined;
    return watchChat({ id, adopt: pid, tabGone: () => false, closeTab: () => false, kill: (p) => void endIfMarked(p, id, undefined, start) });
  }
  /** At the window's start: a hand-off for its first folder (waited for while a chat is set) opens the agent extension's chat on that conversation. */
  openHandedChat(onHanded: (session: string) => void): ReturnType<typeof awaitHandedChat> {
    // the extension named in the settings, whether installed or not (chatSettings() leaves out a chat whose extension is missing)
    const v = windowSettings.now().chat;
    const cs = chatSettings() ?? (v.open ? { ...v, settleMs: 0 } : undefined);
    const settle = v.settleMs;
    const folder = vscode.workspace.workspaceFolders?.[0]?.uri.fsPath;
    const files = chatHandoffs(this.ctx);
    const w = awaitHandedChat({
      folder,
      files,
      onHanded,
      oldWindow: (session) => void vscode.window.showInformationMessage(oldWindowText(session), "OK"),
      open: cs
        ? async (id, session, at) => {
            this.opensHere(id);
            await openChatWhenReady({
              id,
              session,
              handedBack: () => folder !== undefined && releasedSince(files, folder, session, at),
              extension: cs.extension,
              activate: async (x) => {
                const ext = vscode.extensions.getExtension(x);
                if (!ext) return false;
                await ext.activate();
                return true;
              },
              command: cs.open,
              commands: () => vscode.commands.getCommands(true),
              // the call shape of the chat's open command: the conversation id, no prompt, the chat where it prefers to open
              run: () => vscode.commands.executeCommand(cs.open, id, undefined, undefined, undefined, undefined, { programmatic: "honor-preferred-location" }),
              log: (l) => this.log(l),
              say: (text) => this.notice(text),
              timings: { settleMs: typeof settle === "number" && settle > 0 ? settle : 0 },
            });
            const types = chatTypes(cs);
            if (types.length) this.log(vscode.window.tabGroups.all.some((g) => g.tabs.some((t) => isChatTab(t, types))) ? "chat hand-off: the chat tab is open" : "chat hand-off: no chat tab is open yet");
          }
        : undefined,
      say: (text) => this.notice(text),
      log: (l) => this.log(l),
      // the window was opened for this chat only: once the reason has been shown, it closes instead of staying open, empty
      close: (ms) => void setTimeout(() => void vscode.commands.executeCommand("workbench.action.closeWindow"), ms),
    });
    return w;
  }
  /** End a session tab's process a reload left running: only while its command line still names the conversation (a pid can be reused). */
  endTabProcess(pid: number, mark: string, start?: string): import("./sessions/open-tabs.js").Ended {
    return endIfMarked(pid, mark, undefined, start);
  }
  /** A session tab's process start time, recorded beside its pid. */
  tabProcessStart(pid: number): string | undefined {
    return startOf(pid);
  }
  /** This activation: a terminal recorded by another one is an earlier window's (never ended here; adopted when a reload reconnected it). */
  readonly windowMark = randomBytes(6).toString("hex");
  /** code-server's heartbeat file, from the global storage (`<user-data-dir>/User/globalStorage/<id>`); desktop VS Code has none there */
  get heartbeatFile(): string {
    return heartbeatPath(this.ctx.globalStorageUri.fsPath);
  }
  /** The session records' folder under the extension's storage; the window folder they belong to. */
  private recordsDir = (): string => join(this.ctx.globalStorageUri.fsPath, "session-records");
  private recordsFolder = (): string | undefined => vscode.workspace.workspaceFolders?.[0]?.uri.fsPath;
  /** The attach terminals' processes: this activation's own file, the folder's other files read at a start (src/sessions/record-file.ts). */
  /** A sample of a process and its descendants from /proc (src/sessions/activity.ts). */
  sampleActivity(pid: number): import("./sessions/activity.js").ActivitySample | undefined {
    return sampleTree(pid, linuxProc);
  }
  /** The records files' heartbeat (every HEARTBEAT_MS, also with no records): other windows tell a live window from a closed one by it. */
  private heartbeat: ReturnType<typeof setInterval> | undefined;
  startHeartbeat(): void {
    const beat = (): void => {
      try {
        // this window's own records whose process is gone leave its file here (no other window rewrites a live window's file)
        this.attachRecords.beat((session, r) => ownRecordKept(this.attachTerminalState(r.pid, session, r.start)));
        // a tab's record stays while its process runs, or while this host cannot tell (no /proc): only a gone or reused pid drops it
        this.tabRecords.beat((_session, r) => ownRecordKept(this.tabProcessState(r.pid, r.mark, r.start)));
      } catch (e) {
        this.trace(`heartbeat failed: ${e instanceof Error ? e.message : String(e)}`);
      }
    };
    beat();
    this.heartbeat = setInterval(beat, HEARTBEAT_MS);
    this.trace(`heartbeat: every ${HEARTBEAT_MS / 1000} s (activation ${this.windowMark})`);
  }
  /** The window goes: no more heartbeat; each records file says closing (synchronous). */
  closeRecords(): void {
    if (this.heartbeat !== undefined) clearInterval(this.heartbeat);
    this.heartbeat = undefined;
    for (const [what, r] of [["attach", this.attachRecords], ["tabs", this.tabRecords]] as const) {
      try {
        r.close();
      } catch (e) {
        this.trace(`records ${what}: closing not written: ${e instanceof Error ? e.message : String(e)}`);
      }
    }
  }
  /** The session records' events log: appended at once, so the lines of a host that exits right after are kept. */
  readonly trace = eventsLog(() => join(this.recordsDir(), "events.log"));
  readonly attachRecords = activationRecords<import("./sessions/attach.js").AttachRecords[string]>(this.recordsDir, this.recordsFolder, "attach", this.windowMark, (l) => (this.trace(l), this.log(l)), (l) => this.trace(l));
  /** The session tabs' processes, as the attach terminals'. */
  readonly tabRecords = activationRecords<import("./sessions/open-tabs.js").TabRecords[string]>(this.recordsDir, this.recordsFolder, "tabs", this.windowMark, (l) => (this.trace(l), this.log(l)), (l) => this.trace(l));
  log(line: string): void {
    this.out.appendLine(`${new Date().toISOString()} ${line}`);
  }
  extensionInstalled(id: string): boolean | undefined {
    if (vscode.extensions.getExtension(id) !== undefined) return true;
    // a desktop window that is remote itself (WSL, SSH, a container) runs its workbench there and does not see the local UI
    // extensions: it cannot tell. A browser window (code-server) has a remoteName too, but it can never open an ssh-remote: no.
    return vscode.env.remoteName && vscode.env.uiKind === vscode.UIKind.Desktop ? undefined : false;
  }
  async openRemoteFolder(authority: string, path: string): Promise<void> {
    await vscode.commands.executeCommand("vscode.openFolder", vscode.Uri.from({ scheme: "vscode-remote", authority, path }), { forceNewWindow: true });
  }
  async runExternal(extensionId: string, command: string): Promise<boolean> {
    if (!vscode.extensions.getExtension(extensionId)) return false;
    await vscode.commands.executeCommand(command);
    return true;
  }
}

/** The session-terminal members the controller binds only when present: a member lost here would switch its part off silently. */
const SESSION_HOST_MEMBERS: ReadonlyArray<keyof VsHost> = ["answerPresence", "okNotice", "viewAway", "claimEnd", "endedTo", "sessionTerminal", "sessionTab", "endOwnAttach", "attachTerminalState", "reconnectedTerminal", "reconnectedTab", "tabProcessState", "attachRecords", "tabRecords", "windowMark", "tabProcessStart", "trace", "sampleActivity"];
void SESSION_HOST_MEMBERS;
/** The events log of the session records (set at activate): deactivate writes its steps to it. */
let traceNow: ((line: string) => void) | undefined;
/** The records files' closing write (set at activate): deactivate stops the heartbeat with it. */
let closeRecordsNow: (() => void) | undefined;
let wb: Workbench | undefined;
let stdio: StdioTransport | undefined;
/** The viewers vendored from kton-web, read and tree-hashed once (src/packages/vendored.ts). */
let vendored: ReadonlyMap<string, ViewerTree> = new Map();
let builtin: MirrorPackage | undefined;
/** Builds are numbered: a setting changed twice in a row starts two, and only the last may run. */
let generation = 0;

async function build(host: VsHost): Promise<void> {
  const mine = ++generation;
  // the Archive pane in place of the Inbox and Decisions panes (package.json's when): before anything that may end the build early
  void vscode.commands.executeCommand("setContext", "kton.archive", archiveKey() !== "");
  wb?.stop();
  wb = undefined;
  stdio?.dispose();
  stdio = undefined;
  // a chat window runs no workbench; one waiting for a hand-off starts it when the wait ends without one
  if (chatOnly || awaitingHandoff) return;
  const folder = vscode.workspace.workspaceFolders?.[0]?.uri.fsPath;
  const cfg = vscode.workspace.getConfiguration("kton");
  if (!folder) {
    host.setStatus("identity", "kton: open a folder");
    return;
  }
  await host.hostActions.setFolder(folder);
  const hint = await readIdentityHint(folder);
  // a hand-off that arrived meanwhile (or a newer build): nothing more of this one
  if (mine !== generation) return;
  // Keys come only from the settings: a missing one stays missing (no fallback to the other key or to
  // the identity file's name).
  const personKey = cfg.get<string>("identity.personKey") || "";
  const agentKey = cfg.get<string>("identity.agentKey") || "";
  const executable = windowSettings.now().cockpitPath;
  const timeout = Math.max(1, cfg.get<number>("cockpit.timeoutSeconds") ?? 120);
  // the command line (default), or the frontend protocol: cockpit serve --stdio (SPEC §12.5, cockpit v0.5.6)
  // every session command with the folder's session home its host.json names (read at each call: host-config may write it later)
  const opts = { executable, cwd: folder, timeoutMs: timeout * 1000, sessionEnv: () => folderSessionHome(folder) };
  // the Status button's bare `cockpit` is this one
  statusCockpit = { executable, cwd: folder };
  // one ask queue per window: at most 2 reads of the cockpit at a time, a cold index awaited by one (transport/gate.ts)
  const gate = new AskGate();
  const startLog = new StartLog((l) => host.log(l), Date.now, firstBuild ? activatedAt : Date.now());
  gate.onTimed = (t) => startLog.note(t);
  startLog.step("the window reads its settings and keys");
  // change events (SPEC §12.5) on the frontend protocol only; kton.poll.events: false keeps the poll
  const pollEvents = cfg.get<boolean>("poll.events") ?? true;
  // serve pulls the federation sources itself when the cockpit can (federation.pull): the same interval setting, never under 10 s; 0 asks for none
  const pullSeconds = Math.max(0, cfg.get<number>("federation.pullSeconds") ?? 60);
  const raw = cfg.get<string>("cockpit.transport") === "stdio" ? (stdio = new StdioTransport({ ...opts, events: pollEvents ? (pullSeconds > 0 ? { pullMs: Math.max(10_000, pullSeconds * 1000) } : true) : false })) : new CliTransport(opts);
  const transport = gated(raw, gate);
  // the reads no view waits for (version, doctor, the template list) go in the gate's background lane
  const background = gatedBackground(raw, gate);
  // what the window waits for: the status bar and a banner in every view
  host.watchIndex(gate);
  if (stdio) {
    // kton-review W1 on #196: an answer to a request already failed came after all. A say among them may have
    // signed: name the claim and refresh, so the claim shows (it is never signed again).
    stdio.onLateAnswer = (a) => {
      const n = lateNotice(a);
      host.log(n.log);
      if (n.info) {
        if (n.warn) void vscode.window.showWarningMessage(n.info);
        else host.info(n.info);
      }
      if (n.refresh) void wb?.refreshNow();
    };
  }
  // Each key's id from its public half in the keyring (never a label), checked against doctor's answer
  // when doctor speaks for the same key. Without a person key id only person tiers count as persons.
  // The doctor report is the one the last start kept (none at the first start); it is read again in the background after the first view.
  const doctorKept = new CachedRead<DoctorReport>(host.memo, "kton.startup.doctor");
  const templatesKept = new CachedRead<TemplateInfo[]>(host.memo, "kton.startup.templates");
  const doctor: DoctorReport | undefined = doctorKept.get();
  const [pk, ak] = await Promise.all([claimKeyId(hint, personKey, doctor), claimKeyId(hint, agentKey, doctor)]);
  for (const [role, name, r] of [["person", personKey, pk], ["agent", agentKey, ak]] as const) {
    if (!name) continue;
    host.log(r.ok ? `${role} key ${name}: key id ${r.keyId} from ${name}-claims.pub${r.checkedByDoctor ? ", agrees with doctor" : ""}` : `${role} key ${name}: no key id (${r.why})`);
    if (!r.ok && role === "person" && hint) host.error(`The person key's id is unknown (${r.why}): only signers in kton.identity.personTiers count as persons here.`);
  }
  const identity: WindowIdentity = {
    hintName: hint?.sessionId ?? "",
    person: { role: "person", keyName: personKey, keyId: pk.ok ? pk.keyId : "" },
    agent: { role: "agent", keyName: agentKey, keyId: ak.ok ? ak.keyId : "" },
  };
  // After the first view's asks: the doctor report again. A key id that it settles differently from the kept one rebuilds the workbench once.
  let startKey: Promise<string> | undefined;
  const keyOnce = (): Promise<string> => (startKey ??= readStartupKey(background, folder));
  let doctorDone: Promise<void> | undefined;
  const doctorSettled = (): Promise<void> => (doctorDone ??= refreshDoctor());
  type Keys = readonly [typeof pk, typeof ak];
  const refreshDoctor = (): Promise<void> =>
    settleDoctor<DoctorReport, Keys>({
      kept: doctorKept,
      usedKept: doctor !== undefined,
      key: keyOnce,
      read: () => background.doctor(),
      keysNow: [pk, ak],
      keysOf: async (r) => [await claimKeyId(hint, personKey, r), await claimKeyId(hint, agentKey, r)] as const,
      same: (a, b) => a.every((x, i) => { const y = b[i] as typeof x; return x.ok === y.ok && (!x.ok || !y.ok || x.keyId === y.keyId); }),
      current: () => mine === generation,
      // not awaited: a signature waiting for this read sees the new generation at once and stops (controller startupStale)
      rebuild: () => void build(host),
      log: (l) => host.log(l),
    });

  const queries = await loadQueries(cfg.get<string>("queries.dir") || `${folder}/.kton/queries`);
  const initial = cfg.get<string>("surfaces.current");
  // A newer build started while this one read its files: it owns the window (one poller, C1.6). A hand-off that arrived
  // meanwhile counts as one: this build's serve connection ends here (it was made after the hand-off's stop).
  if (mine !== generation) {
    if (raw instanceof StdioTransport) {
      raw.dispose();
      if (stdio === raw) stdio = undefined;
    }
    return;
  }
  const keySet = (cfg.get<string>("briefing.key") ?? "").trim();
  if (keySet && !archiveKey()) host.log(`kton.briefing.key is no key id (16 hex digits): ${keySet.slice(0, 40)}: the window has no Archive`);
  wb = new Workbench(transport, host, queries, identity, {
    ...DEFAULT_CONFIG,
    personTiers: cfg.get<string[]>("identity.personTiers") ?? [],
    personName: personNameOf(cfg.get<string>("identity.personName")),
    openedRefs,
    sideBarHide: (cfg.get<string[]>("sideBar.hide") ?? []).filter((x) => typeof x === "string"),
    cockpit: { executable: opts.executable, cwd: opts.cwd },
    hostName: hostname(),
    bringForward: (cfg.get<string[]>("sessions.bringForward") ?? []).filter((x) => typeof x === "string" && x !== ""),
    notifyNewMessages: cfg.get<boolean>("sessions.notifyNewMessages") ?? true,
    orphanLookSeconds: cfg.get<number>("sessions.orphanLookSeconds") ?? 60,
    leftOpenMinutes: cfg.get<number>("sessions.leftOpenMinutes") ?? 3,
    inboxAreas: (cfg.get<string[]>("inbox.areas") ?? []).filter((x) => typeof x === "string" && x !== ""),
    relayKeys: (cfg.get<string[]>("inbox.relayKeys") ?? []).filter((x) => typeof x === "string" && /^[0-9a-f]{16}$/.test(x)),
    testKeys: cfg.get<boolean>("identity.testKeys") ?? true,
    vendoredViewers: vendored,
    ...(builtin ? { builtinPackage: builtin } : {}),
    startLog,
    startup: { templates: templatesKept, background, key: keyOnce, doctorSettled, superseded: () => mine !== generation },
    homeArchitecture: ((v) => (v === "on" || v === "off" ? v : "auto"))(cfg.get<string>("home.architecture")),
    // `index registries --json`: an unknown command or a nonzero exit (a refusal, a throw) means the cockpit lacks it
    architectureSupported: () => background.indexRegistries().then((o) => o.ok, () => false),
    pollSeconds: Math.max(1, cfg.get<number>("poll.seconds") ?? 30),
    federationPullSeconds: Math.max(0, cfg.get<number>("federation.pullSeconds") ?? 60),
    ...(stdio && (cfg.get<boolean>("poll.events") ?? true) ? { events: stdio } : {}),
    idle: idlePolicy(cfg.get<number>("poll.idleAfterMinutes") ?? 5, cfg.get<number>("poll.pauseAfterMinutes") ?? 30),
    // once per window: a rebuild after a changed setting does not open it again
    guardRules: guardRulesSetting(cfg.get<string>("home.guardRules")),
    askPending: () => gate.pending,
    openOnStart: firstBuild && (cfg.get<boolean>("home.openOnStart") ?? true),
    briefingKey: archiveKey(),
    briefingViews: (cfg.get<string>("home.openViewOnStart") ?? "").trim(),
    openViewOnStart: firstBuild ? (cfg.get<string>("home.openViewOnStart") ?? "").trim() : "",
    cockpitLabel: executable.split(/[\\/]/).pop() ?? executable,
    // surfaces are the group nodes of the session module's control tree, read through the cockpit (a cockpit without it: none)
    surfaceSource: new TreeSurfaces(() => background, (l) => host.log(l)),
    ...(initial ? { initialSurface: initial } : {}),
  });
  firstBuild = false;
  await wb.start(host.openPanels());
  // the idle backoff: a window without the focus slows its polls, then stops them (a tab left open polls for nobody)
  wb.setFocused(vscode.window.state.focused, vscode.window.state.active);
}
/** kton.briefing.key when it is a key id, else empty: the window has no Archive then */
function archiveKey(): string {
  const v = (vscode.workspace.getConfiguration("kton").get<string>("briefing.key") ?? "").trim();
  return isKeyId(v) ? v.toLowerCase() : "";
}
function guardRulesSetting(v: string | undefined): GuardMode {
  return GUARD_MODES.find((m) => m === v) ?? "onOpen";
}
/** the window's first workbench (kton.home.openOnStart applies to it only) */
let firstBuild = true;
/** this window was opened for a session's chat (a hand-off or an opening marker for its first folder): no workbench here */
let chatOnly = false;
/** what made it one: the opening marker at the start, or the hand-off */
let quietBy: QuietBy | undefined;
/** no cockpit configuration here, and a chat hand-off may still come: the workbench waits for the end of that wait */
let awaitingHandoff = false;
/** the git working tree's top level containing a folder (the cockpit's git backend's root); undefined outside one */
function gitRoot(dir: string): Promise<string | undefined> {
  return new Promise((r) => execFile("git", ["rev-parse", "--show-toplevel"], { cwd: dir, timeout: 10_000 }, (e, out) => r(e ? undefined : String(out).trim() || undefined)));
}

/** The session home a folder's host.json names (KTON_SESSION_HOME), {} when it names none or cannot be read. */
function folderSessionHome(folder: string): Record<string, string> {
  let config: HostConfig | undefined;
  try {
    config = parseHostConfig(readFileSync(join(folder, HOST_CONFIG_PATH), "utf8")).config;
  } catch {
    config = undefined;
  }
  return sessionHomeEnv(config);
}

/** The local Open conversation of a window that claimed an open request: the session's tabs over this window's cockpit, opened here. */
function claimedTabs(host: VsHost, t: CliTransport, folder: string, who: string, warn: (text: string) => void): OpenTabs {
  // cut off after its conversation is open: ended when idle and handed back after leftOpenMinutes, as in every window nobody looks at
  const here = host.answerPresence() === undefined ? new AnswerPresence(() => host.windowAnswers()) : undefined;
  return new OpenTabs(
    () => t,
    {
      openTab: (o) => host.sessionTab(o),
      warn,
      status: (x) => host.statusMessage(x),
      info: (x) => host.info(x),
      log: (l) => {
        host.trace(l);
        host.log(l);
      },
      endProcess: host.endTabProcess.bind(host),
      startOf: host.tabProcessStart.bind(host),
      records: host.tabRecords,
      window: host.windowMark,
      processState: host.tabProcessState.bind(host),
      dirs: host.sessionDirs,
      web: () => host.isWeb(),
      folder: () => folder,
      chatHere: host.sessionChatHere.bind(host),
      windowAnswers: () => host.windowAnswers(),
      sampleActivity: host.sampleActivity.bind(host),
      presence: () => host.answerPresence() ?? here?.presence() ?? { present: true, since: Date.now() },
      keepTakeWhileAway: true,
      leftOpenMs: () => {
        const m = vscode.workspace.getConfiguration("kton").get<unknown>("sessions.leftOpenMinutes");
        return (typeof m === "number" && m >= 1 ? m : 3) * 60_000;
      },
      endOwnChat: host.endOwnChat.bind(host),
      endLateChat: host.endLateChat.bind(host),
      claimEnd: host.claimEnd.bind(host),
    },
    () => who,
    () => undefined,
  );
}

/** when this window's extension began (the start's times count from it) */
let activatedAt = Date.now();

export async function activate(ctx: vscode.ExtensionContext): Promise<void> {
  activatedAt = Date.now();
  vendored = loadVendored(join(ctx.extensionUri.fsPath, "media", "kton-web"));
  builtin = loadBuiltin(join(ctx.extensionUri.fsPath, "media", "workbench"));
  const host = new VsHost(ctx);
  traceNow = (l) => host.trace(l);
  closeRecordsNow = () => host.closeRecords();
  // before anything is awaited: VS Code hands over the tabs of the last window as soon as this is registered
  ctx.subscriptions.push(vscode.window.registerWebviewPanelSerializer(VIEW_TAB, {
    deserializeWebviewPanel: async (panel, state) => {
      if (host.restoreTab(panel, state)) await wb?.restoreViews();
    },
  }));
  host.startHeartbeat();
  // from the start, in a chat window too: a window over SSH that is cut off leaves a mark for the others
  const openedFor = host.windowStarts();
  pruneMarks(join(ctx.globalStorageUri.fsPath, "chat-handoff"), Date.now());
  host.trace(`activate (activation ${host.windowMark})`);
  // which build runs here, from where: with two versions installed side by side (a remote server keeps the older one), the log says
  host.log(`kton workbench ${String((ctx.extension.packageJSON as { version?: unknown }).version ?? "?")} from ${ctx.extensionUri.fsPath}`);
  // a window opened for a session's chat (a hand-off from the window that took the session): open that chat once. Such a
  // window runs no workbench and is quiet. The window that opened it left an opening marker right before (the hand-off follows
  // only after the take): found at the start, the workbench never starts here. A hand-off found later (up to 120 s) in a
  // window without the marker stops the running workbench, and nothing of it stays on screen.
  const first = vscode.workspace.workspaceFolders?.[0]?.uri.fsPath;
  const opening = first ? windowSettings.takeOpening(chatHandoffs(ctx), first, Date.now()) : ({ kind: "none" } as const);
  if (opening.kind === "stale") host.log(`opening marker for ${first}: ${opening.why}, removed and ignored`);
  let opened: string | undefined;
  if (opening.kind === "fresh") {
    chatOnly = true;
    quietBy = "opening";
    opened = opening.session;
    host.beQuiet(opening.session);
    host.log(`opened by Open conversation for session ${opening.session}: this window stays quiet, its hand-off follows`);
    const used = windowSettings.now().used;
    if (used.length) host.log(`settings from the window that opened this one, where this window sets none: ${used.join(", ")}`);
  }
  // a window opened by Open conversation on another machine: the request the first window left here for this folder is claimed,
  // and this window opens that conversation itself (quiet, as one opened by an opening marker); none: it starts as before
  if (!chatOnly && first) {
    const kton = vscode.workspace.getConfiguration("kton");
    const t = new CliTransport({ executable: windowSettings.now().cockpitPath, cwd: first, timeoutMs: Math.max(1, kton.get<number>("cockpit.timeoutSeconds") ?? 120) * 1000, sessionEnv: () => folderSessionHome(first) });
    // the folder's session home as its host.json names it (session host-config): the request was recorded there
    const home = folderSessionHome(first);
    const claim = await claimAtStart(t, first, (l) => host.log(l), home);
    if (claim) {
      chatOnly = true;
      quietBy = "request";
      opened = claim.session;
      const who = (await readIdentityHint(first))?.sessionId ?? "";
      void openClaimed(claim, {
        quiet: (session) => host.beQuiet(session),
        log: (l) => host.log(l),
        tabs: (warn) => claimedTabs(host, t, first, who, warn),
        warn: (x) => host.quietWarning(x),
        refused: (session, why) => host.quietRefused(session, why),
      }).catch((e: unknown) => host.log(`session ${claim.session}: its conversation did not open here: ${e instanceof Error ? e.message : String(e)}`));
    }
  }
  let activated = false;
  const handed = host.openHandedChat((session) => {
    quietBy = "hand-off";
    opened = session;
    host.beQuiet(session);
    if (chatOnly) return;
    chatOnly = true;
    if (!activated) return;
    generation++;
    const had = wb !== undefined || stdio !== undefined || !awaitingHandoff;
    awaitingHandoff = false;
    wb?.stop();
    wb = undefined;
    stdio?.dispose();
    stdio = undefined;
    host.log(had ? CHAT_WINDOW_LATE_LOG : CHAT_WINDOW_LOG);
  });
  ctx.subscriptions.push({ dispose: () => handed.stop() });
  if (first) ctx.subscriptions.push(host.takeLateHandoffs(first, () => handed.waiting()));
  // the marker, the request and a hand-off that is there already are read. One that comes later ends the rule for its conversation
  // then (opensHere); a restored tab's chat may have been ended before, which the log says
  openedFor(opened);
  const configured = chatOnly || !first || !handed.waiting() ? true : await cockpitConfigFound({ folder: first, env: process.env, exists: existsSync, gitRoot });
  // read after the look for the configuration: a hand-off found meanwhile counts as found at the start
  const at = workbenchAtStart({ handed: chatOnly, waiting: handed.waiting(), folder: first, cockpitConfig: configured });
  activated = true;
  if (at.start === "never") host.log(at.log);
  if (at.start === "after the wait") {
    awaitingHandoff = true;
    host.log(at.log);
  }
  // the end of the wait: no hand-off came to a window that waited for it, or to one quiet by its opening marker alone
  void handed.done.then((result) => {
    const next = workbenchAtWaitEnd({ quietBy, awaiting: awaitingHandoff, result });
    if (!next.start) return;
    host.log(next.log);
    if (quietBy === "opening") {
      quietBy = undefined;
      chatOnly = false;
      host.endQuiet();
    }
    awaitingHandoff = false;
    void build(host);
  });
  // H13: the sandboxed Mermaid frame from 127.0.0.1, reached through asExternalUri; without it diagrams say why
  try {
    const m = await startMermaidServer(join(ctx.extensionUri.fsPath, "media", "kton-web"));
    ctx.subscriptions.push({ dispose: () => m.close() });
    // map the server's root (code-server maps a port to its /proxy/<port>/ path), then name the frame below it
    const root = (await vscode.env.asExternalUri(vscode.Uri.parse(`http://127.0.0.1:${m.port}/`))).toString(true);
    host.mermaidFrame = new URL("mermaid/frame.html", root.endsWith("/") ? root : `${root}/`).toString();
    host.out.appendLine(`the Mermaid frame: ${host.mermaidFrame}`);
  } catch (e) {
    host.out.appendLine(`the Mermaid frame is not served: ${(e as Error).message}`);
  }
  host.sideBar = new VsSideBar(ctx, () => wb);
  ctx.subscriptions.push(
    // the Guard rules node asks its rules when it is expanded (kton.home.guardRules)
    (() => {
      const v = vscode.window.createTreeView("ktonWorkbench.home", { treeDataProvider: host.trees.home });
      host.views.set("home", v);
      v.onDidExpandElement((e) => void wb?.nodeToggled(e.element.id, true));
      v.onDidCollapseElement((e) => void wb?.nodeToggled(e.element.id, false));
      return v;
    })(),
    // evidence on demand: files as they were at a commit, from the local mirrors, read-only (no worktree)
    vscode.workspace.registerTextDocumentContentProvider(SRC_SCHEME, {
      provideTextDocumentContent: async (uri) => {
        const t = targetOf({ path: uri.path, query: uri.query, fragment: uri.fragment });
        if (typeof t === "string") return `not shown: ${t}`;
        const r = await readAtCommit(sourcesDir(), t, sourceAliases());
        return "bytes" in r ? r.bytes.toString("utf8") : r.why;
      },
    }),
    // the signed version of a file (B11): the bytes the host checked against the claim's hash, read-only
    vscode.workspace.registerTextDocumentContentProvider(SIGNED_SCHEME, { provideTextDocumentContent: (uri) => host.signedBytes.get(uri.query)?.toString("utf8") ?? "not shown: this signed version is no longer held" }),
    // declarations of admitted packages (the architecture view): read-only text
    vscode.workspace.registerTextDocumentContentProvider(DECL_SCHEME, { provideTextDocumentContent: (uri) => host.texts.get(uri.path) ?? "not shown: this text is no longer held" }),
    // run artifacts: read-only, each read checked against the claim's sha256
    vscode.workspace.registerFileSystemProvider(ART_SCHEME, new ArtifactFs(), { isReadonly: true, isCaseSensitive: true }),
    (() => {
      const v = vscode.window.createTreeView("ktonWorkbench.inbox", { treeDataProvider: host.trees.inbox });
      host.views.set("inbox", v);
      return v;
    })(),
    // the Decisions view: its badge counts the decisions waiting for this person
    (() => {
      const v = vscode.window.createTreeView("ktonWorkbench.decisions", { treeDataProvider: host.trees.decisions });
      host.views.set("decisions", v);
      return v;
    })(),
    (() => {
      const v = vscode.window.createTreeView("ktonWorkbench.archive", { treeDataProvider: host.trees.archive });
      host.views.set("archive", v);
      return v;
    })(),
    ...workbenchCommands(() => wb).map(([id, run]) => vscode.commands.registerCommand(id, run as (...args: unknown[]) => unknown)),
    vscode.window.onDidChangeWindowState((st) => (host.statusLine.focused(host.inFront()), wb?.setFocused(st.focused, st.active))),
    ...statusTab((l) => host.log(l)),
    // an approved file edited, created or deleted: the approval markers are asked again once the changes stop (.kton/ and .git/ are the controller's to ignore)
    ...((): vscode.Disposable[] => {
      const changed = (u: vscode.Uri) => wb?.workspaceFileChanged(vscode.workspace.asRelativePath(u, false));
      const watcher = vscode.workspace.createFileSystemWatcher("**/*");
      return [watcher, watcher.onDidChange(changed), watcher.onDidCreate(changed), watcher.onDidDelete(changed), vscode.workspace.onDidSaveTextDocument((d) => changed(d.uri))];
    })(),
    // A changed setting (cockpit path, queries, surfaces, keys) rebuilds the workbench in place.
    vscode.workspace.onDidChangeConfiguration((e) => {
      if (e.affectsConfiguration("kton")) void build(host);
    }),
  );
  // a window quiet since its start: its views and side bar exist only now
  if (host.quiet) host.applyQuiet();
  await build(host);
}

/**
 * The Sessions view's Status button: kton.sessions.statusCommand (an argv) run in the window's folder, its output read-only in an editor
 * tab titled Status, whose Refresh runs it again (src/sessions/status-command.ts). An empty setting hides the button.
 */
/** The window's cockpit as the last build set it up (kton.cockpit.path): a bare `cockpit` in kton.sessions.statusCommand runs it. */
let statusCockpit: StatusCockpit | undefined;
function statusTab(log: (line: string) => void): vscode.Disposable[] {
  const uri = vscode.Uri.from({ scheme: STATUS_SCHEME, path: "Status" });
  const changed = new vscode.EventEmitter<vscode.Uri>();
  let text = "";
  const argvNow = (): string[] | undefined => statusArgv(vscode.workspace.getConfiguration("kton.sessions").get<unknown>("statusCommand"));
  const shown = (): void => void vscode.commands.executeCommand("setContext", "kton.sessionsStatus", argvNow() !== undefined);
  shown();
  const run = async (): Promise<void> => {
    const argv = argvNow();
    const folder = vscode.workspace.workspaceFolders?.[0]?.uri.fsPath;
    if (!argv || !folder) return;
    text = `$ ${argv.join(" ")}    (running…)\n`;
    changed.fire(uri);
    const line = statusRun(argv, folder, statusCockpit);
    const r = await runStatus(line.argv, line.cwd, undefined, line.env);
    text = statusText(line.argv, r, new Date());
    changed.fire(uri);
    log(`status: ${line.argv.join(" ")} (in ${line.cwd}): ${r.why ?? `exit ${r.code ?? "?"}`}${r.cut ? " (output cut at 1 MB)" : ""}`);
  };
  return [
    changed,
    vscode.workspace.registerTextDocumentContentProvider(STATUS_SCHEME, { onDidChange: changed.event, provideTextDocumentContent: () => text }),
    vscode.commands.registerCommand("ktonWorkbench.sessionsStatus", async () => {
      const done = run();
      await vscode.window.showTextDocument(uri, { preview: false });
      await done;
    }),
    vscode.commands.registerCommand("ktonWorkbench.sessionsStatusRefresh", () => run()),
    vscode.workspace.onDidChangeConfiguration((e) => (e.affectsConfiguration("kton.sessions.statusCommand") ? shown() : undefined)),
  ];
}

export function deactivate(): void {
  // the window goes (a reload or a closed browser tab): its attach terminals end, its conversation tabs are left for a reload.
  // All synchronous (the host exits within milliseconds): no await, promise or timer before the end of the attach processes.
  traceNow?.(`deactivate entered (workbench ${wb ? "set" : "not set"})`);
  try {
    wb?.stop(true);
  } catch (e) {
    traceNow?.(`deactivate: stop threw: ${e instanceof Error ? e.message : String(e)}`);
  }
  traceNow?.("deactivate: workbench stopped");
  try {
    closeRecordsNow?.();
    traceNow?.("deactivate: records say closing");
  } catch (e) {
    traceNow?.(`deactivate: closing the records threw: ${e instanceof Error ? e.message : String(e)}`);
  }
  try {
    stdio?.dispose();
  } catch {
    // a transport that is going away
  }
  traceNow?.("deactivate done");
}
