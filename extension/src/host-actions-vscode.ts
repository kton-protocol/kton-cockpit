// The VS Code side of host actions: the window config file watched for changes, a plain action run as a process, and a
// terminal for the other kind. Thin on purpose: the behaviour (parsing, filling, quoting, running) is host-actions.ts.
import * as vscode from "vscode";
import { readFile } from "node:fs/promises";
import { join } from "node:path";
import { HostSources } from "./host-sources.js";
import { captureCommand, HOST_CONFIG_PATH, NO_HOST_CONFIG, parseHostConfig, runCommand, WindowHostConfig, type HostBackend, type HostCommand, type HostConfig, type SessionCockpit } from "./host-actions.js";

export class VsHostActions implements HostBackend {
  /** the file as read plus the built-in session mapping (host-actions.ts) */
  private readonly cfg: WindowHostConfig;
  private folder: string | undefined;
  private watcher: vscode.FileSystemWatcher | undefined;
  private readonly listeners = new Set<() => void>();
  private lastLog = "";

  /** host sources: read by the occasions their package declares (host-sources.ts) */
  readonly sources: HostSources;

  constructor(private readonly log: (line: string) => void) {
    this.cfg = new WindowHostConfig(log);
    this.sources = new HostSources({ config: () => this.cfg.config(), capture: (cmd, timeoutMs) => captureCommand(cmd, { timeoutMs, cwd: this.folder ?? process.cwd() }), log });
  }

  /** The window's folder: its config is read now and again whenever the file changes. A new folder drops the old listeners. */
  async setFolder(folder: string | undefined): Promise<void> {
    this.watcher?.dispose();
    this.watcher = undefined;
    this.listeners.clear();
    this.folder = folder;
    // a new build: its controller says again whether its cockpit has the session module
    this.cfg.setCockpit(undefined);
    this.cfg.setRead(NO_HOST_CONFIG);
    if (!folder) return;
    const w = vscode.workspace.createFileSystemWatcher(new vscode.RelativePattern(folder, HOST_CONFIG_PATH));
    const again = () => void this.read(true);
    w.onDidChange(again);
    w.onDidCreate(again);
    w.onDidDelete(again);
    this.watcher = w;
    await this.read(false);
  }

  dispose(): void {
    this.watcher?.dispose();
    this.sources.dispose();
  }

  private async read(notify: boolean): Promise<void> {
    if (!this.folder) return;
    let text: string | undefined;
    try {
      text = await readFile(join(this.folder, HOST_CONFIG_PATH), "utf8");
    } catch {
      text = undefined;
    }
    const r = parseHostConfig(text);
    this.cfg.setRead(r.config);
    // one line per change of what is wrong, not one per read
    if (r.log !== undefined && r.log !== this.lastLog) this.log(r.log);
    this.lastLog = r.log ?? "";
    if (notify) this.changed();
  }

  private changed(): void {
    for (const cb of [...this.listeners]) cb();
    this.sources.reconfigured();
  }

  /** The window's cockpit has the session module (or not): workgroup's keys host.json does not map run in it. */
  setSessionCockpit(cockpit: SessionCockpit | undefined): void {
    if (this.cfg.setCockpit(cockpit)) this.changed();
  }

  config(): HostConfig {
    return this.cfg.config();
  }
  exec(cmd: HostCommand) {
    return runCommand(cmd, { cwd: this.folder ?? process.cwd() });
  }
  terminal(name: string, cmd: HostCommand): "opened" | "shown" {
    const open = vscode.window.terminals.find((t) => t.name === name && t.exitStatus === undefined);
    if (open) {
      open.show();
      return "shown";
    }
    const cwd = cmd.cwd ?? this.folder;
    const t = vscode.window.createTerminal({ name, shellPath: cmd.argv[0] as string, shellArgs: cmd.argv.slice(1) as string[], env: { ...cmd.env }, ...(cwd !== undefined ? { cwd } : {}) });
    t.show();
    return "opened";
  }
  onChange(cb: () => void): void {
    this.listeners.add(cb);
  }
}
