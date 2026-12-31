// The UI host port: the only place the shell touches VS Code. The controller talks to this
// interface, so it is unit-tested with a fake host and runs in VS Code through src/extension.ts.

export interface TreeNode {
  readonly id: string;
  readonly label: string;
  readonly description?: string;
  readonly tooltip?: string;
  readonly children?: readonly TreeNode[];
  /** Command run when the node is clicked. */
  readonly command?: { readonly id: string; readonly args: readonly unknown[] };
  /** Shown but not usable (e.g. a later fold-in); the tooltip says why. */
  readonly disabled?: boolean;
  /** Starts folded (a node whose opening does work); the others with children start open. */
  readonly collapsed?: boolean;
  /** VS Code's contextValue: which menu entries a node has (the side-bar trees list the acts allowed on a row) */
  readonly contextValue?: string;
  /** a codicon the node shows (`warning` is drawn in the warning colour): a row or group that could not be read */
  readonly icon?: string;
  /** what a screen reader says for the node (VS Code's accessibilityInformation.label) */
  readonly accessibilityLabel?: string;
}

export type StatusId = "identity" | "mode" | "poll" | "jobs" | "decisions" | "surface" | "slots" | "index" | "transport" | "warning" | "problems";
export type ViewId = "home" | "inbox" | "decisions" | "archive";

import type { LeafViewer, LoadedViewer } from "../packages/model.js";

