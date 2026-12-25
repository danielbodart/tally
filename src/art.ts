// Album covers, for the media key. A cover is fetched in the background,
// kept in memory and on disk, and given to the renderer as a data URI.
// The bytes come from the network, so only a JPEG or a PNG of at most
// MAX_BYTES is taken, as its first bytes show.

import { createHash } from "node:crypto";
import { mkdirSync, readdirSync, readFileSync, renameSync, rmSync, statSync, writeFileSync } from "node:fs";
import { homedir } from "node:os";
import { join } from "node:path";
import { fileURLToPath } from "node:url";
import { log } from "./log.ts";

export const MAX_BYTES = 2 * 1024 * 1024;
export const FETCH_TIMEOUT_MS = 10_000;
const MEMORY_ENTRIES = 16;
/** Covers kept on disk; the oldest go first. */
export const DISK_ENTRIES = 200;

/** The image's MIME type by its first bytes, if it is a JPEG or a PNG. */
export function imageType(bytes: Uint8Array): "image/jpeg" | "image/png" | undefined {
  if (bytes.length >= 3 && bytes[0] === 0xff && bytes[1] === 0xd8 && bytes[2] === 0xff) return "image/jpeg";
  const png = [0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a];
  if (bytes.length >= 8 && png.every((b, i) => bytes[i] === b)) return "image/png";
  return undefined;
}

export function dataUri(bytes: Uint8Array): string | undefined {
  const type = imageType(bytes);
  if (!type || bytes.length > MAX_BYTES) return undefined;
  return `data:${type};base64,${Buffer.from(bytes).toString("base64")}`;
}

export function cacheDir(env: Record<string, string | undefined> = process.env): string {
  return join(env.XDG_CACHE_HOME || join(homedir(), ".cache"), "tally", "art");
}

/** At most `limit` bytes of the response, or an error. */
async function readLimited(response: Response, limit: number): Promise<Uint8Array> {
  const declared = Number(response.headers.get("content-length") ?? "0");
  if (declared > limit) throw new Error(`${declared} bytes is more than ${limit}`);
  const chunks: Uint8Array[] = [];
  let total = 0;
  if (!response.body) return new Uint8Array();
  for await (const chunk of response.body as ReadableStream<Uint8Array>) {
    total += chunk.length;
    if (total > limit) throw new Error(`more than ${limit} bytes`);
    chunks.push(chunk);
  }
  return Buffer.concat(chunks);
}

export type Fetcher = (url: string, signal: AbortSignal) => Promise<Response>;

export class ArtCache {
  private readonly memory = new Map<string, string | null>();
  private readonly pending = new Map<string, Promise<string | undefined>>();

  constructor(
    private readonly dir: string = cacheDir(),
    private readonly fetcher: Fetcher = (url, signal) => fetch(url, { signal, redirect: "follow" }),
  ) {}

  /** The cover now, if it is in memory. Undefined: not yet, or none. */
  peek(url: string): string | undefined {
    return this.memory.get(url) ?? undefined;
  }

  /** The cover, from memory, disk or the network. Undefined if there is none to use. */
  get(url: string): Promise<string | undefined> {
    if (this.memory.has(url)) return Promise.resolve(this.touch(url));
    let p = this.pending.get(url);
    if (!p) {
      p = this.load(url).then(
        (uri) => {
          this.remember(url, uri ?? null);
          return uri;
        },
        (e) => {
          log(`cover ${url}: ${(e as Error).message}`);
          this.remember(url, null);
          return undefined;
        },
      );
      this.pending.set(url, p);
      void p.finally(() => this.pending.delete(url));
    }
    return p;
  }

  private touch(url: string): string | undefined {
    const v = this.memory.get(url) ?? null;
    this.memory.delete(url);
    this.memory.set(url, v);
    return v ?? undefined;
  }

  private remember(url: string, uri: string | null): void {
    this.memory.delete(url);
    this.memory.set(url, uri);
    while (this.memory.size > MEMORY_ENTRIES) {
      const oldest = this.memory.keys().next().value;
      if (oldest === undefined) break;
      this.memory.delete(oldest);
    }
  }

  private prune(): void {
    const files = readdirSync(this.dir)
      .map((name) => ({ path: join(this.dir, name), time: statSync(join(this.dir, name)).mtimeMs }))
      .sort((a, b) => b.time - a.time);
    for (const f of files.slice(DISK_ENTRIES)) rmSync(f.path, { force: true });
  }

  private file(url: string): string {
    return join(this.dir, createHash("sha256").update(url).digest("hex"));
  }

  private async load(url: string): Promise<string | undefined> {
    if (url.startsWith("file://")) {
      const path = fileURLToPath(url);
      if (statSync(path).size > MAX_BYTES) throw new Error("too large");
      return checked(readFileSync(path));
    }
    if (!url.startsWith("https://")) throw new Error("not an https:// or file:// URL");
    const file = this.file(url);
    try {
      const cached = dataUri(readFileSync(file));
      if (cached) return cached;
    } catch {
      // Not on disk yet.
    }
    const response = await this.fetcher(url, AbortSignal.timeout(FETCH_TIMEOUT_MS));
    if (!response.ok) throw new Error(`HTTP ${response.status}`);
    const bytes = await readLimited(response, MAX_BYTES);
    const uri = checked(bytes);
    try {
      mkdirSync(this.dir, { recursive: true });
      writeFileSync(`${file}.tmp`, bytes);
      renameSync(`${file}.tmp`, file);
      this.prune();
    } catch (e) {
      log(`cover cache: ${(e as Error).message}`);
    }
    return uri;
  }
}

function checked(bytes: Uint8Array): string {
  const uri = dataUri(bytes);
  if (!uri) throw new Error("not a JPEG or PNG of at most 2 MB");
  return uri;
}
