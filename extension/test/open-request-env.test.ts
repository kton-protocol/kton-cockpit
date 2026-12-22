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