export interface UiHost {
  /**
   * A composition panel (C1.5 v3): kton-web's composition frame with the host-owned CSP. The host serves the
   * checked bytes of these viewer trees and nothing else; `urls` says where each module is (the plan the frame
   * gets names those). Messages from the frame arrive after this returns (it loads first). `restorable`: a package's view,
   * whose tab a window reload brings back (takeRestored).
   */
  showComposition(key: string, title: string, viewers: readonly LoadedViewer[], onMessage: (msg: unknown) => void, restorable?: boolean): { post: (msg: unknown) => void; urls: ReadonlyMap<string, string>; onVisible?(cb: (visible: boolean) => void): void; onClosed?(cb: () => void): void };
  /** A leaf panel: the vendored viewer's own page (tree-checked against the package's pin), the host's head and CSP. */
  showLeaf(key: string, title: string, leaf: LeafViewer, onMessage: (msg: unknown) => void): { post: (msg: unknown) => void };
  /**
   * An empty text hides the item (the warning item shows only while an ask carries a warning). `tone: "warning"`: the
   * item in the status bar's warning colour (the own-key warning, a failed identity check); absent: the plain item.
   */
  setStatus(id: StatusId, text: string, tooltip?: string, command?: string, tone?: "warning" | "error"): void;
  setTree(view: ViewId, nodes: readonly TreeNode[]): void;
  /**
   * The count badge on the Decisions view (0: no badge), with what it counts; absent on a host without badges. Only one
   * view has one, the Decisions view, or Home in a window with an Archive (it has no Decisions view): VS Code shows ONE badge on the workbench's container, the one set last, so every other view says its count in its description.
   */
  setBadge?(view: "decisions" | "home", count: number, tooltip: string): void;
  /**
   * Show a panel with HTML. Messages from the page come back through `onMessage`. Pages are untrusted:
   * the controller treats every message as an intent and validates it.
   */
  /** reveal false: render in place without moving the focus to it. */
  showPanel(key: string, title: string, html: string, onMessage?: (msg: unknown) => void, reveal?: boolean): void;
  /** A message to the page of an open panel (the compose page's live check and insertion); absent: the page works without them. */
  postToPanel?(key: string, msg: unknown): void;
  /** The Insert reference pick (D25): items with separators; the chosen item's full id, or undefined. */
  pickReference?(title: string, placeholder: string, items: readonly import("./refs.js").RefPickItem[], active?: string): Promise<string | undefined>;
  /** The newest commits of a mirror (read-only git over kton.sources.dir); a folder with no git is "no mirror" (why), never an error. */
  recentCommits?(repo: string, branch: string | undefined, n: number): Promise<{ commits: import("./sources.js").CommitFact[] } | { why: string; reason?: import("./sources.js").NoMirrorReason }>;
  /** VS Code's file pick over the workspace: the chosen file as a repo-relative path (a file outside the workspace is refused, said); undefined: cancelled. */
  pickFile?(): Promise<string | undefined>;
  /** Whether a plain repo-relative path is a file of the workspace. */
  fileExists?(path: string): Promise<boolean>;
  /** One commit of a mirror by its full id, or undefined when this host does not have it. */
  commitFact?(repo: string, sha: string): Promise<import("./sources.js").CommitFact | undefined>;
  /** The keys of the panels shown with showPanel that are still open. */
  openPanels(): string[];
  /** This window's own state, kept over a reload (never a registry). Absent: nothing is kept. */
  readonly memo?: { get(key: string): unknown; set(key: string, value: unknown): void };
  /** The keys of view tabs a window reload brought back that nobody has filled yet; each is given once. Absent: none come back. */
  takeRestored?(): string[];
  /** Open a file as it was at a commit, read-only (kton-src), at its line; says what was opened or why not. */
  openSource?(t: import("./sources.js").SourceTarget): Promise<string>;
  /** Show text read-only beside the view (a declaration of an admitted package, a query): says what was opened. */
  openText?(title: string, text: string, language: string): Promise<string>;
  /** Whether an approval on one commit holds at another (read-only git over the mirrors, kton.sources.dir). */
  approvalStaleness?(repo: string, approved: string, head: string, paths: readonly string[]): Promise<import("./sources.js").Staleness>;
  /** The commits between two commits that touched a test file or a helper it imports (read-only git over the mirrors). */
  changesBetween?(repo: string, from: string, to: string, path: string): Promise<import("./sources.js").Changes>;
  /** The commits under a rerun at head since the last reviewed state, each with its review (read-only git over the mirrors). */
  reviewedState?(repo: string, head: string, reviewOf: (sha: string) => string | undefined, base?: string): Promise<import("./sources.js").ReviewedState | { why: string }>;
  /** A run artifact's bytes as a data URL for a thumbnail, only after its sha256 checks (undefined: not shown). */
  artifactThumb?(t: import("./artifacts.js").ArtifactTarget): Promise<string | undefined>;
  /** host@1: this window's host-action config (.kton/local/host.json), what runs a line it maps, and a terminal for the other kind. */
  readonly hostActions?: import("../host-actions.js").HostBackend;
  /** The side-bar trees (src/side-bar.ts): six slot views in the kton container; absent on a host without them. */
  readonly sideBar?: import("../side-bar.js").SideBarPort;
  /** A run artifact, read-only, checked against its sha256: "Opened …" / "Shown …" when shown, else why not. */
  openArtifact?(t: import("./artifacts.js").ArtifactTarget): Promise<string>;
  /**
   * The sign dialog for a person-key signature (C1.4, O1): resolves true only after the person ticked
   * "I know I sign this now as <person>" and pressed Sign with a deliberate act. Enter, Escape and
   * closing the dialog never sign.
   */
  /** `view`: the plan and the shown signer, for the structured dialog; the detail is the same plan as text. */
  /** With a note field in `view` (SignView.note): Sign resolves `{ note }`, the text typed into the dialog (maybe empty). */
  signDialog(dialogId: string, title: string, detail: string, person: string, view?: import("./pages.js").SignView): Promise<boolean | { readonly note: string }>;
  /**
   * What became of the signature the sign dialog `dialogId` asked for, shown in that dialog only (S7.3: a timeout
   * shows as failed there, and the registry decides whether a claim exists).
   * `opts.close`: a clean success (a plain "Signed …"): the dialog says it closes, closes itself after 2 s unless the person
   * keeps it open (Keep open, a click, a selection), and the Decisions view takes the focus. Never for an unknown, failed,
   * pending or stored-but-refused outcome: those stay open until the person closes them.
   */
  signOutcome(dialogId: string, ok: boolean, text: string, note?: { readonly text: string; readonly tone: "muted" | "warning" }, opts?: { readonly close?: boolean }): void;
  /** The key of the view or page in front, if one of the workbench's is. */
  activePanel?(): string | undefined;
  /** When this signed dialog closes, by itself or by the person, and it was in front: the panel `key` comes to the front, if it is still open. */
  afterSigning?(dialogId: string, key: string): void;
  /** Close a panel shown with showPanel (a sent compose form). */
  closePanel(key: string): void;
  /** `preselect`: the item the quick pick starts on (an item of `items`); Enter takes it */
  pick(title: string, items: readonly string[], preselect?: string): Promise<string | undefined>;
  input(prompt: string, value?: string): Promise<string | undefined>;
  /**
   * The list of the window's problems (D15): a quick pick titled "Workbench problems" with the title buttons Copy all and Open the log,
   * and the item buttons Copy details and Hide until it changes. `view()` is read again after each action; Enter on an item copies it.
   * Absent on a host without it.
   */
  showProblems?(v: ProblemsList): void;
  /** The window's visible problems, for the support file (kton.support.viewFile): `problems: {count, items}`. Absent on a host without it. */
  setProblems?(v: { readonly count: number; readonly items: ReadonlyArray<{ readonly kind: string; readonly where: string; readonly message: string }> }): void;
  /** Text on the clipboard. */
  copyText?(text: string): Promise<void>;
  /**
   * What came of a copy: shown as "Details copied" only when the write succeeded; else "Could not copy: <reason>" with Open the log and
   * Show details (the text in a read-only tab). Absent on a host without it (the controller says it with info/error).
   */
  copyResult?(r: { readonly ok: true } | { readonly ok: false; readonly reason: string }, text: string): void;
  /** The output channel, shown. */
  openLog?(): void;
  /**
   * The quick pick of a run's artifacts for an evidence field (B12): the items as built (src/ui/evidence.ts), one or several chosen.
   * Resolves the chosen items (a "(none)" item, a removed one), or undefined when dismissed. Absent on a host without it: the act is refused.
   */
  pickEvidence?(pick: import("./evidence.js").EvidencePick, o: { readonly many: boolean }): Promise<readonly import("./evidence.js").EvidenceItem[] | undefined>;
  /** Whether a run artifact's bytes hash to the sha256 its claim names: "ok", "no-folder" (no artifacts folder in this window), or why not. */
  verifyArtifact?(t: import("./artifacts.js").ArtifactTarget): Promise<"ok" | "no-folder" | { readonly why: string }>;
  info(text: string): void;
  /** An information message with an OK button: it stays among the notifications until it is answered. */
  okNotice?(text: string): void;
  /** A warning toast (the warning colour's place); absent on a host without it: the controller says it with info. */
  warn?(text: string): void;
  error(text: string): void;
  /** The local output channel (O7): ask calls and refused intents, never signed. */
  log(line: string): void;
  /** The commit a named checkout's HEAD is at (read-only git over the mirrors, kton.sources.dir); option approvalLines. */
  sourceHead?(repo: string): Promise<string | undefined>;
  /** A text file of a named checkout at a commit (read-only git over the mirrors); option approvalLines. */
  sourceText?(repo: string, commit: string, path: string): Promise<string | undefined>;
  /** The repository root this window works on (where `.kton/` is), when it has one. */
  readonly repoRoot?: string | undefined;
  /** Open a signed version's verified bytes read-only in an editor tab (a virtual document, never the working file). */
  openSigned?(a: { readonly title: string; readonly name: string; readonly hex: string; readonly bytes: Buffer; /** the Claim page is wide enough for the tab beside it */ readonly beside: boolean }): Promise<string>;
  /** A diff: the signed version (left, read-only) against the working file (right). */
  compareSigned?(a: { readonly title: string; readonly name: string; readonly hex: string; readonly bytes: Buffer; readonly working: string; readonly beside: boolean }): Promise<string>;
  /** Run `work` while a visible, non-blocking "working" notice shows `title` (VS Code: a progress notification). */
  progress?<T>(title: string, work: () => Promise<T>): Promise<T>;
  /** A short message in the status bar, gone after a few seconds; no toast. A new one replaces it; an empty text clears it. */
  /** a status bar message; a new one replaces it, "" clears it. sticky: kept until replaced or cleared (else a few seconds). onlyIf: clears or replaces only while that text is shown. untilFront: kept until the window is in front, a few seconds from then */
  statusMessage?(text: string, o?: { readonly sticky?: boolean; readonly onlyIf?: string; readonly untilFront?: boolean }): void;
  /** a notice the window can close again (a progress notification): for a wait that ends by itself */
  waitNotice?(text: string): { close(): void };
  /** A warning message (a refused act the person should read). */
  warning?(text: string): void;
  /**
   * Whether an extension is installed (a window on another machine needs Remote - SSH). undefined: this window cannot tell, as one
   * that runs on another machine itself (WSL, SSH, a container) does not see the local VS Code's UI extensions.
   */
  extensionInstalled?(id: string): boolean | undefined;
  /** A new window on a folder of another machine (`vscode-remote://<authority><path>`): its workbench runs there. */
  openRemoteFolder?(authority: string, path: string): Promise<void>;
  /** A tab in the editor area running a program in a folder (a session opened here, src/sessions/open-tabs.ts). */
  sessionTab?(o: { title: string; tooltip: string; cwd: string; program: string; args: readonly string[]; env?: Readonly<Record<string, string>> }): import("../sessions/open-tabs.js").OpenedTab;
  /** A toast with one button: true when the person chose it. */
  toast?(text: string, button: string): Promise<boolean>;
  /** Show the Inbox view. */
  openInbox?(): void;
  /** Whether the window runs in a browser (VS Code's uiKind Web, code-server): a second window is a second browser tab, and a window on the session's folder opens its chat here. */
  isWeb?(): boolean;
  /** The chat on a conversation in THIS window (the configured chat open command), its process watched; throws when it did not resume. */
  sessionChatHere?(id: string, session: string): Promise<import("../sessions/open-tabs.js").OpenedTab>;
  /** Whether the window still answers this process (a window closed over SSH does not). */
  windowAnswers?(): Promise<boolean>;
  /**
   * Whether this window still answers, and since when not, for a window whose process runs on another machine or in a container (it
   * lives on when the window is cut off); undefined for any other.
   */
  answerPresence?(): import("../sessions/open-tabs.js").ClientPresence | undefined;
  /** End this window's own chats on a conversation; the pid to wait for, undefined when none runs. */
  endOwnChat?(id: string): number | undefined;
  /** End a chat on a conversation that starts here late, after its session was handed back, until `stop`. */
  endLateChat?(id: string, session: string, stop: () => boolean): void;
  /** Whether the window that shows the conversation of process `pid` says it lost its connection (src/sessions/window-marks.ts). */
  viewAway?(pid: number): boolean;
  /** Claim the end of a conversation's process: false when another window ends it and hands its session back. */
  claimEnd?(pid: number, start?: string, ended?: import("../sessions/window-marks.js").EndedChat): boolean;
  /** where the session of a conversation went that another window ended */
  endedTo?(pid: number, start: string): "window" | "terminal" | undefined;
  /** A terminal of this window showing a session (its attach line, src/sessions/attach.ts); its first error line is reported when it ends. */
  sessionTerminal?(o: { readonly name: string; readonly argv: readonly string[]; readonly env: Readonly<Record<string, string>>; readonly cwd?: string }): import("../sessions/attach.js").AttachedTerminal;
  /** End a session tab's process a reload left, only while its command line names the conversation (src/sessions/end-process.ts). */
  endTabProcess?(pid: number, mark: string, start?: string): import("../sessions/open-tabs.js").Ended;
  /** A session tab's process start time (recorded beside its pid). */
  tabProcessStart?(pid: number): string | undefined;
  /** The agent extension's chat in a second window on a session's folder (undefined: no chat set here; the terminal tab is used). */
  sessionChat?(): import("../sessions/chat-handoff.js").ChatWindow | undefined;
  /** The folder each session opened in last (this window's own state). */
  readonly sessionDirs?: { get(session: string): string | undefined; set(session: string, dir: string): void };
  /** A chat that ran on over a reload, watched again while its process (same start time) still resumes the conversation. */
  adoptChat?(id: string, pid: number, start?: string): import("../sessions/open-tabs.js").OpenedTab | undefined;
  /** The session tabs' processes this window remembers (its own state). */
  readonly tabRecords?: NonNullable<import("../sessions/open-tabs.js").TabHost["records"]>;
  /** The attach terminals' processes, in the window's own state: the next start adopts those a reload reconnected. */
  readonly attachRecords?: NonNullable<import("../sessions/attach.js").AttachHost["records"]>;
  /** End an attach terminal this activation started (its client with it) as the window closes. */
  endOwnAttach?(pid: number, session: string, start?: string): import("../sessions/open-tabs.js").Ended;
  /** Whether a recorded attach terminal's process still runs that session's attach line (never ends it). */
  attachTerminalState?(pid: number, session: string, start?: string): import("../sessions/end-process.js").ProcessState;
  /** This window's terminal whose process is `pid` (a reload reconnected it), as an attach terminal; undefined when there is none. */
  reconnectedTerminal?(pid: number, session: string, name?: string): Promise<import("../sessions/attach.js").AttachedTerminal | undefined>;
  /** Whether a recorded conversation process still runs it (never ends it). */
  tabProcessState?(pid: number, mark: string, start?: string): import("../sessions/end-process.js").ProcessState;
  /** This window's terminal whose process is `pid` (a reload reconnected it), as a session tab; undefined when there is none. */
  reconnectedTab?(pid: number, mark: string): Promise<import("../sessions/open-tabs.js").OpenedTab | undefined>;
  /** A sample of a process and its descendants, to tell a turn by what they do (src/sessions/activity.ts). */
  sampleActivity?(pid: number): import("../sessions/activity.js").ActivitySample | undefined;
  /** A diagnostic line appended at once to the session records' events log (src/sessions/events-log.ts). */
  trace?(line: string): void;
  /** This activation of the window: a recorded terminal of another one is an earlier window's. */
  readonly windowMark?: string;
  /** code-server's heartbeat file (`<user-data-dir>/heartbeat`): while it can be read, its mtime says whether a client is connected. */
  readonly heartbeatFile?: string;
  /** Run another extension's command if that extension is installed; false if it is not. */
  runExternal(extensionId: string, command: string): Promise<boolean>;
}

/** What the problems pick shows and does (see UiHost.showProblems). */
export interface ProblemsList {
  readonly view: () => ReadonlyArray<{ readonly key: string; readonly label: string; readonly description: string; readonly detail: string }>;
  /** Enter on an item, or its Copy details button: the details are copied and "Details copied" shown. */
  readonly copy: (key: string) => void;
  readonly hide: (key: string) => void;
  readonly copyAll: () => void;
  readonly openLog: () => void;
}
