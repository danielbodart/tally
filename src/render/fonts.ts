// The fonts are part of the binary, so a key looks the same on every
// machine. resvg reads fonts only from files, and a compiled binary's
// embedded files are not on disk, so they are written once to a private
// temporary directory.

import { mkdtempSync, readFileSync, rmSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { type Font, parse } from "opentype.js";
import bold from "../../internal/fonts/BarlowCondensed-Bold.ttf" with { type: "file" };
import medium from "../../internal/fonts/BarlowCondensed-Medium.ttf" with { type: "file" };
import semibold from "../../internal/fonts/BarlowCondensed-SemiBold.ttf" with { type: "file" };

const embedded: Record<number, string> = { 500: medium, 600: semibold, 700: bold };

export interface Fonts {
  /** Font files on disk, for resvg. */
  files: string[];
  /** Parsed fonts, by weight, to measure text. */
  byWeight: Map<number, Font>;
}

let loaded: Fonts | undefined;

export function fonts(): Fonts {
  if (loaded) return loaded;
  let dir: string | undefined;
  const files: string[] = [];
  const byWeight = new Map<number, Font>();
  for (const [weight, path] of Object.entries(embedded)) {
    const bytes = new Uint8Array(readFileSync(path));
    byWeight.set(Number(weight), parse(bytes.buffer.slice(bytes.byteOffset, bytes.byteOffset + bytes.byteLength)));
    if (path.startsWith("/$bunfs/")) {
      if (!dir) {
        dir = mkdtempSync(join(tmpdir(), "tally-fonts-"));
        const created = dir;
        process.on("exit", () => rmSync(created, { recursive: true, force: true }));
      }
      const out = join(dir, `${weight}.ttf`);
      writeFileSync(out, bytes);
      files.push(out);
    } else {
      files.push(path);
    }
  }
  loaded = { files, byWeight };
  return loaded;
}

function font(weight: number): Font {
  const f = fonts().byWeight.get(weight);
  if (!f) throw new Error(`no font of weight ${weight}`);
  return f;
}

export type WidthHook = (text: string, size: number, weight: number, letterSpacing: number, width: number) => void;

let widthHook: WidthHook | undefined;

/** Sets a function that sees every width textWidth gives. scripts/golden.ts records them for the Go port. */
export function onTextWidth(hook: WidthHook | undefined): void {
  widthHook = hook;
}

/** The width of a line of text, as resvg lays it out, with letter spacing in em. */
export function textWidth(text: string, size: number, weight: number, letterSpacing = 0): number {
  const chars = [...text].length;
  const width = font(weight).getAdvanceWidth(text, size, { kerning: true }) + letterSpacing * size * Math.max(0, chars - 1);
  widthHook?.(text, size, weight, letterSpacing, width);
  return width;
}

/** The height of a capital letter: Barlow's caps are 0.7 em. */
export function capHeight(size: number): number {
  return 0.7 * size;
}
