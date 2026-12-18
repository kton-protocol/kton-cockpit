// No scripts: an entry of the window's .kton/local/host.json (a source or an act) whose line runs a shell or interpreter is
// refused at the parse: not mapped, one log line, one workbench problem per key. A refused key still counts as present, so
// the built-in session mapping adds nothing for it.
import { test } from "node:test";
import assert from "node:assert/strict";
import { parseHostConfig, refusedMessage, runsScript, syncHostProblems, WindowHostConfig, withSessionCockpit, type HostBackend, type HostConfig, type SessionCockpit } from "../src/host-actions.js";
import { Problems } from "../src/problems.js";
import { Workbench, DEFAULT_CONFIG } from "../src/ui/controller.js";
import { Scheduler, type Clock } from "../src/poll.js";
import type { Transport } from "../src/transport/port.js";
import type { UiHost } from "../src/ui/host.js";
import type { WindowIdentity } from "../src/identity.js";

const REFUSED: ReadonlyArray<{ argv: string[]; runs: string }> = [
  { argv: ["bash", "x.sh"], runs: "bash" },
  { argv: ["/usr/bin/python3", "-c", "print(1)"], runs: "python3" },
  { argv: ["env", "FOO=1", "python3", "x.py"], runs: "python3" },
  { argv: ["./setup.sh"], runs: "setup.sh" },
  { argv: ["sh", "-c", "echo hi"], runs: "sh" },
  // through wrappers, as the repository's no-scripts rule reads them, and busybox
  { argv: ["sudo", "bash", "-c", "x"], runs: "bash" },
  { argv: ["nohup", "sh", "-c", "x"], runs: "sh" },
  { argv: ["nice", "-n", "5", "python3", "x"], runs: "python3" },
  { argv: ["/usr/bin/time", "perl", "-e", "x"], runs: "perl" },
  { argv: ["exec", "sh", "-c", "x"], runs: "sh" },
  { argv: ["command", "bash", "x"], runs: "bash" },
  { argv: ["timeout", "5", "sh", "-c", "x"], runs: "sh" },
  { argv: ["busybox", "sh", "-c", "x"], runs: "sh" },
  { argv: ["env", "nice", "bash"], runs: "bash" },
  // interpreters beyond the shells and python
  { argv: ["Rscript", "x.R"], runs: "Rscript" },
  { argv: ["R", "-f", "x.R"], runs: "R" },
  { argv: ["pwsh", "-c", "x"], runs: "pwsh" },
  { argv: ["powershell", "-c", "x"], runs: "powershell" },
  { argv: ["cmd", "/c", "x"], runs: "cmd" },
  { argv: ["python2", "x"], runs: "python2" },
  { argv: ["tcsh", "-c", "x"], runs: "tcsh" },
  { argv: ["csh", "-c", "x"], runs: "csh" },
  { argv: ["ash", "-c", "x"], runs: "ash" },
  { argv: ["mksh", "-c", "x"], runs: "mksh" },
  // a script name in any case
  { argv: ["./tool.SH"], runs: "tool.SH" },
  // the other script extensions internal/noscripts counts
  { argv: ["./deploy.pl"], runs: "deploy.pl" },
  { argv: ["/opt/run.ps1"], runs: "run.ps1" },
  { argv: ["tools/gen.mjs"], runs: "gen.mjs" },
  { argv: ["setup.BAT"], runs: "setup.BAT" },
  { argv: ["env", "A=1", "./x.rb"], runs: "x.rb" },
];
const ALLOWED: ReadonlyArray<string[]> = [
  ["cockpit", "session", "list", "--json"],
  ["git", "-C", "d", "push", "origin", "${sha}:refs/heads/${branch}"],
  ["cat", "/m/list.json"],
  ["env", "FOO=1", "cockpit", "session", "list", "--json"],
  ["echo", "x"],
  ["cat", "x.sh"],
  ["nice", "-n", "5", "cockpit", "session", "list"],
];
const MSG_TAIL = "(no scripts: a host action runs a program, not a shell or interpreter)";

