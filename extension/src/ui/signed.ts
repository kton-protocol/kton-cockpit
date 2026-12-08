// The signed version of a file a claim is about. A say keeps the bytes it signs about (cockpit v0.5.12): in
// `.kton/blobs/<first two hex>/<64 hex>` when git tracks the file (committed with the claim), else in
// `.kton/local/blobs/…` (this checkout only). A claim carries only the hash; where a file was kept is in say's answer.
// Nothing here ever reads the working copy as a stand-in for the signed bytes: a missing blob is said, never replaced.

import { createHash } from "node:crypto";
import { readFile } from "node:fs/promises";
import { isAbsolute, join, normalize, sep } from "node:path";

/** Every wording of the Signed files section, in one place. */
export const SIGNED_TEXT = {
  heading: "Signed files",
  signed: (h8: string) => `signed ${h8}`,
  unchanged: "unchanged since",
  changed: "changed since",
  absent: "not in this workspace",
  compare: "Compare with working copy",
  big: "not kept: larger than 64 MiB",
  off: "not kept: this repository keeps no copies",
  otherCheckout: "kept only in another checkout",
  notHere: "not on this machine; a pull may bring it",
  mismatch: "the kept copy does not match its hash; not opened",
  tab: (name: string, day: string, h8: string) => `${name} (signed ${day}, ${h8})`,
  diff: (name: string, day: string) => `${name}: signed ${day} ↔ working copy`,
  binary: (size: string) => `binary file, ${size}; not shown as text`,
  unnamed: (label: string) => `${label} file`,
} as const;

export type SignedFound =
  | { readonly kind: "found"; readonly where: "shared" | "local"; readonly bytes: Buffer }
  | { readonly kind: "mismatch"; readonly where: "shared" | "local"; readonly actual: string }
  | { readonly kind: "missing" };

/** The two places a blob can be, relative to the repository root (the layout is fixed, SPEC §2). */
export function blobPaths(root: string, hex: string): ReadonlyArray<{ readonly where: "shared" | "local"; readonly path: string }> {
  const h = hex.toLowerCase();
  return [
    { where: "shared", path: join(root, ".kton", "blobs", h.slice(0, 2), h) },
    { where: "local", path: join(root, ".kton", "local", "blobs", h.slice(0, 2), h) },
  ];
}

const sha = (b: Buffer): string => createHash("sha256").update(b).digest("hex");

/** Look in `.kton/blobs` first, then `.kton/local/blobs`; the bytes must hash to `hex`. A copy that does not is a mismatch, not a hit. */
export async function findSigned(root: string, hex: string): Promise<SignedFound> {
  if (!/^[0-9a-f]{64}$/i.test(hex)) return { kind: "missing" };
  for (const { where, path } of blobPaths(root, hex)) {
    let bytes: Buffer;
    try {
      bytes = await readFile(path);
    } catch {
      continue;
    }
    const actual = sha(bytes);
    return actual === hex.toLowerCase() ? { kind: "found", where, bytes } : { kind: "mismatch", where, actual };
  }
  return { kind: "missing" };
}

/** A repo-relative path that stays inside the repository (never absolute, never "..")), else undefined. */
export function localPath(root: string, rel: string): string | undefined {
  if (!rel || isAbsolute(rel)) return undefined;
  const n = normalize(rel);
  if (n === ".." || n.startsWith(`..${sep}`)) return undefined;
  return join(root, n);
}

/** How the working file stands to the signed hash: by hashing it. */
export async function workingState(root: string, rel: string | undefined, hex: string): Promise<{ readonly state: "unchanged" | "changed" | "absent"; readonly abs?: string } | undefined> {
  if (rel === undefined) return undefined;
  const abs = localPath(root, rel);
  if (!abs) return undefined;
  try {
    return { state: sha(await readFile(abs)) === hex.toLowerCase() ? "unchanged" : "changed", abs };
  } catch {
    return { state: "absent", abs };
  }
}

/** The URI parts of a signed version's virtual document (scheme kton-signed): the hash is the key, the name only for the tab. */
export function signedUri(name: string, hex: string): { path: string; query: string } {
  return { path: `/${hex.slice(0, 8).toLowerCase()}/${name}`, query: hex.toLowerCase() };
}

/** What a say's answer said about a file's keeping, by hash, so a missing blob can say why. */
export interface KeptNote {
  readonly path: string;
  readonly where?: string;
  readonly why?: string;
}

/** Text the editor can show: no NUL byte in the first 8 KiB, and valid UTF-8 throughout. */
export function isText(b: Buffer): boolean {
  if (b.subarray(0, 8192).includes(0)) return false;
  try {
    new TextDecoder("utf-8", { fatal: true }).decode(b);
    return true;
  } catch {
    return false;
  }
}

