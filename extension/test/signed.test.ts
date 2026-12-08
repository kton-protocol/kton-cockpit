import { test } from "node:test";
import assert from "node:assert/strict";
import { createHash } from "node:crypto";
import { mkdirSync, mkdtempSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { BESIDE_MIN_WIDTH, opensBeside, pageWidth, showOptions, applyLanguage, languageFor, blobPaths, findSigned, isText, sizeText, localPath, signedUri, workingState } from "../src/ui/signed.js";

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

const EXTS = [
  { packageJSON: { contributes: { languages: [{ id: "typescript", extensions: [".ts", ".mts"] }, { id: "json", extensions: [".json"] }] } } },
  { packageJSON: { contributes: { languages: [{ id: "makefile", filenames: ["Makefile"], extensions: [".mk"] }, { id: "sparql", extensions: [".rq", ".sparql"] }, { id: "dts", extensions: [".d.ts"] }] } } },
  { packageJSON: {} },
  {},
];

test("languageFor: an exact file name, then the longest extension that matches; none leaves plain text", () => {
  assert.equal(languageFor("Makefile", EXTS), "makefile");
  assert.equal(languageFor("dir/decisions.rq", EXTS), "sparql");
  assert.equal(languageFor("DECISIONS.RQ", EXTS), "sparql");
  assert.equal(languageFor("types.d.ts", EXTS), "dts", "the longer extension wins");
  assert.equal(languageFor("a.ts", EXTS), "typescript");
  assert.equal(languageFor("notes.unknown", EXTS), undefined);
  assert.equal(languageFor(".ts", EXTS), undefined, "a dotfile named like an extension is no file of it");
  assert.equal(languageFor("README", EXTS), undefined);
});

test("applyLanguage returns the document the set resolved to; the original one when no language matches or the set is refused", async () => {
  const calls: Array<[string, string]> = [];
  const doc = { uri: "kton-signed:/x", language: "plaintext" };
  const relabelled = { uri: "kton-signed:/x", language: "sparql" };
  assert.equal(await applyLanguage(doc, "decisions.rq", EXTS, async (d, id) => (calls.push([d.uri, id]), relabelled)), relabelled);
  assert.deepEqual(calls, [["kton-signed:/x", "sparql"]]);
  assert.equal(await applyLanguage(doc, "notes.unknown", EXTS, async () => (calls.push(["no", "no"]), relabelled)), doc, "no language: the original");
  assert.equal(calls.length, 1, "no language, no call");
  assert.equal(await applyLanguage(doc, "a.json", EXTS, () => Promise.reject(new Error("refused"))), doc, "a refused set is not an error");
});

test("placement: beside only from 800 px of page width; the width of an untrusted message is a finite number, else 0; never a preview tab", () => {
  assert.equal(BESIDE_MIN_WIDTH, 800);
  assert.equal(opensBeside(799), false);
  assert.equal(opensBeside(799.9), false);
  assert.equal(opensBeside(800), true);
  for (const bad of [undefined, null, "900", Number.NaN, Number.POSITIVE_INFINITY, -1, {}, []]) assert.equal(opensBeside(bad), false, String(bad));
  assert.equal(pageWidth(Number.POSITIVE_INFINITY), 0);
  assert.equal(pageWidth(1e9), 100_000);
  assert.equal(pageWidth(-3), 0);
  const cols = { Beside: -2, Active: -1 };
  assert.deepEqual(showOptions(true, cols), { preview: false, viewColumn: -2 });
  assert.deepEqual(showOptions(false, cols), { preview: false, viewColumn: -1 });
});
