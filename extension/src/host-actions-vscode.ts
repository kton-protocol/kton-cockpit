// The VS Code side of host actions: the window config file watched for changes, a plain action run as a process, and a
// terminal for the other kind. Thin on purpose: the behaviour (parsing, filling, quoting, running) is host-actions.ts.
import * as vscode from "vscode";
import { readFile } from "node:fs/promises";
import { join } from "node:path";
import { HostSources } from "./host-sources.js";
import { captureCommand, HOST_CONFIG_PATH, NO_HOST_CONFIG, parseHostConfig, runCommand, type HostBackend, type HostCommand, type HostConfig } from "./host-actions.js";

export class VsHostActions implements HostBackend {
  private cfg: HostConfig = NO_HOST_CONFIG;
  private folder: string | undefined;
  private watcher: vscode.FileSystemWatcher | undefined;
  private readonly listeners = new Set<() => void>();
  private lastLog = "";

  /** host sources: read by the occasions their package declares (host-sources.ts) */
  readonly sources: HostSources;

  constructor(private readonly log: (line: string) => void) {
    this.sources = new HostSources({ config: () => this.cfg, capture: (cmd, timeoutMs) => captureCommand(cmd, { timeoutMs, cwd: this.folder ?? process.cwd() }), log });
  }

  /** The window's folder: its config is read now and again whenever the file changes. A new folder drops the old listeners. */
  async setFolder(folder: string | undefined): Promise<void> {
    this.watcher?.dispose();
    this.watcher = undefined;
    this.listeners.clear();
    this.folder = folder;
    this.cfg = NO_HOST_CONFIG;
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
    this.cfg = r.config;
    // one line per change of what is wrong, not one per read
    if (r.log !== undefined && r.log !== this.lastLog) this.log(r.log);
    this.lastLog = r.log ?? "";
    if (notify) {
      for (const cb of [...this.listeners]) cb();
      this.sources.reconfigured();
    }
  }

  config(): HostConfig {
    return this.cfg;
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