/** 512 B, 12 KiB, 3.4 MiB. */
export function sizeText(n: number): string {
  if (n < 1024) return `${n} B`;
  const k = n / 1024;
  if (k < 1024) return `${k < 10 ? k.toFixed(1) : Math.round(k)} KiB`;
  const m = k / 1024;
  return `${m < 10 ? m.toFixed(1) : Math.round(m)} MiB`;
}

/** The part of an installed extension's package.json that names the languages it contributes. */
export interface LanguageSource {
  readonly packageJSON?: { readonly contributes?: { readonly languages?: ReadonlyArray<{ readonly id?: string; readonly extensions?: readonly string[]; readonly filenames?: readonly string[] }> } };
}

/**
 * The language id VS Code would pick for a file name, from the languages the installed extensions contribute: an exact
 * file name first (Makefile), then the longest extension that matches (.d.ts over .ts). Undefined: none, so plain text.
 */
export function languageFor(fileName: string, extensions: readonly LanguageSource[]): string | undefined {
  const name = fileName.split("/").pop() ?? fileName;
  const langs = extensions.flatMap((e) => e.packageJSON?.contributes?.languages ?? []).filter((l): l is typeof l & { id: string } => typeof l.id === "string" && l.id !== "");
  const byName = langs.find((l) => (l.filenames ?? []).includes(name));
  if (byName) return byName.id;
  const lower = name.toLowerCase();
  let best: { id: string; len: number } | undefined;
  for (const l of langs) for (const x of l.extensions ?? []) if (x.startsWith(".") && lower.endsWith(x.toLowerCase()) && lower.length > x.length && (!best || x.length > best.len)) best = { id: l.id, len: x.length };
  return best?.id;
}

/**
 * Give a document opened for a signed version the language of the ORIGINAL file name (the tab is titled otherwise). Returns the
 * document to show: the relabelled one the set resolved to, or the original when no language matches or the set is refused.
 */
export async function applyLanguage<D>(doc: D, fileName: string, extensions: readonly LanguageSource[], set: (d: D, id: string) => PromiseLike<D>): Promise<D> {
  const id = languageFor(fileName, extensions);
  if (!id) return doc;
  try {
    return (await set(doc, id)) ?? doc;
  } catch {
    return doc;
  }
}

/** The Claim page's own width from which the signed version opens beside it: each of the two keeps at least 400 px. */
export const BESIDE_MIN_WIDTH = 800;

/** A page width from an untrusted message: a finite number, clamped to 0..100000; anything else (an old frame sends none) is 0. */
export function pageWidth(v: unknown): number {
  return typeof v === "number" && Number.isFinite(v) ? Math.min(100_000, Math.max(0, v)) : 0;
}

/** Beside the Claim page only when it is wide enough; else in the same editor group. */
export function opensBeside(width: unknown): boolean {
  return pageWidth(width) >= BESIDE_MIN_WIDTH;
}

/** Where a signed version (or its diff) opens: never in a preview tab (it would replace another), beside only when wide. */
export function showOptions(beside: boolean, columns: { readonly Beside: number; readonly Active: number }): { readonly preview: false; readonly viewColumn: number } {
  return { preview: false, viewColumn: beside ? columns.Beside : columns.Active };
}

/** The marker of an approval cell: what changed since the approval, and the tooltip's paths (at most 3, then "+N more"). */
export interface ApprovalMark {
  readonly text: string;
  readonly tip: string;
}

export const MARK_TEXT = {
  changed: "file changed since",
  gone: "file gone since",
  tip: (verb: "Changed" | "Gone", signer: string, day: string, paths: readonly string[]) => {
    const shown = paths.slice(0, 3).join(", ");
    const more = paths.length > 3 ? ` (+${paths.length - 3} more)` : "";
    return `${verb} since ${signer} approved it${day ? ` on ${day}` : ""}: ${shown}${more} \u00b7 open the approval to compare`;
  },
} as const;

/**
 * What the cockpit's `kept` answer says about an approval's signed files: only files the claim carries (signed true) count.
 * Any changed: "file changed since"; none changed but some gone: "file gone since"; otherwise nothing. Record none, no files, or
 * no answer: nothing.
 */
export function approvalMark(kept: import("../transport/port.js").KeptAnswer | undefined, signer: string, day: string): ApprovalMark | undefined {
  if (!kept || kept.record === "none") return undefined;
  const files = kept.files.filter((f) => f.signed === true && typeof f.path === "string" && f.path !== "");
  const changed = files.filter((f) => f.current === "changed").map((f) => f.path);
  if (changed.length) return { text: MARK_TEXT.changed, tip: MARK_TEXT.tip("Changed", signer, day, changed) };
  const gone = files.filter((f) => f.current === "gone").map((f) => f.path);
  if (gone.length) return { text: MARK_TEXT.gone, tip: MARK_TEXT.tip("Gone", signer, day, gone) };
  return undefined;
}
