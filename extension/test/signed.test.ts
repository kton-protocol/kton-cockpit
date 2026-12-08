import { test } from "node:test";
import assert from "node:assert/strict";
import { createHash } from "node:crypto";
import { mkdirSync, mkdtempSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { blobPaths, findSigned, isText, sizeText, localPath, signedUri, workingState } from "../src/ui/signed.js";

const hexOf = (s: string) => createHash("sha256").update(s).digest("hex");
const put = (root: string, dir: string, hex: string, text: string) => {
  mkdirSync(join(root, dir, hex.slice(0, 2)), { recursive: true });
  writeFileSync(join(root, dir, hex.slice(0, 2), hex), text);
};

test("blob layout: .kton/blobs/<hh>/<hex>, then .kton/local/blobs/<hh>/<hex>", () => {
  const h = hexOf("x");
  assert.deepEqual(blobPaths("/r", h).map((p) => p.path), [`/r/.kton/blobs/${h.slice(0, 2)}/${h}`, `/r/.kton/local/blobs/${h.slice(0, 2)}/${h}`]);
});

test("findSigned: shared first, then local; a wrong hash is a mismatch, nothing is a miss; a bad hash is a miss", async () => {
  const root = mkdtempSync(join(tmpdir(), "sg-"));
  const a = hexOf("a"), b = hexOf("b"), c = hexOf("c");
  put(root, ".kton/blobs", a, "a");
  put(root, ".kton/local/blobs", a, "not a");
  put(root, ".kton/local/blobs", b, "b");
  put(root, ".kton/blobs", c, "tampered");
  const fa = await findSigned(root, a);
  assert.ok(fa.kind === "found" && fa.where === "shared" && fa.bytes.toString() === "a", "shared wins");
  const fb = await findSigned(root, b);
  assert.ok(fb.kind === "found" && fb.where === "local");
  assert.equal((await findSigned(root, c)).kind, "mismatch");
  assert.equal((await findSigned(root, hexOf("d"))).kind, "missing");
  assert.equal((await findSigned(root, "../../etc/passwd")).kind, "missing");
  // a file where "../x" would lead (.kton/x): only the hex check keeps it out
  mkdirSync(join(root, ".kton"), { recursive: true });
  writeFileSync(join(root, ".kton", "x"), "not a blob");
  assert.equal((await findSigned(root, "../x")).kind, "missing");
});

test("workingState hashes the working file; a path outside the repository is none; the working file is never the signed bytes", async () => {
  const root = mkdtempSync(join(tmpdir(), "sg-"));
  writeFileSync(join(root, "f.txt"), "v1");
  assert.equal((await workingState(root, "f.txt", hexOf("v1")))?.state, "unchanged");
  assert.equal((await workingState(root, "f.txt", hexOf("v0")))?.state, "changed");
  assert.equal((await workingState(root, "nope.txt", hexOf("v1")))?.state, "absent");
  assert.equal(await workingState(root, "../x", hexOf("v1")), undefined);
  assert.equal(await workingState(root, undefined, hexOf("v1")), undefined);
  assert.equal(localPath(root, "/etc/passwd"), undefined);
  assert.equal(await findSigned(root, hexOf("v0")).then((r) => r.kind), "missing", "no blob: missing, whatever the working file holds");
});

test("the virtual document is keyed by the hash, the name only titles it", () => {
  const h = hexOf("q");
  assert.deepEqual(signedUri("f.txt", h.toUpperCase()), { path: `/${h.slice(0, 8)}/f.txt`, query: h });
});

test("isText: no NUL in the first 8 KiB and valid UTF-8; sizes in words", () => {
  assert.ok(isText(Buffer.from("plain \u00e4\u00f6 text\n")));
  assert.ok(!isText(Buffer.from([0x68, 0, 0x69])), "a NUL byte");
  assert.ok(!isText(Buffer.from([0xff, 0xfe, 0x41])), "not UTF-8");
  assert.ok(isText(Buffer.concat([Buffer.alloc(8192, 0x61), Buffer.from([0])])), "a NUL after the first 8 KiB is not looked for");
  assert.equal(sizeText(512), "512 B");
  assert.equal(sizeText(12 * 1024), "12 KiB");
  assert.equal(sizeText(3.5 * 1024 * 1024), "3.5 MiB");
});
