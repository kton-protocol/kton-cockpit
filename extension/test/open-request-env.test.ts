// The command line transport runs the open request and its claim with the env it is given (the folder's session home, where the
// machines are configured), not only with its own.
import { test } from "node:test";
import assert from "node:assert/strict";
import { chmodSync, mkdtempSync, readFileSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { CliTransport } from "../src/transport/cli.js";

test("an open request and its claim run with the session home they are given", async () => {
  const dir = mkdtempSync(join(tmpdir(), "openreq-env-"));
  const bin = join(dir, "cockpit");
  writeFileSync(
    bin,
    `#!/bin/sh\nif [ "$1" = version ]; then echo '${JSON.stringify({ cockpit: "v0.x", features: ["session.open-request"] })}'; exit 0; fi\n` +
      `printf '%s' "$KTON_SESSION_HOME" > "$0.home"\nif [ "$3" = --claim ]; then printf '{"session":"a","dir":"/d","at":"t"}'; fi\nexit 0\n`,
  );
  chmodSync(bin, 0o755);
  const t = new CliTransport({ executable: bin, cwd: dir });
  const home = (): string => readFileSync(`${bin}.home`, "utf8");
  const c = await t.sessionOpenRequestClaim("/d", { KTON_SESSION_HOME: "/srv/home-claim" });
  assert.ok(c.ok && c.value?.session === "a", JSON.stringify(c));
  assert.equal(home(), "/srv/home-claim", "the claim runs with the folder's session home");
  const r = await t.sessionOpenRequest("a", "buildhost", { KTON_SESSION_HOME: "/srv/home-request" });
  assert.ok(r.ok, JSON.stringify(r));
  assert.equal(home(), "/srv/home-request", "the open request runs with the folder's session home");
});

test("every session command runs with the folder's session home (sessionEnv, read at each call); other commands and an explicit env are not overridden", async () => {
  const dir = mkdtempSync(join(tmpdir(), "session-env-"));
  const bin = join(dir, "cockpit");
  writeFileSync(
    bin,
    `#!/bin/sh\nprintf '%s|%s\\n' "$1 $2" "$KTON_SESSION_HOME" >> "$0.log"\n` +
      `if [ "$1" = version ]; then echo '${JSON.stringify({ cockpit: "v0.x", features: ["session.open", "session.take-refresh", "session.take-conversation", "session.open-request"] })}'; exit 0; fi\n` +
      `printf '{}'\nexit 0\n`,
  );
  chmodSync(bin, 0o755);
  let home = "/srv/folder-session";
  const t = new CliTransport({ executable: bin, cwd: dir, sessionEnv: () => (home ? { KTON_SESSION_HOME: home } : {}) });
  const lines = (): string[] => readFileSync(`${bin}.log`, "utf8").trim().split("\n");
  assert.ok((await t.sessionTake("lane-pc", "w", true)).ok);
  assert.ok((await t.sessionTakeRefresh("lane-pc", "w", 300, true)).ok);
  assert.ok((await t.sessionRelease("lane-pc")).ok);
  const session = lines().filter((l) => l.startsWith("session "));
  assert.deepEqual(session, ["session take|/srv/folder-session", "session take|/srv/folder-session", "session release|/srv/folder-session"]);
  assert.ok(lines().some((l) => l === "version --json|"), "version runs without it: " + lines().join(" ; "));
  home = "/srv/later";
  assert.ok((await t.sessionRelease("lane-pc")).ok);
  assert.equal(lines().at(-1), "session release|/srv/later", "read at each call");
  await t.sessionOpenRequest("lane-pc", "m", { KTON_SESSION_HOME: "/srv/explicit" });
  assert.equal(lines().at(-1), "session open-request|/srv/explicit", "an explicit env wins");
});
