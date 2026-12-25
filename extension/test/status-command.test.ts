// The Sessions view's Status button: the configured command's output in a read-only tab; cut past 1 MB; a failure says its exit code and stderr.
import { test } from "node:test";
import assert from "node:assert/strict";
import { tmpdir } from "node:os";
import { readFileSync } from "node:fs";
import { join } from "node:path";
import { STATUS_MAX_BYTES, runStatus, statusArgv, statusRun, statusText } from "../src/sessions/status-command.js";

const at = new Date(2026, 11, 16, 9, 5, 7);

test("status: the setting is an argv; empty or anything else hides the button", () => {
  assert.deepEqual(statusArgv(["sh", "-c", "echo hi"]), ["sh", "-c", "echo hi"]);
  for (const bad of [[], [""], "status.sh", [1], undefined, null]) assert.equal(statusArgv(bad), undefined);
});

test("status: a command's output in the tab, under a line naming it and when", async () => {
  const r = await runStatus(["sh", "-c", "echo lane-a up; echo lane-b down"], tmpdir());
  assert.equal(r.code, 0);
  assert.equal(statusText(["sh", "-c", "x"], r, at), "$ sh -c x    (09:05:07; Refresh runs it again)\n\nlane-a up\nlane-b down\n");
});

test("status: a failing command shows its exit code and stderr in the same tab; one that cannot start says so", async () => {
  const r = await runStatus(["sh", "-c", "echo partial; echo broken >&2; exit 3"], tmpdir());
  assert.equal(r.code, 3);
  const t = statusText(["s"], r, at);
  assert.ok(t.includes("partial\n\n[failed: exit code 3]\nstderr:\nbroken"), t);
  const nf = await runStatus(["/no/such/status-command"], tmpdir());
  assert.match(statusText(["/no/such/status-command"], nf, at), /\[failed: \/no\/such\/status-command: not found\]/);
});

test("status: output past 1 MB is cut with a line saying so", async () => {
  const r = await runStatus(["sh", "-c", `head -c ${STATUS_MAX_BYTES + 4096} /dev/zero | tr '\\0' 'x'`], tmpdir());
  assert.equal(r.cut, true);
  const t = statusText(["big"], r, at);
  assert.ok(t.includes("[cut: the output is longer than 1 MB; only its first part is shown]"));
  assert.ok(t.length < STATUS_MAX_BYTES + 1000);
});

test("package.json: the Status button is in session trees' view titles while a command is set; Refresh is on the Status tab; the settings exist", () => {
  const pj = JSON.parse(readFileSync(join(process.cwd(), "package.json"), "utf8")) as { contributes: { commands: Array<{ command: string; title: string; icon?: string }>; menus: Record<string, Array<{ command: string; when: string; group?: string }>>; configuration: { properties: Record<string, { type: string; default: unknown }> } } };
  const st = pj.contributes.commands.find((c) => c.command === "ktonWorkbench.sessionsStatus");
  assert.equal(st?.title, "Status");
  assert.equal(st?.icon, "$(pulse)");
  assert.ok(pj.contributes.menus["view/title"]?.some((m) => m.command === "ktonWorkbench.sessionsStatus" && m.when === "view in kton.sessionTrees && kton.sessionsStatus"));
  assert.ok(pj.contributes.menus["editor/title"]?.some((m) => m.command === "ktonWorkbench.sessionsStatusRefresh" && m.when === "resourceScheme == kton-status"));
  assert.deepEqual(pj.contributes.configuration.properties["kton.sessions.statusCommand"]?.default, []);
  assert.deepEqual(pj.contributes.configuration.properties["kton.sessions.bringForward"]?.default, []);
  assert.equal(pj.contributes.configuration.properties["kton.sessions.notifyNewMessages"]?.default, true);
});

test("status: a bare cockpit runs the window's configured cockpit in its folder with its environment; other programs run as written", async () => {
  const cockpit = { executable: "/opt/k/bin/cockpit", cwd: "/w/repo", env: { K: "1" } };
  assert.deepEqual(statusRun(["cockpit", "session", "list"], "/w/folder", cockpit), { argv: ["/opt/k/bin/cockpit", "session", "list"], cwd: "/w/repo", env: { K: "1" } });
  assert.deepEqual(statusRun(["git", "status"], "/w/folder", cockpit), { argv: ["git", "status"], cwd: "/w/folder" });
  assert.deepEqual(statusRun(["cockpit", "x"], "/w/folder"), { argv: ["cockpit", "x"], cwd: "/w/folder" }, "no cockpit set up yet: as written");
  assert.deepEqual(statusRun(["/usr/bin/cockpit"], "/w/folder", cockpit).argv, ["/usr/bin/cockpit"], "only the bare name");
  const r = await runStatus(["/bin/sh", "-c", "echo $K_STATUS_TEST"], tmpdir(), undefined, { K_STATUS_TEST: "seen" });
  assert.equal(r.stdout.trim(), "seen", "the environment is passed");
});