/** host.json with each line as a source and as an act, under keys p/s<i> and p/a<i> */
function both(lines: ReadonlyArray<readonly string[]>, from = 0): string {
  const sources = Object.fromEntries(lines.map((argv, i) => [`p/s${from + i}`, { argv }]));
  const actions = Object.fromEntries(lines.map((argv, i) => [`p/a${from + i}`, { argv }]));
  return JSON.stringify({ sources, actions });
}

test("each refused form (bash x.sh, /usr/bin/python3 -c, env FOO=1 python3, ./setup.sh, sh -c, through wrappers, more interpreters, .SH): no mapping, one problem per key with the message, named in the log", () => {
  const r = parseHostConfig(both(REFUSED.map((x) => x.argv)));
  assert.equal(r.config.actions.size, 0, "no act mapped");
  assert.equal(r.config.sources?.size, 0, "no source mapped");
  assert.equal(r.config.refused?.size, REFUSED.length * 2, "every refused key is kept as refused");
  // the problems list keeps a bounded number of entries: checked in chunks of 20 rows (40 keys), each its own list
  REFUSED.forEach(({ runs }, i) => {
    const chunk = Math.floor(i / 20);
    const rows = REFUSED.slice(chunk * 20, chunk * 20 + 20);
    const sub = parseHostConfig(both(rows.map((x) => x.argv), chunk * 20));
    const problems = new Problems();
    syncHostProblems(problems, sub.config);
    const shown = problems.visible();
    assert.equal(shown.length, rows.length * 2, "one problem per refused key");
    for (const key of [`p/s${i}`, `p/a${i}`]) {
      const p = shown.find((x) => x.key === `host:${key}`);
      assert.ok(p, `a problem for ${key}`);
      assert.equal(p.kind, "package");
      assert.equal(p.where, "p");
      assert.equal(p.message, `${key} in .kton/local/host.json is not mapped: it runs ${runs} ${MSG_TAIL}`);
      assert.equal(p.message, refusedMessage(key, runs));
      assert.match(r.log ?? "", new RegExp(`"${key}" runs ${runs.replace(".", "\\.")}`), `the log names ${key}`);
    }
  });
  assert.match(r.log ?? "", /^host actions: \.kton\/local\/host\.json: .*not mapped \(no scripts: /);
  assert.equal((r.log ?? "").split("\n").length, 1);
});

test("plain programs stay mapped: cockpit, git, cat <file>, env FOO=1 cockpit; no problem, no log", () => {
  const r = parseHostConfig(both(ALLOWED));
  assert.equal(r.log, undefined);
  ALLOWED.forEach((argv, i) => {
    assert.deepEqual(r.config.sources?.get(`p/s${i}`), { argv, env: {} });
    assert.deepEqual(r.config.actions.get(`p/a${i}`), { argv, env: {} });
  });
  assert.equal(r.config.refused, undefined);
  const problems = new Problems();
  syncHostProblems(problems, r.config);
  assert.equal(problems.visible().length, 0);
});

test("runsScript: the interpreter names, python3.N, any folder, env's options and NAME=value items, .sh/.py files", () => {
  for (const n of ["sh", "bash", "dash", "zsh", "ksh", "fish", "python", "python3", "python3.12", "perl", "ruby", "node"]) {
    assert.equal(runsScript([n]), n);
    assert.equal(runsScript([`/usr/local/bin/${n}`, "x"]), n);
    assert.equal(runsScript(["/usr/bin/env", "-i", "A=1", "B=2", n, "x"]), n, `env … ${n}`);
  }
  assert.equal(runsScript(["/opt/tools/build.py"]), "build.py");
  assert.equal(runsScript(["env", "-u", "HOME", "bash"]), "bash", "env -u takes a value");
  assert.equal(runsScript(["env", "-S", "bash -c x"]), "bash", "env -S splits its value");
  for (const ok of [["cockpit"], ["git", "status"], ["env"], ["env", "A=1"], ["env", "cockpit", "bash"], ["shellcheck"], ["nodejs-free-tool"], ["python2-not-listed-x"], ["/bin/echo", "x.sh"]]) assert.equal(runsScript(ok), undefined, ok.join(" "));
});

const COCKPIT: SessionCockpit = { executable: "/opt/kton/cockpit", cwd: "/work/window" };

test("a refused workgroup/sessions counts as present: nothing is built in for the package, and the problem says why", () => {
  const read = parseHostConfig(JSON.stringify({ sources: { "workgroup/sessions": { argv: ["bash", "list-sessions.sh"] } } })).config;
  const r = withSessionCockpit(read, COCKPIT);
  assert.deepEqual(r.added, [], "no built-in mapping");
  assert.equal(r.config.sources?.has("workgroup/sessions"), false);
  assert.equal(r.config.actions.size, 0);
  // the window's config as it is used: the same, and the problem is raised from it
  const logs: string[] = [];
  const w = new WindowHostConfig((l) => logs.push(l));
  w.setRead(read);
  w.setCockpit(COCKPIT);
  assert.equal(w.config().sources?.has("workgroup/sessions"), false);
  assert.equal(logs.some((l) => l.startsWith("host config: ")), false, logs.join(" | "));
  const problems = new Problems();
  syncHostProblems(problems, w.config());
  assert.deepEqual(problems.visible().map((p) => p.message), [`workgroup/sessions in .kton/local/host.json is not mapped: it runs bash ${MSG_TAIL}`]);
});

test("a refused workgroup act is not replaced by the built-in line; the source and the other acts are built in", () => {
  const read = parseHostConfig(JSON.stringify({ actions: { "workgroup/stop": { argv: ["./stop.sh", "${name}"] } } })).config;
  const r = withSessionCockpit(read, COCKPIT);
  assert.deepEqual(r.added, ["workgroup/sessions", "workgroup/start", "workgroup/attach"]);
  assert.equal(r.config.actions.has("workgroup/stop"), false);
});

// the controller raises the problems from the window's config, at once and on each change
const identity: WindowIdentity = { hintName: "qa", person: { role: "person", keyName: "", keyId: "" }, agent: { role: "agent", keyName: "", keyId: "" } };
const manualClock: Clock = { now: () => 0, setTimeout: () => 0, clearTimeout: () => undefined };

test("the window: one workbench problem per refused key as soon as the workbench is built, cleared when host.json no longer refuses it", () => {
  let cfg: HostConfig = parseHostConfig(JSON.stringify({ actions: { "p/run": { argv: ["sh", "-c", "make"] }, "p/ok": { argv: ["make"] } } })).config;
  const listeners: Array<() => void> = [];
  const hb: HostBackend = { config: () => cfg, exec: async () => ({ ok: true, line: "" }), terminal: () => "opened", onChange: (cb) => void listeners.push(cb) };
  const logs: string[] = [];
  const ui = {
    showComposition: () => ({ post: () => undefined, urls: new Map() }), showLeaf: () => ({ post: () => undefined }), setStatus: () => undefined, setTree: () => undefined, setBadge: () => undefined,
    showPanel: () => undefined, openPanels: () => [], signDialog: async () => false, signOutcome: () => undefined, closePanel: () => undefined, pick: async () => undefined, input: async () => undefined,
    info: () => undefined, error: () => undefined, log: (x: string) => void logs.push(x), runExternal: async () => false, hostActions: hb,
  } as unknown as UiHost;
  const t = new Proxy({}, { get: () => async () => ({ ok: false, refusal: { reason: "not used", code: "x" } }) }) as unknown as Transport;
  const wb = new Workbench(t, ui, new Map(), identity, { ...DEFAULT_CONFIG }, new Scheduler(manualClock));
  assert.deepEqual(wb.problems.visible().map((p) => [p.key, p.message]), [["host:p/run", `p/run in .kton/local/host.json is not mapped: it runs sh ${MSG_TAIL}`]]);
  assert.ok(logs.some((l) => l.includes("p/run in .kton/local/host.json is not mapped: it runs sh")), "the problem is logged");
  cfg = parseHostConfig(JSON.stringify({ actions: { "p/run": { argv: ["make"] } } })).config;
  for (const cb of listeners) cb();
  assert.equal(wb.problems.visible().length, 0, "fixed in host.json: the problem goes");
});
