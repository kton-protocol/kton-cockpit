// A small zip reader for a trace archive: the central directory, and one entry's bytes (stored or deflated) by name.
// Nothing is written to disk and no entry name is used as a path. Limits keep a hostile archive small: the entry count, the
// bytes one entry may inflate to. zip64, encryption and any other method are refused with a reason, never guessed.
import { inflateRawSync } from "node:zlib";

export interface ZipEntry {
  readonly name: string;
  readonly method: number;
  readonly compressedSize: number;
  readonly size: number;
  readonly offset: number;
}

export const MAX_ENTRIES = 20_000;

export function listZip(buf: Buffer): ZipEntry[] | string {
  const tail = Math.max(0, buf.length - 65_557);
  let eocd = -1;
  for (let i = buf.length - 22; i >= tail; i--) {
    if (buf.readUInt32LE(i) === 0x06054b50) {
      eocd = i;
      break;
    }
  }
  if (eocd < 0) return "not a zip archive (no end of central directory)";
  const count = buf.readUInt16LE(eocd + 10);
  const cdSize = buf.readUInt32LE(eocd + 12);
  const cdOffset = buf.readUInt32LE(eocd + 16);
  if (count === 0xffff || cdSize === 0xffffffff || cdOffset === 0xffffffff) return "zip64 archives are not read";
  if (count > MAX_ENTRIES) return `the archive has ${count} entries (more than ${MAX_ENTRIES})`;
  if (cdOffset + cdSize > buf.length) return "the central directory lies outside the archive";
  const out: ZipEntry[] = [];
  let p = cdOffset;
  for (let n = 0; n < count; n++) {
    if (p + 46 > buf.length || buf.readUInt32LE(p) !== 0x02014b50) return "the central directory is damaged";
    const flags = buf.readUInt16LE(p + 8);
    const nameLen = buf.readUInt16LE(p + 28);
    const extraLen = buf.readUInt16LE(p + 30);
    const commentLen = buf.readUInt16LE(p + 32);
    if (p + 46 + nameLen > buf.length) return "the central directory is damaged";
    if (flags & 1) return "an encrypted entry is not read";
    out.push({
      name: buf.toString("utf8", p + 46, p + 46 + nameLen),
      method: buf.readUInt16LE(p + 10),
      compressedSize: buf.readUInt32LE(p + 20),
      size: buf.readUInt32LE(p + 24),
      offset: buf.readUInt32LE(p + 42),
    });
    p += 46 + nameLen + extraLen + commentLen;
  }
  return out;
}

/** One entry's bytes; at most `max` bytes inflated. A reason (string) when it cannot be read. */
export function readEntry(buf: Buffer, e: ZipEntry, max: number): Buffer | string {
  if (e.size > max) return `${e.name} is ${e.size} bytes (more than ${max})`;
  const h = e.offset;
  if (h + 30 > buf.length || buf.readUInt32LE(h) !== 0x04034b50) return `${e.name}: its local header is damaged`;
  const start = h + 30 + buf.readUInt16LE(h + 26) + buf.readUInt16LE(h + 28);
  const end = start + e.compressedSize;
  if (end > buf.length) return `${e.name}: its data lies outside the archive`;
  const data = buf.subarray(start, end);
  if (e.method === 0) return data.length === e.size ? Buffer.from(data) : `${e.name}: its size does not match the archive's`;
  if (e.method !== 8) return `${e.name}: compression method ${e.method} is not read`;
  try {
    const out = inflateRawSync(data, { maxOutputLength: max });
    return out.length === e.size ? out : `${e.name}: its size does not match the archive's`;
  } catch (err) {
    return `${e.name}: ${err instanceof Error ? err.message : String(err)}`;
  }
}
