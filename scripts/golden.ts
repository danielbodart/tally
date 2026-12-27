// Records what the TypeScript tally does, as files the Go port tests
// against: SVG strings, pixels, the JPEG bytes the deck gets, text
// widths, config errors and behaviour vectors. The files are made once
// from the TS, and Go never writes them. testdata/golden/README.md tells
// the layout.
//
// usage: bun scripts/golden.ts [OUT]   (default testdata/golden)

import { mkdirSync, mkdtempSync, readFileSync, rmSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { dirname, join } from "node:path";
import { deflateSync, gzipSync } from "node:zlib";
import { transformImageBuffer } from "@elgato-stream-deck/core/dist/util.js";
import { Resvg } from "@resvg/resvg-js";
import * as jpeg from "jpeg-js";
import { calibrationImage, calibrationPanel, keyAreaJson, turnArea } from "../src/calibrate.ts";
import { Serial, TickCoalescer, turnArgv } from "../src/coalesce.ts";
import { ConfigError, type MediaKey, parseConfig, parseKeyArea } from "../src/config.ts";
import { ATEM_FACES } from "../src/engine.ts";
import { childEnv, type Result, type Runner, show } from "../src/exec.ts";
import { firstPlayer, MEDIA_ARGV, MEDIA_FACES, mediaFace, mediaStatus, PLAYER_NAMES_ARGV } from "../src/media.ts";
import { fonts, onTextWidth, textWidth } from "../src/render/fonts.ts";
import { ICON_NAMES } from "../src/render/icons.ts";
import { blankKeySvg, faceSize, fitLabel, type KeyArea, type KeyFace, keyImage, keySvg } from "../src/render/key.ts";
import { balance, ellipsize, type PanelView, panelSvg } from "../src/render/panel.ts";
import { rasterize } from "../src/render/raster.ts";
import { TONE_NAMES, WARN } from "../src/render/theme.ts";
import { deckSvg, renderAll, SAMPLE_COVER } from "../src/render.ts";
import { DEFAULT_HOSTS, outputLines, parseBalance, parseLevel, parseTrack, selectFace, siteName } from "../src/state.ts";
import { debounce, isAudioEvent } from "../src/triggers.ts";

const OUT = process.argv[2] ?? "testdata/golden";
const ROOT = join(import.meta.dir, "..");

function write(path: string, data: string | Uint8Array): void {
  const file = join(OUT, path);
  mkdirSync(dirname(file), { recursive: true });
  writeFileSync(file, data);
}

function json(path: string, value: unknown): void {
  const text = `${JSON.stringify(value, null, 1)}\n`;
  // Large files go in gzip: Go reads them with compress/gzip, people with zcat.
  if (text.length > 1_000_000) write(`${path}.gz`, new Uint8Array(gzipSync(text, { level: 9 })));
  else write(path, text);
}

// ---------------------------------------------------------------------------
// PNG: straight RGBA, 8 bits, no filter, so Go's image/png reads the exact
// pixels that resvg-js gave.

const CRC = (() => {
  const t = new Uint32Array(256);
  for (let n = 0; n < 256; n++) {
    let c = n;
    for (let k = 0; k < 8; k++) c = c & 1 ? 0xedb88320 ^ (c >>> 1) : c >>> 1;
    t[n] = c >>> 0;
  }
  return t;
})();

function crc32(bytes: Uint8Array): number {
  let c = 0xffffffff;
  for (const b of bytes) c = CRC[(c ^ b) & 0xff]! ^ (c >>> 8);
  return (c ^ 0xffffffff) >>> 0;
}

function chunk(type: string, data: Uint8Array): Uint8Array {
  const out = new Uint8Array(12 + data.length);
  const view = new DataView(out.buffer);
  view.setUint32(0, data.length);
  out.set(new TextEncoder().encode(type), 4);
  out.set(data, 8);
  view.setUint32(8 + data.length, crc32(out.subarray(4, 8 + data.length)));
  return out;
}

function pngOf(width: number, height: number, rgba: Uint8Array): Uint8Array {
  const raw = new Uint8Array((width * 4 + 1) * height);
  for (let y = 0; y < height; y++) raw.set(rgba.subarray(y * width * 4, (y + 1) * width * 4), y * (width * 4 + 1) + 1);
  const ihdr = new Uint8Array(13);
  const v = new DataView(ihdr.buffer);
  v.setUint32(0, width);
  v.setUint32(4, height);
  ihdr.set([8, 6, 0, 0, 0], 8);
  const parts = [
    new Uint8Array([0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a]),
    chunk("IHDR", ihdr),
    chunk("IDAT", new Uint8Array(deflateSync(raw, { level: 9 }))),
    chunk("IEND", new Uint8Array()),
  ];
  return Buffer.concat(parts);
}

// ---------------------------------------------------------------------------
// Pixels, as the deck path (scale 1) and as `tally render` (any scale) make them.

interface Pixels {
  width: number;
  height: number;
  rgba: Uint8Array;
}

function pixels(svg: string, scale: number): Pixels {
  if (scale === 1) return rasterize(svg);
  // The same options as png() in src/render/raster.ts.
  const r = new Resvg(svg, {
    font: { loadSystemFonts: false, fontFiles: fonts().files, defaultFontFamily: "Barlow Condensed" },
    fitTo: { mode: "zoom", value: scale },
  });
  const image = r.render();
  return { width: image.width, height: image.height, rgba: new Uint8Array(image.pixels) };
}

/** The JPEG bytes the deck gets: @elgato-stream-deck's transform, then jpeg-js at quality 100. */
function deckJpeg(p: Pixels): Uint8Array {
  const data = transformImageBuffer(
    p.rgba,
    { format: "rgba", offset: 0, stride: p.width * 4 },
    { colorMode: "rgba", xFlip: false, yFlip: false },
    0,
    p.width,
    p.height,
  );
  return new Uint8Array(jpeg.encode({ width: p.width, height: p.height, data }, 100).data);
}

// ---------------------------------------------------------------------------
// Text widths: every call while the cases render, and a broad sample.

interface Width {
  text: string;
  size: number;
  weight: number;
  letterSpacing: number;
  width: number;
  bits: string;
}

const widths = new Map<string, Width>();

function bits(v: number): string {
  const b = new DataView(new ArrayBuffer(8));
  b.setFloat64(0, v);
  return b.getBigUint64(0).toString(16).padStart(16, "0");
}

onTextWidth((text, size, weight, letterSpacing, width) => {
  const id = JSON.stringify([text, size, weight, letterSpacing]);
  if (!widths.has(id)) widths.set(id, { text, size, weight, letterSpacing, width, bits: bits(width) });
});

// ---------------------------------------------------------------------------
// Render cases.

interface Case {
  name: string;
  /** What made it, for a reader. */
  what: string;
  /** Pixel sizes by scale. */
  sizes: Record<string, [number, number]>;
  /** A JPEG of the scale-1 pixels exists: the image is a key or a panel. */
  jpeg: boolean;
}

const cases: Case[] = [];
const names = new Set<string>();

function record(name: string, what: string, svg: string, scales: number[]): void {
  if (names.has(name)) throw new Error(`two cases named ${name}`);
  names.add(name);
  write(`svg/${name}.svg`, svg);
  const c: Case = { name, what, sizes: {}, jpeg: false };
  for (const s of scales) {
    const p = pixels(svg, s);
    c.sizes[String(s)] = [p.width, p.height];
    write(`png/${name}@${s}.png`, pngOf(p.width, p.height, p.rgba));
    const deckSize = (p.width === 120 && p.height === 120) || (p.width === 200 && p.height === 100);
    if (s === 1 && deckSize) {
      write(`jpeg/${name}.jpg`, deckJpeg(p));
      c.jpeg = true;
    }
  }
  cases.push(c);
}

const ZERO: KeyArea = { inset: 0, x: 0, y: 0 };
const DAN: KeyArea = { inset: 3, x: -3, y: -3 };
const AREAS: [string, KeyArea][] = [
  ["zero", ZERO],
  ["dan", DAN],
  ["test", { inset: 3, x: -3, y: 0 }],
  ["i5x2y-5", { inset: 5, x: 2, y: -5 }],
  ["i7", { inset: 7, x: 0, y: 0 }],
  ["i40", { inset: 40, x: 0, y: 0 }],
  ["i40x40y-40", { inset: 40, x: 40, y: -40 }],
];

function key(name: string, face: KeyFace, area: KeyArea = ZERO, scales = [1, 2]): void {
  record(`keys/${name}`, `keyImage(${JSON.stringify(face).slice(0, 200)}, ${JSON.stringify(area)})`, keyImage(face, area), scales);
}

function panel(name: string, view: PanelView, last = false, warn = false): void {
  let svg = panelSvg(view, last);
  // The same text as DialControl.svg() in src/engine.ts.
  if (warn)
    svg = svg.replace(/<\/svg>$/, `<rect x="1" y="1" width="198" height="98" rx="4" fill="none" stroke="${WARN}" stroke-width="2"/></svg>`);
  record(`panels/${name}`, `panelSvg(${JSON.stringify(view)}, ${last})${warn ? " + warn" : ""}`, svg, [1, 2]);
}

// Fixed test covers: a 640 x 640 picture of bands and a disc, as a PNG and
// as a JPEG. The bands are 32 px wide, so the PNG stays small.
function testCover(): Pixels {
  const w = 640;
  const rgba = new Uint8Array(w * w * 4);
  for (let y = 0; y < w; y++) {
    for (let x = 0; x < w; x++) {
      const i = (y * w + x) * 4;
      const d = Math.hypot(x - 420, y - 200) < 120;
      const bx = Math.floor(x / 32);
      const by = Math.floor(y / 32);
      rgba[i] = d ? 255 : bx * 12;
      rgba[i + 1] = d ? 211 : by * 10;
      rgba[i + 2] = d ? 107 : 160 - bx * 5;
      rgba[i + 3] = 255;
    }
  }
  return { width: w, height: w, rgba };
}

const cover = testCover();
const coverPng = pngOf(cover.width, cover.height, cover.rgba);
const coverJpeg = new Uint8Array(jpeg.encode({ width: cover.width, height: cover.height, data: cover.rgba }, 90).data);
write("covers/cover.png", coverPng);
write("covers/cover.jpg", coverJpeg);
const PNG_COVER = `data:image/png;base64,${Buffer.from(coverPng).toString("base64")}`;
const JPEG_COVER = `data:image/jpeg;base64,${Buffer.from(coverJpeg).toString("base64")}`;
// The red cover of test/media.test.ts.
const RED_COVER = `data:image/svg+xml;base64,${Buffer.from(
  '<svg xmlns="http://www.w3.org/2000/svg" width="10" height="10"><rect width="10" height="10" fill="#FF0000"/></svg>',
).toString("base64")}`;

// Every tone with every icon.
for (const tone of TONE_NAMES) {
  for (const icon of ICON_NAMES) key(`tone-${tone}-${icon}`, { icon, label: "Label", sub: "Sub", tone });
}
key("blank", { tone: "idle" });
record("keys/blank-key", "blankKeySvg()", blankKeySvg(), [1, 2]);

// Label fitting: one line, two lines, too long.
const LABELS: [string, string][] = [
  ["mic", "Mic"],
  ["speakers", "Speakers"],
  ["fade", "Fade to black"],
  ["fox", "The quick brown fox jumps"],
  ["one-word-overflow", "Supercalifragilisticexpialidocious"],
  ["many-words-overflow", "Alpha Bravo Charlie Delta Echo Foxtrot Golf"],
  ["arctis", "Arctis Nova 3X"],
  ["wide", "WWWW MMMM WWWW"],
  ["even-split", "Left side Right side"],
  ["spaces", "  Spaced   out  "],
  ["kern", "AVATAR To Ya"],
  ["ligatures", "Office fluff"],
  ["digits", "0123456789"],
];
for (const [name, label] of LABELS) {
  key(`label-${name}`, { icon: "speaker", label, sub: "Sub", tone: "idle" });
  key(`label-${name}-noicon`, { label, tone: "idle" });
  key(`label-${name}-cover`, { icon: "pause", label, sub: "Playing", tone: "idle", background: { image: RED_COVER, overlay: 0.55 } });
}
key("parts-icon-only", { icon: "mic", tone: "idle" });
key("parts-label-only", { label: "Label", tone: "idle" });
key("parts-sub-only", { sub: "Only sub", tone: "idle" });
key("parts-icon-sub", { icon: "camera", sub: "On", tone: "on" });
key("parts-label-sub", { label: "Label", sub: "Sub", tone: "active" });
key("parts-long-sub", { icon: "mic", label: "Mic", sub: "A long state word here", tone: "idle" });
key("custom-icon", { icon: { d: "M4 4h16v16H4z M8 8l8 8" }, label: "Custom", tone: "idle" });
key("custom-icon-filled", { icon: { d: "M12 2l10 20H2z", filled: true }, label: "Filled", tone: "alert" });
key("custom-icon-solid", {
  icon: { d: "M12 3a9 9 0 1 1 0 18a9 9 0 1 1 0-18z", solid: "M12 3a9 9 0 0 1 0 18z" },
  label: "Solid",
  tone: "live",
});

// Text that needs care: escaping, upper case, glyphs outside Barlow.
key("text-escape", { label: "R&B <live>", sub: `Say "hi" it's`, tone: "idle" });
key("text-sharp-s", { label: "Straße", sub: "ß", tone: "idle" });
key("text-accents", { label: "Café crème", sub: "Éé", tone: "idle" });
key("text-ellipsis-char", { label: "Wait…", sub: "–", tone: "idle" });
key("text-not-in-font", { label: "日本 OK", tone: "idle" });

// Warn faces.
key("warn-command", { icon: "mic", label: "Mic", sub: "Live", tone: "live", warn: true });
key("warn-active", { icon: "speaker", label: "Speakers", sub: "Active", tone: "active", warn: true }, DAN);
key("warn-cover", {
  icon: "pause",
  label: "Spotify",
  sub: "Playing",
  tone: "idle",
  warn: true,
  background: { image: RED_COVER, overlay: 0.55 },
});

// Covers.
const COVERS: [string, string][] = [
  ["sample", SAMPLE_COVER],
  ["red", RED_COVER],
  ["png", PNG_COVER],
  ["jpeg", JPEG_COVER],
];
for (const [name, image] of COVERS) {
  for (const overlay of [0, 0.5, 0.55, 1]) {
    key(`cover-${name}-${overlay}`, { icon: "pause", label: "Spotify", sub: "Playing", tone: "idle", background: { image, overlay } }, DAN);
  }
}
key("cover-overlay-2", { icon: "play", label: "Clamp", tone: "idle", background: { image: RED_COVER, overlay: 2 } });
key("cover-overlay-neg", { icon: "play", label: "Clamp", tone: "idle", background: { image: RED_COVER, overlay: -1 } });
key("cover-zero-area", { icon: "pause", label: "Spotify", sub: "Playing", tone: "idle", background: { image: JPEG_COVER, overlay: 0.55 } });

// Key areas.
for (const [name, area] of AREAS) {
  key(`area-${name}`, { icon: "speaker", label: "Speakers", sub: "Active", tone: "active" }, area);
  record(
    `keys/face-${name}`,
    `keySvg(face, faceSize(${JSON.stringify(area)}))`,
    keySvg({ icon: "mic", label: "Mic", sub: "Live", tone: "live" }, faceSize(area)),
    [1, 2],
  );
}

// The media key and the ATEM key, as the engine builds their faces.
const mediaKey = parseConfig({ keys: [{ kind: "media" }] }).keys[0] as MediaKey;
const mediaKeyTuned = parseConfig({
  keys: [{ kind: "media", label: "Music", tone: "on", artOverlay: 0.3, states: { paused: { tone: "on", sub: "Hold" } } }],
}).keys[0] as MediaKey;
for (const [kname, mk] of [
  ["default", mediaKey],
  ["tuned", mediaKeyTuned],
] as const) {
  for (const status of ["playing", "paused", "stopped"] as const) {
    const track = { status, source: "Spotify", title: "Below zero", artist: "Kimo Sounds" };
    key(`media-${kname}-${status}`, mediaFace(mk, track, undefined), DAN);
    key(`media-${kname}-${status}-art`, mediaFace(mk, track, SAMPLE_COVER), DAN);
  }
  key(`media-${kname}-none`, mediaFace(mk, undefined, SAMPLE_COVER), DAN);
}
for (const state of Object.keys(ATEM_FACES) as (keyof typeof ATEM_FACES)[]) {
  const base = { icon: "fade-to-black", label: "Fade to black" };
  key(`atem-${state}`, selectFace(base, { [state]: ATEM_FACES[state] }, state), DAN);
}

// Panels.
panel("blank", { kind: "blank" });
panel("blank-last", { kind: "blank" }, true);
for (const value of [0, 16, 40, 99.5, 100, 150, -5, 0.4]) panel(`level-${value}`, { kind: "level", label: "Volume", value });
panel("level-unknown", { kind: "level", label: "Volume" });
panel("level-muted", { kind: "level", label: "Mic", value: 100, muted: true, badge: true });
panel("level-muted-nobadge", { kind: "level", label: "Mic", value: 40, muted: true });
panel("level-badge", { kind: "level", label: "Mic", value: 100, badge: true });
panel("level-badge-unknown", { kind: "level", label: "Mic", badge: true });
panel("level-colour", { kind: "level", label: "Music", value: 70, color: "#4dA3ff" });
panel("level-long-label", { kind: "level", label: "A very long caption for a level", value: 55 });
panel("level-last", { kind: "level", label: "Volume", value: 16 }, true);
panel("level-warn", { kind: "level", label: "Volume", value: 16 }, false, true);
panel("level-warn-last", { kind: "level", label: "Volume", value: 16 }, true, true);
for (const position of [-100, -30, -0.5, 0, 0.5, 30, 60, 100]) {
  panel(`balance-${position}`, { kind: "balance", left: "Voices", right: "Music", position, leftColor: "#FFB000", rightColor: "#4DA3FF" });
}
panel("balance-unknown", { kind: "balance", left: "Voices", right: "Music" });
panel("balance-default-colours", { kind: "balance", left: "Music", right: "Voices", position: -30 });
const SONG = "Everything In Its Right Place (Remastered)";
const nowPlaying: [string, PanelView][] = [
  ["playing", { kind: "now-playing", track: { status: "playing", source: "Spotify", title: SONG, artist: "Radiohead", progress: 0.35 } }],
  [
    "paused",
    { kind: "now-playing", track: { status: "paused", source: "YouTube", title: "Live at the BBC", artist: "Radiohead", progress: 0.7 } },
  ],
  ["stopped", { kind: "now-playing", track: { status: "stopped", source: "vlc", title: "", artist: "", progress: 0 } }],
  ["no-player", { kind: "now-playing" }],
  ["no-progress", { kind: "now-playing", track: { status: "playing", source: "Firefox", title: "Short", artist: "Someone" } }],
  ["progress-tiny", { kind: "now-playing", track: { status: "playing", source: "Spotify", title: "T", artist: "A", progress: 0.001 } }],
  ["progress-full", { kind: "now-playing", track: { status: "playing", source: "Spotify", title: "T", artist: "A", progress: 1 } }],
  ["progress-over", { kind: "now-playing", track: { status: "playing", source: "Spotify", title: "T", artist: "A", progress: 2.5 } }],
  [
    "long-source-paused",
    {
      kind: "now-playing",
      track: {
        status: "paused",
        source: "A very long source name for the tag",
        title: SONG,
        artist: "Radiohead and friends and more friends",
        progress: 0.5,
      },
    },
  ],
  [
    "escape",
    {
      kind: "now-playing",
      track: { status: "playing", source: "R&B <fm>", title: `"Quotes" & 'apostrophes'`, artist: "<b>", progress: 0.2 },
    },
  ],
  [
    "unicode",
    { kind: "now-playing", track: { status: "playing", source: "Straße", title: "Café Straße …", artist: "Björk", progress: 0.2 } },
  ],
  [
    "spaces-cut",
    {
      kind: "now-playing",
      track: { status: "playing", source: "Spotify", title: "Word word word word word word word word", artist: "x", progress: 0.2 },
    },
  ],
];
for (const [name, view] of nowPlaying) panel(`now-${name}`, view);
panel("now-playing-last", nowPlaying[0]![1], true);
panel("now-playing-warn-last", nowPlaying[0]![1], true, true);

// Calibration: the key pattern and the four panels.
for (const [name, area] of [
  ["zero", ZERO],
  ["dan", DAN],
  ["i7", { inset: 7, x: 0, y: 0 }],
  ["test", { inset: 3, x: -3, y: 0 }],
] as const) {
  record(`calibration/key-${name}`, `calibrationImage(${JSON.stringify(area)})`, calibrationImage(area), [1, 4]);
  for (let i = 0; i < 4; i++)
    record(`calibration/panel-${name}-${i}`, `calibrationPanel(${i}, ${JSON.stringify(area)})`, calibrationPanel(i, area), [1, 2]);
}

// `tally render` of both configs, with --faces, and the file lists with and without it.
const CONFIGS: [string, string][] = [
  ["dan-desktop", join(ROOT, "examples/dan-desktop.json")],
  ["dan-live", join(OUT, "configs/dan-live.json")],
];
const renderFiles: Record<string, string[]> = {};
for (const [cname, path] of CONFIGS) {
  const config = parseConfig(JSON.parse(readFileSync(path, "utf8")));
  for (const faces of [false, true]) {
    const dir = mkdtempSync(join(tmpdir(), "tally-golden-"));
    const svgs: [string, string, number][] = [];
    const { files } = await renderAll(config, dir, undefined, { faces, onSvg: (n, s, scale) => svgs.push([n, s, scale]) });
    renderFiles[`${cname}${faces ? " --faces" : ""}`] = files.map((f) => f.slice(dir.length + 1));
    rmSync(dir, { recursive: true, force: true });
    if (!faces) continue;
    for (const [n, s, scale] of svgs) {
      record(`render/${cname}/${n}`, `tally render --faces of ${cname}: ${n}.png at scale ${scale}`, s, [1, scale]);
    }
  }
}

// The README picture: the same faces as scripts/docs-image.ts.
{
  const keys = [
    keyImage({ icon: "mic", label: "Mic", sub: "Live", tone: "live" }, ZERO),
    keyImage({ icon: "speaker", label: "Speakers", sub: "Active", tone: "active" }, ZERO),
    keyImage({ icon: "headset", label: "Headset", sub: "Ready", tone: "idle" }, ZERO),
    keyImage({ icon: "camera", label: "Camera", sub: "On", tone: "on" }, ZERO),
    keyImage({ icon: "previous", label: "Previous", tone: "idle" }, ZERO),
    keyImage({ icon: "pause", label: "Spotify", sub: "Playing", tone: "idle", background: { image: SAMPLE_COVER, overlay: 0.55 } }, ZERO),
    keyImage({ icon: "next", label: "Next", tone: "idle" }, ZERO),
    keyImage({ icon: "fade-to-black", label: "Fade to black", sub: "Live", tone: "idle" }, ZERO),
  ];
  const panels = [
    panelSvg({ kind: "level", label: "Mic", value: 100, badge: true }),
    panelSvg({ kind: "level", label: "Volume", value: 16 }),
    panelSvg({ kind: "balance", left: "Voices", right: "Music", position: 30, leftColor: "#FFB000", rightColor: "#4DA3FF" }),
    panelSvg(
      {
        kind: "now-playing",
        track: { status: "playing", source: "Spotify", title: "Everything In Its Right Place", artist: "Radiohead", progress: 0.42 },
      },
      true,
    ),
  ];
  record("docs/deck", "scripts/docs-image.ts: docs/deck.png", deckSvg(keys, panels), [1, 1.5]);
}

json("cases.json", cases);
json("render-files.json", renderFiles);

// ---------------------------------------------------------------------------
// The width sample: strings, sizes, weights and spacings in use, and more.

const SAMPLE_STRINGS = new Set<string>();
for (let i = 0; i <= 150; i++) {
  SAMPLE_STRINGS.add(String(i));
  SAMPLE_STRINGS.add(`${i}%`);
}
for (const s of [
  "–",
  "…",
  "AV",
  "To",
  "Ya",
  "VA",
  "LT",
  "fi",
  "fl",
  "ff",
  "ffi",
  "ffl",
  "office",
  "ß",
  "SS",
  "é",
  "É",
  "Ü",
  "ñ",
  "ø",
  "æ",
  "œ",
  " ",
  "  ",
  "",
  "a b",
  "A  B",
]) {
  SAMPLE_STRINGS.add(s);
}
for (const [, path] of CONFIGS) {
  const words = readFileSync(path, "utf8").match(/"[^"]*"/g) ?? [];
  for (const w of words) {
    const s = JSON.parse(w) as string;
    SAMPLE_STRINGS.add(s);
    SAMPLE_STRINGS.add(s.toUpperCase());
    for (const part of s.split(/\s+/)) if (part) SAMPLE_STRINGS.add(part.toUpperCase());
  }
}
for (const s of [
  "PLAYING",
  "PAUSED",
  "STOPPED",
  "NO PLAYER",
  "MUTED",
  "LIVE",
  "FAILED",
  "READY",
  "ACTIVE",
  "OFFLINE",
  "FADING",
  "BLACK",
  "MEDIA",
  "UNKNOWN",
  "Unknown",
  "OFFSET X",
  "OFFSET Y",
  "INSET",
  "TURN TO CHANGE",
  "CTRL-C TO END",
  "SPOTIFY",
  "YOUTUBE",
  "YOUTUBE MUSIC",
  "SOUNDCLOUD",
  "THE QUICK BROWN FOX JUMPS OVER THE LAZY DOG",
  "the quick brown fox jumps over the lazy dog",
  "Everything In Its Right Place (Remastered)",
  "Radiohead",
  "Kimo Sounds",
  "Below zero",
  "AVAVAV WAVE Type Toyota Yacht",
  "-1",
  "-40",
  "40",
  "3.5",
]) {
  SAMPLE_STRINGS.add(s);
}
const SAMPLE_STYLES: [number, number, number][] = [];
for (let size = 17; size >= 12; size -= 0.5) for (const w of [600, 700]) SAMPLE_STYLES.push([size, w, 0.04]);
for (const s of [
  [13, 500, 0.04],
  [13, 600, 0.04],
  [13, 600, 0.08],
  [11, 700, 0.08],
  [30, 700, 0],
  [22, 700, 0],
  [19, 700, 0],
  [15, 500, 0],
  [12, 500, 0],
  [10, 600, 0.04],
] as [number, number, number][]) {
  SAMPLE_STYLES.push(s);
}
for (const t of SAMPLE_STRINGS) for (const [size, weight, ls] of SAMPLE_STYLES) textWidth(t, size, weight, ls);
json("widths.json", [...widths.values()]);

// Glyphs and kerning, as opentype.js's forEachGlyph sees them: to find the
// cause when a Go width differs.
interface OtGlyph {
  index: number;
  advanceWidth?: number;
  unicode?: number;
}
interface OtFont {
  unitsPerEm: number;
  defaultRenderOptions: Record<string, unknown>;
  stringToGlyphs(s: string, options: Record<string, unknown>): OtGlyph[];
  getKerningValue(a: OtGlyph, b: OtGlyph): number;
  position: {
    getDefaultScriptName(): string;
    getKerningTables(script: string, language: unknown): unknown;
    getKerningValue(tables: unknown, a: number, b: number): number;
  };
}
const glyphs: Record<string, unknown> = {};
for (const [weight, f] of fonts().byWeight) {
  const font = f as unknown as OtFont;
  const options: Record<string, unknown> = { ...font.defaultRenderOptions, kerning: true };
  const script = font.position.getDefaultScriptName();
  const tables = font.position.getKerningTables(script, options.language);
  const runs: Record<string, { glyphs: number[]; advances: number[]; kerns: number[] }> = {};
  for (const t of SAMPLE_STRINGS) {
    const gs = font.stringToGlyphs(t, options);
    runs[t] = {
      glyphs: gs.map((g) => g.index),
      advances: gs.map((g) => g.advanceWidth ?? 0),
      kerns: gs
        .slice(0, -1)
        .map((g, i) => (tables ? font.position.getKerningValue(tables, g.index, gs[i + 1]!.index) : font.getKerningValue(g, gs[i + 1]!))),
    };
  }
  glyphs[String(weight)] = { unitsPerEm: font.unitsPerEm, script, renderOptions: font.defaultRenderOptions, runs };
}
json("glyphs.json", glyphs);

// ---------------------------------------------------------------------------
// Config: every refusal with its exact message, and accepted configs with
// what they parse to. The configs are JSON text, so the key order is kept.

interface ConfigCase {
  name: string;
  json: string;
  error?: string;
  parsed?: unknown;
}

const configCases: ConfigCase[] = [];
const seen = new Set<string>();

function configCase(name: string, text: string): void {
  if (seen.has(text)) return;
  seen.add(text);
  try {
    const parsed = parseConfig(JSON.parse(text));
    configCases.push({ name, json: text, parsed });
  } catch (e) {
    if (!(e instanceof ConfigError)) throw e;
    configCases.push({ name, json: text, error: e.message });
  }
}

const HAND: [string, unknown][] = [
  ["empty", {}],
  ["not an object", []],
  ["string", "x"],
  ["null", null],
  ["schema", { $schema: "https://example.org/x.json" }],
  ["unknown top", { brightnes: 70 }],
  ["unknown top after a good one", { brightness: 70, zzz: 1, aaa: 2 }],
  ["brightness string", { brightness: "70" }],
  ["brightness low", { brightness: -1 }],
  ["brightness high", { brightness: 101 }],
  ["brightness fraction", { brightness: 33.5 }],
  ["keys 9", { keys: [null, null, null, null, null, null, null, null, null] }],
  ["dials 5", { dials: [null, null, null, null, null] }],
  ["keys object", { keys: {} }],
  ["dials string", { dials: "x" }],
  ["key string", { keys: ["x"] }],
  ["key number", { keys: [1] }],
  ["dial string", { dials: ["x"] }],
  ["dial number", { dials: [1] }],
  ["key kind bad", { keys: [{ kind: "rocket", zzz: 1 }] }],
  ["key kind number", { keys: [{ kind: 3 }] }],
  ["key kind command", { keys: [{ kind: "command", label: "A" }] }],
  ["key pres", { keys: [{ pres: ["a"] }] }],
  ["key press empty", { keys: [{ press: [] }] }],
  ["key press string", { keys: [{ press: "a" }] }],
  ["key press number item", { keys: [{ press: ["a", 3] }] }],
  ["key icon rocket", { keys: [{ icon: "rocket" }] }],
  ["key icon number", { keys: [{ icon: 3 }] }],
  ["key icon object no d", { keys: [{ icon: {} }] }],
  ["key icon object bad field", { keys: [{ icon: { d: "M0 0", x: 1 } }] }],
  ["key icon filled bad", { keys: [{ icon: { d: "M0 0", filled: "yes" } }] }],
  ["key icon solid bad", { keys: [{ icon: { d: "M0 0", solid: 3 } }] }],
  ["key icon custom", { keys: [{ icon: { d: "M0 0", filled: true, solid: "M1 1" } }] }],
  ["key label number", { keys: [{ label: 3 }] }],
  ["key sub number", { keys: [{ sub: 3 }] }],
  ["key tone bad", { keys: [{ tone: "blue" }] }],
  ["key tone number", { keys: [{ tone: 3 }] }],
  ["key states not object", { keys: [{ status: ["s"], states: [] }] }],
  ["key states tone", { keys: [{ status: ["s"], states: { a: { tone: "blue" } } }] }],
  ["key states unknown", { keys: [{ status: ["s"], states: { a: { press: ["x"] } } }] }],
  ["key states face not object", { keys: [{ status: ["s"], states: { a: "x" } }] }],
  ["key states no status", { keys: [{ states: { a: {} } }] }],
  ["key refresh no status", { keys: [{ refresh: ["audio"] }] }],
  ["key both needs", { keys: [{ states: { a: {} }, refresh: ["audio"] }] }],
  ["key refresh not list", { keys: [{ status: ["s"], refresh: "audio" }] }],
  ["key refresh bad", { keys: [{ status: ["s"], refresh: ["loud"] }] }],
  ["key refresh number", { keys: [{ status: ["s"], refresh: [3] }] }],
  ["key refresh interval low", { keys: [{ status: ["s"], refresh: [{ interval: 0.01 }] }] }],
  ["key refresh interval high", { keys: [{ status: ["s"], refresh: [{ interval: 86401 }] }] }],
  ["key refresh interval string", { keys: [{ status: ["s"], refresh: [{ interval: "5" }] }] }],
  ["key refresh interval and follow", { keys: [{ status: ["s"], refresh: [{ interval: 5, follow: ["x"] }] }] }],
  ["key refresh follow and interval", { keys: [{ status: ["s"], refresh: [{ follow: ["x"], interval: 5 }] }] }],
  ["key refresh follow bad", { keys: [{ status: ["s"], refresh: [{ follow: "x" }] }] }],
  ["key refresh empty object", { keys: [{ status: ["s"], refresh: [{}] }] }],
  ["key refresh all", { keys: [{ status: ["s"], refresh: ["audio", "player", { interval: 0.1 }, { follow: ["f", "a"] }] }] }],
  ["key status string", { keys: [{ status: "spotify" }] }],
  ["key status media", { keys: [{ status: "media", states: { playing: {} } }] }],
  ["key status number", { keys: [{ status: 3 }] }],
  ["atem no host", { keys: [{ kind: "atem-fade-to-black" }] }],
  ["atem host number", { keys: [{ kind: "atem-fade-to-black", host: 3 }] }],
  ["atem press", { keys: [{ kind: "atem-fade-to-black", host: "h", press: ["x"] }] }],
  ["atem states", { keys: [{ kind: "atem-fade-to-black", host: "h", label: "F", states: { live: { tone: "on" }, default: {} } }] }],
  ["media art bad", { keys: [{ kind: "media", art: "yes" }] }],
  ["media art bad first", { keys: [{ kind: "media", press: 3, art: "yes" }] }],
  ["media art false", { keys: [{ kind: "media", art: false }] }],
  ["media overlay high", { keys: [{ kind: "media", artOverlay: 2 }] }],
  ["media overlay string", { keys: [{ kind: "media", artOverlay: "x" }] }],
  ["media status string", { keys: [{ kind: "media", status: "spotify" }] }],
  ["media refresh empty", { keys: [{ kind: "media", refresh: [] }] }],
  ["media hosts not object", { keys: [{ kind: "media", hosts: [] }] }],
  ["media hosts value", { keys: [{ kind: "media", hosts: { "a.com": 3 } }] }],
  ["media hosts", { keys: [{ kind: "media", hosts: { "Example.ORG": "Ex", "youtube.com": "YT" } }] }],
  ["media unknown", { keys: [{ kind: "media", host: "x" }] }],
  ["media states", { keys: [{ kind: "media", states: { none: { label: "Off" }, playing: { tone: "live" } } }] }],
  ["dial unknown", { dials: [{ trun: ["x"] }] }],
  ["dial directions not object", { dials: [{ directions: "x" }] }],
  ["dial directions missing right", { dials: [{ directions: { left: "a" } }] }],
  ["dial directions missing left", { dials: [{ directions: { right: "a" } }] }],
  ["dial directions unknown", { dials: [{ directions: { left: "a", right: "b", up: "c" } }] }],
  ["dial directions before turn", { dials: [{ turn: 3, directions: 3 }] }],
  ["dial turn bad", { dials: [{ turn: "x" }] }],
  ["dial step high", { dials: [{ step: 1001 }] }],
  ["dial step low", { dials: [{ step: -1 }] }],
  ["dial step fraction", { dials: [{ step: 0.25 }] }],
  ["dial press bad", { dials: [{ press: [] }] }],
  ["dial status string", { dials: [{ status: "x" }] }],
  ["dial refresh no status", { dials: [{ refresh: ["audio"] }] }],
  ["dial refresh no status bad panel", { dials: [{ refresh: ["audio"], panel: { kind: "x" } }] }],
  ["dial turn no status", { dials: [{ turn: ["x", "{direction}"] }] }],
  ["dial panel null", { dials: [{ panel: null }] }],
  ["dial panel string", { dials: [{ panel: "level" }] }],
  ["dial panel kind bad", { dials: [{ panel: { kind: "x" } }] }],
  ["dial panel kind missing", { dials: [{ panel: {} }] }],
  ["dial panel blank extra", { dials: [{ panel: { kind: "blank", label: "x" } }] }],
  ["dial level no label", { dials: [{ panel: { kind: "level" } }] }],
  ["dial level badge bad", { dials: [{ panel: { kind: "level", badge: "x" } }] }],
  ["dial level colour bad", { dials: [{ panel: { kind: "level", label: "a", color: "red" } }] }],
  ["dial level colour short", { dials: [{ panel: { kind: "level", label: "a", color: "#FFF" } }] }],
  ["dial level colour number", { dials: [{ panel: { kind: "level", label: "a", color: 3 } }] }],
  ["dial level colour case", { dials: [{ panel: { kind: "level", label: "a", color: "#abCDef" } }] }],
  ["dial level unknown", { dials: [{ panel: { kind: "level", label: "a", colour: "#FFFFFF" } }] }],
  ["dial balance no left", { dials: [{ panel: { kind: "balance", right: "b" } }] }],
  ["dial balance no right", { dials: [{ panel: { kind: "balance", left: "a" } }] }],
  ["dial balance colour", { dials: [{ panel: { kind: "balance", left: "a", right: "b", rightColor: "#12345G" } }] }],
  ["dial now hosts bad", { dials: [{ panel: { kind: "now-playing", hosts: "x" } }] }],
  ["dial now hosts", { dials: [{ panel: { kind: "now-playing", hosts: { "Example.org": "Example" } } }] }],
  ["dial now unknown", { dials: [{ panel: { kind: "now-playing", art: true } }] }],
  ["keyArea not object", { keyArea: 3 }],
  ["keyArea unknown", { keyArea: { margin: 3 } }],
  ["keyArea inset fraction", { keyArea: { inset: 3.5 } }],
  ["keyArea inset low", { keyArea: { inset: -1 } }],
  ["keyArea inset high", { keyArea: { inset: 41 } }],
  ["keyArea inset high fraction", { keyArea: { inset: 40.5 } }],
  ["keyArea inset string", { keyArea: { inset: "3" } }],
  ["keyArea offset not object", { keyArea: { inset: 3, offset: 3 } }],
  ["keyArea offset unknown", { keyArea: { inset: 3, offset: { z: 1 } } }],
  ["keyArea offset x out", { keyArea: { inset: 3, offset: { x: -4 } } }],
  ["keyArea offset y out", { keyArea: { inset: 0, offset: { y: 1 } } }],
  ["keyArea offset y neg out zero inset", { keyArea: { offset: { y: -1 } } }],
  ["keyArea offset x and y out", { keyArea: { inset: 2, offset: { x: 3, y: 3 } } }],
  ["keyArea offset y range", { keyArea: { inset: 3, offset: { y: 41 } } }],
  ["keyArea offset x fraction", { keyArea: { inset: 3, offset: { x: 1.5 } } }],
  ["keyArea dan", { keyArea: { inset: 3, offset: { x: -3, y: -3 } } }],
  ["keyArea max", { keyArea: { inset: 40, offset: { x: 40, y: -40 } } }],
  ["key order: brightness before keys", { keys: [1], brightness: "x" }],
  ["key order: keyArea before keys", { keys: [1], keyArea: 3 }],
  ["key order: keys before dials", { dials: [1], keys: [1] }],
  ["key order: unknown before all", { keys: [1], zzz: 1 }],
  ["state order", { keys: [{ status: ["s"], states: { zebra: {}, apple: {}, default: {}, "Speakers live": { tone: "active" } } }] }],
  [
    "state names that JS objects have",
    { keys: [{ status: ["s"], states: { constructor: { label: "C" }, toString: {}, __proto__x: {} } }] },
  ],
];
for (const [name, v] of HAND) configCase(name, JSON.stringify(v));
// JSON text that JSON.stringify cannot make: duplicate keys, and the __proto__ key.
configCase("duplicate key, last wins", '{"brightness": 10, "brightness": 20}');
configCase("duplicate state", '{"keys": [{"status": ["s"], "states": {"a": {"label": "1"}, "b": {}, "a": {"label": "2"}}}]}');
configCase("number forms", '{"brightness": 5e1, "keyArea": {"inset": 3.0, "offset": {"x": -3e0}}}');
configCase("negative zero", '{"keyArea": {"inset": 0, "offset": {"x": -0}}}');
configCase("big number", '{"brightness": 1e400}');
configCase("proto key", '{"keys": [{"status": ["s"], "states": {"__proto__": {"label": "P"}}}]}');

// Mutations of both configs: every value replaced by each wrong kind, and an
// unknown field added at the start and at the end of every object.
const WRONG: unknown[] = [42, -1, 0.5, "x", "", true, null, [], ["x"], {}, { zzz: 1 }];
type Path = (string | number)[];

function paths(v: unknown, at: Path = []): Path[] {
  const out: Path[] = [at];
  if (Array.isArray(v)) {
    for (const [i, e] of v.entries()) out.push(...paths(e, [...at, i]));
  } else if (v && typeof v === "object") for (const [k, e] of Object.entries(v)) out.push(...paths(e, [...at, k]));
  return out;
}

function setAt(v: unknown, at: Path, value: unknown): unknown {
  if (at.length === 0) return value;
  const [head, ...rest] = at;
  if (Array.isArray(v)) return v.map((e, i) => (i === head ? setAt(e, rest, value) : e));
  const o = v as Record<string, unknown>;
  const out: Record<string, unknown> = {};
  for (const [k, e] of Object.entries(o)) out[k] = k === head ? setAt(e, rest, value) : e;
  return out;
}

function addField(v: unknown, at: Path, first: boolean): unknown {
  if (at.length === 0) {
    if (!v || typeof v !== "object" || Array.isArray(v)) return undefined;
    const o = v as Record<string, unknown>;
    return first ? { zzz: 1, ...o } : { ...o, zzz: 1 };
  }
  const [head, ...rest] = at;
  if (Array.isArray(v)) return v.map((e, i) => (i === head ? addField(e, rest, first) : e));
  const out: Record<string, unknown> = {};
  for (const [k, e] of Object.entries(v as Record<string, unknown>)) out[k] = k === head ? addField(e, rest, first) : e;
  return out;
}

for (const [cname, path] of CONFIGS) {
  const base = JSON.parse(readFileSync(path, "utf8"));
  configCase(cname, JSON.stringify(base));
  for (const at of paths(base)) {
    const where = at.join(".") || "(top)";
    for (const w of WRONG) configCase(`${cname}: ${where} = ${JSON.stringify(w)}`, JSON.stringify(setAt(base, at, w)));
    for (const first of [true, false]) {
      const changed = addField(base, at, first);
      if (changed !== undefined && JSON.stringify(changed).includes("zzz")) {
        configCase(`${cname}: ${where} + zzz ${first ? "first" : "last"}`, JSON.stringify(changed));
      }
    }
  }
}
json("config/cases.json", configCases);

// loadConfig's own messages, which come from the runtime. Go cannot make
// the same text; the Go tests check the "<path>: cannot read: " and
// "<path>: not JSON: " starts.
const loadErrors: { name: string; json?: string; error: string }[] = [];
{
  const { loadConfig } = await import("../src/config.ts");
  const dir = mkdtempSync(join(tmpdir(), "tally-golden-"));
  try {
    await loadConfig(join(dir, "missing.json"));
  } catch (e) {
    loadErrors.push({ name: "missing", error: (e as Error).message.replaceAll(dir, "<dir>") });
  }
  for (const [name, text] of [
    ["empty", ""],
    ["truncated", '{"keys": ['],
    ["trailing comma", '{"brightness": 1,}'],
    ["comment", "// x\n{}"],
    ["single quotes", "{'a': 1}"],
  ] as const) {
    const file = join(dir, "c.json");
    writeFileSync(file, text);
    try {
      await loadConfig(file);
    } catch (e) {
      loadErrors.push({ name, json: text, error: (e as Error).message.replaceAll(dir, "<dir>") });
    }
  }
  rmSync(dir, { recursive: true, force: true });
}
json("config/load-errors.json", loadErrors);

// parseKeyArea with the calibrate path, as `tally calibrate` uses it.
const calibrateCases: { name: string; value: unknown; error?: string; area?: KeyArea }[] = [];
for (const [name, value] of [
  ["nan", { inset: Number.NaN, offset: { x: 0, y: 0 } }],
  ["fraction", { inset: 3.5, offset: { x: 0, y: 0 } }],
  ["ok", { inset: 3, offset: { x: -3, y: 0 } }],
  ["out", { inset: 2, offset: { x: 3, y: 0 } }],
] as const) {
  try {
    calibrateCases.push({ name, value: String(value.inset), area: parseKeyArea(value, "calibrate") });
  } catch (e) {
    calibrateCases.push({ name, value: String(value.inset), error: (e as Error).message });
  }
}
json("config/calibrate.json", calibrateCases);

// ---------------------------------------------------------------------------
// Vectors: pure functions of the TS, input and output.

const FACE_BASE = { icon: "speaker", label: "Speakers" };
const STATES = {
  "Speakers live": { sub: "Active", tone: "active" as const },
  Speakers: { sub: "Plain", tone: "on" as const },
  muted: { icon: "speaker-off", sub: "Muted", tone: "alert" as const },
  live: { sub: "{1}", label: "{2}" },
  fill: { label: "Now {0} / {1}", sub: "{3}" },
  default: { sub: "Ready" },
};
const SELECT: [string, object, object, string | undefined][] = [];
for (const stdout of [
  undefined,
  "",
  "\n\n",
  "Speakers live",
  "Speakers live\n",
  "  Speakers live  ",
  "Speakers  live",
  "Speakers muted",
  "Speakers",
  "muted 100",
  "live 40",
  "live\nspotify\nTitle",
  "live\n\n  spotify  \n",
  "live",
  "fill\na\n\nb\nc",
  "fill",
  "nothing",
  "Speakers\tlive",
]) {
  SELECT.push(["dan-like", FACE_BASE, STATES, stdout]);
}
SELECT.push(["no default", { label: "Key {1}", sub: "{2}" }, { a: { tone: "on" } }, "x\none"]);
SELECT.push(["no default empty", { label: "Key {1}", sub: "{2}" }, { a: { tone: "on" } }, undefined]);
SELECT.push(["no states", { label: "Mic" }, {}, "live"]);
SELECT.push(["state sub empty placeholder", { label: "L", sub: "Base sub" }, { a: { sub: "{5}" } }, "a"]);
SELECT.push(["state label empty placeholder", { label: "Base label" }, { a: { label: "{5}" } }, "a"]);
SELECT.push(["base tone", { label: "L", tone: "dim" }, {}, ""]);
SELECT.push(["placeholder big index", { label: "{10}" }, {}, "a\nb\nc\nd\ne\nf\ng\nh\ni\nj\nk"]);
SELECT.push(["placeholder braces", { label: "{x} {1} {01}" }, {}, "a\nb"]);
SELECT.push(["only placeholders space", { label: "{1} {2}" }, {}, "a"]);

const HOST_SETS = { default: DEFAULT_HOSTS, custom: { ...DEFAULT_HOSTS, "example.org": "Example", "www.example.com": "Never" } };
const URLS = [
  "https://www.youtube.com/watch?v=1",
  "https://youtube.com",
  "https://m.youtube.com/watch",
  "https://music.youtube.com/watch",
  "https://www.music.youtube.com/",
  "https://YouTube.COM/x",
  "https://youtube.com:8080/x",
  "https://user:pw@open.spotify.com/track/1",
  "https://open.spotify.com/track/1",
  "https://spotify.com/",
  "https://www.bbc.co.uk/iplayer",
  "https://bbc.co.uk",
  "https://co.uk",
  "https://uk",
  "https://youtube.com./x",
  "https://youtu.be/abc",
  "https://www.www.youtube.com",
  "https://sub.example.org/a",
  "https://www.example.com/",
  "https://example.com",
  "file:///home/dan/a.mp3",
  "not a url",
  "",
  "spotify:track:123",
  "http://[::1]/",
  "https://192.168.1.1/",
  "https://ÉXAMPLE.org",
  "https://bücher.example.org",
  "  https://youtube.com  ",
  "https://you\ttube.com",
  "HTTPS://YOUTUBE.COM",
  "https:youtube.com",
  "//youtube.com",
  "https://youtube.com%2e",
  "https://twitch.tv/x",
  "https://www.netflix.com/watch/1",
  "data:text/plain,hi",
  "about:blank",
];
const TRACKS = [
  "",
  "\n",
  "No player could handle this command",
  "Playing\tspotify\thttps://open.spotify.com/track/1\tSong\tArtist\t30000000\t120000000\thttps://i.scdn.co/image/x",
  "Playing\tspotify\thttps://open.spotify.com/track/1\tSong\tArtist\t30000000\t120000000",
  "Paused\tfirefox\thttps://www.youtube.com/watch?v=1\tVideo\t\t\t\t",
  "Stopped\tchromium\thttps://example.net/\tT\tA\t0\t0",
  "playing\tplayerctld\t\tT\tA\t1\t-5",
  "PLAYING\tvlc\t\tT\tA\t1.5\t2e6",
  "Playing\tvlc",
  "Playing",
  "Unknown\tvlc\t\tT\tA",
  "\n  \nPlaying\tmpv\t\t  Padded title  \t Artist \t 5000000 \t 10000000 \t file:///a.jpg ",
  "  Playing  \tmpv\t\tT\tA",
  "Playing\tmpv\tfile:///music/x.mp3\tT\tA\t0\t1",
  "Playing\tplayerctld\thttps://soundcloud.com/x\tT\tA, B\t10\t20\t",
  "Paused\t\t\t\t\t\t\t\t\textra",
];
const status = {
  outputLines: [undefined, "", "a", " a \n\n b\r\n", "\n\na\n", "a\r\nb"].map((s) => ({ stdout: s ?? null, lines: outputLines(s) })),
  selectFace: SELECT.map(([name, base, states, stdout]) => ({
    name,
    base,
    states,
    stdout: stdout ?? null,
    face: selectFace(base, states as Record<string, object>, stdout),
  })),
  parseLevel: [
    "",
    "16",
    "live 16",
    "muted 100",
    "MUTED 5",
    "off 3",
    "on 7",
    "unmuted 9",
    "42%",
    "42 %",
    "-5",
    "1.5",
    "1.",
    ".5",
    "150%",
    "loud",
    "live",
    "live  16",
    " live 16 \nmore",
    "\n16",
    "16\n17",
    "0x10",
    "1e3",
    "live 16%",
    "Live 16",
  ].map((s) => ({ stdout: s, level: parseLevel(s) ?? null })),
  parseBalance: ["", "-30", "250", "-250", "left", "0", "-0", "3.5", "3.", "+3", " 12 ", "12\nx", "1e2"].map((s) => ({
    stdout: s,
    balance: parseBalance(s) ?? null,
  })),
  parseTrack: TRACKS.flatMap((s) => Object.entries(HOST_SETS).map(([hosts, h]) => ({ stdout: s, hosts, track: parseTrack(s, h) ?? null }))),
  siteName: URLS.flatMap((u) => Object.entries(HOST_SETS).map(([hosts, h]) => ({ url: u, hosts, site: siteName(u, h) ?? null }))),
  hosts: HOST_SETS,
  firstPlayer: [
    'as 2 "org.mpris.MediaPlayer2.spotify" "org.mpris.MediaPlayer2.firefox.instance_1_42"',
    'as 1 "org.mpris.MediaPlayer2.firefox.instance_1_42"',
    'as 1 "org.mpris.MediaPlayer2.chromium.instance123"',
    'as 1 "org.mpris.MediaPlayer2.vlc.instance_x"',
    "as 0",
    "",
  ].map((s) => ({ busctl: s, player: firstPlayer(s) ?? null })),
  mediaArgv: MEDIA_ARGV,
  playerNamesArgv: PLAYER_NAMES_ARGV,
  mediaFaces: MEDIA_FACES,
  atemFaces: ATEM_FACES,
  isAudioEvent: [
    "Event 'change' on sink #56",
    "Event 'new' on source #3",
    "Event 'change' on server #-1",
    "Event 'remove' on card #2",
    "Event 'change' on sink-input #9",
    "Event 'new' on source-output #1",
    "Event 'change' on client #4",
    "Event 'new' on module #4",
    "Event 'change' on sample-cache #1",
    "Event 'change' on sinks",
    "on sink",
  ].map((line) => ({ line, audio: isAudioEvent(line) })),
};
// mediaStatus with a fake runner, as test/media.test.ts does.
const mediaStatusCases: { name: string; metadata: Result; names: Result; result: Result }[] = [];
for (const [name, metadata, names] of [
  [
    "playerctld",
    { code: 0, stdout: "Playing\tplayerctld\t\tT\tA\t1\t2\t\n", stderr: "" },
    { code: 0, stdout: 'as 1 "org.mpris.MediaPlayer2.vlc"', stderr: "" },
  ],
  ["playerctld, busctl fails", { code: 0, stdout: "Playing\tplayerctld\t\tT\tA", stderr: "" }, { code: 1, stdout: "", stderr: "no" }],
  ["playerctld, no names", { code: 0, stdout: "Playing\tplayerctld\t\tT\tA", stderr: "" }, { code: 0, stdout: "as 0", stderr: "" }],
  [
    "real player",
    { code: 0, stdout: "Paused\tspotify\thttps://open.spotify.com/x\tT\tA", stderr: "" },
    { code: 0, stdout: "unused", stderr: "" },
  ],
  ["no player", { code: 1, stdout: "", stderr: "No players found\n" }, { code: 0, stdout: "unused", stderr: "" }],
] as const) {
  const runner: Runner = async (argv) =>
    argv === MEDIA_ARGV ? { ...metadata } : argv === PLAYER_NAMES_ARGV ? { ...names } : { code: 127, stdout: "", stderr: "" };
  mediaStatusCases.push({ name, metadata, names, result: await mediaStatus(runner) });
}

const render = {
  balance: [-1000, -100, -30.5, -30, -1, 0, 0.5, 1, 30, 60, 100, 500].map((p) => ({ position: p, balance: balance(p) })),
  fitLabel: [...LABELS.map(([, l]) => l.toUpperCase()), "", "A", "FADE TO BLACK", "THE QUICK BROWN FOX JUMPS", "X Y"].map((label) => ({
    label,
    maxWidth: 104,
    fit: fitLabel(label, 104),
  })),
  ellipsize: [
    ["Short", 19, 700, 168, 0],
    [SONG, 19, 700, 168, 0],
    [SONG, 15, 500, 168, 0],
    ["A VERY LONG SOURCE NAME FOR THE TAG", 13, 600, 80, 0.08],
    ["Word word word word word word word word", 19, 700, 168, 0],
    ["W", 19, 700, 1, 0],
    ["", 19, 700, 0, 0],
    ["Café Straße …", 19, 700, 60, 0],
    ["ab   cd   ef   gh   ij   kl   mn   op   qr", 15, 500, 100, 0],
  ].map(([t, size, weight, max, ls]) => ({
    text: t,
    size,
    weight,
    maxWidth: max,
    letterSpacing: ls,
    result: ellipsize(t as string, size as number, weight as number, max as number, ls as number),
  })),
};

const behaviour = {
  show: [
    ["audio-switch", "Arctis Nova 3X"],
    ["a'b"],
    [""],
    ["x=y", "a@b%c+d:e,f.g/h-i_j"],
    ["$HOME"],
    ["{{status}}\t{{x}}"],
    MEDIA_ARGV,
  ].map((argv) => ({
    argv,
    shown: show(argv),
  })),
  turnArgv: [
    [["deck-audio", "sink", "{direction}", "{step}"], { left: "down", right: "up" }, 2, 3],
    [["deck-audio", "sink", "{direction}", "{step}"], { left: "down", right: "up" }, 2, -1],
    [["p", "{step}{direction}"], { left: "-", right: "+" }, 5, -2],
    [["p", "{step}{step}", "{direction}{direction}"], { left: "l", right: "r" }, 0.1, 3],
    [["p", "{step}"], { left: "l", right: "r" }, 1 / 3, 1],
    [["p", "{step}"], { left: "l", right: "r" }, 0.0005, 1],
    [["p", "{step}"], { left: "l", right: "r" }, 0.0015, 1],
    [["p", "{step}"], { left: "l", right: "r" }, 1000, 127],
    [["p", "{step}"], { left: "l", right: "r" }, 0, 5],
    [["p", "{Direction}"], { left: "l", right: "r" }, 1, 0],
  ].map(([template, directions, step, ticks]) => ({
    template,
    directions,
    step,
    ticks,
    argv: turnArgv(template as string[], directions as { left: string; right: string }, step as number, ticks as number),
  })),
  slug: ["live", "Speakers live", "Arctis Nova 3X muted", "default", "", "---", "Ünïcode", "a__b", "-a-"].map((s) => ({
    name: s,
    slug:
      s
        .toLowerCase()
        .replace(/[^a-z0-9]+/g, "-")
        .replace(/^-|-$/g, "") || "state",
  })),
  keyAreaJson: AREAS.map(([, a]) => ({ area: a, json: keyAreaJson(a) })),
  turnArea: [
    [{ inset: 3, x: 0, y: 0 }, 0, 1],
    [{ inset: 3, x: -3, y: 0 }, 0, -1],
    [{ inset: 3, x: 0, y: 1 }, 1, 2],
    [{ inset: 3, x: 3, y: 0 }, 2, -1],
    [{ inset: 3, x: 0, y: 0 }, 2, 1],
    [{ inset: 3, x: 0, y: 0 }, 3, 5],
    [{ inset: 40, x: 0, y: 0 }, 2, 1],
    [{ inset: 0, x: 0, y: 0 }, 2, -1],
    [{ inset: 0, x: 0, y: 0 }, 0, 1],
  ].map(([area, dial, ticks]) => {
    const before = area as KeyArea;
    const after = turnArea(before, dial as number, ticks as number);
    return { area: before, dial, ticks, result: after, same: after === before };
  }),
  childEnv: [
    { PATH: "/bin", LD_LIBRARY_PATH: "/a:/b:/c", TALLY_LIBRARY_PATH: "/a:/c" },
    { PATH: "/bin", LD_LIBRARY_PATH: "/a", TALLY_LIBRARY_PATH: "/a" },
    { PATH: "/bin", LD_LIBRARY_PATH: "/x::/a", TALLY_LIBRARY_PATH: "/a" },
    { PATH: "/bin", TALLY_LIBRARY_PATH: "/a" },
    { PATH: "/bin", LD_LIBRARY_PATH: "/a" },
  ].map((env) => ({ env, child: childEnv(env) })),
  mediaStatus: mediaStatusCases,
  tickCoalescer: await tickVectors(),
  serial: await serialVectors(),
  debounce: debounceVectors(),
};

/** Lets every resolved promise run its continuations. */
async function settle(): Promise<void> {
  for (let i = 0; i < 20; i++) await Promise.resolve();
}

/**
 * TickCoalescer, driven by a script. "+n" adds n ticks. "ok" ends the
 * oldest send that runs; "fail" makes it throw. After each step: the
 * ticks of every send started so far.
 */
async function tickVectors(): Promise<{ script: string[]; sends: number[][] }[]> {
  const scripts = [
    ["+1", "ok"],
    ["+1", "+1", "+1", "-1", "+2", "ok", "ok"],
    ["-1", "+2", "-2", "ok"],
    ["+1", "fail", "+3", "ok"],
    ["+1", "+1", "fail", "+1", "ok", "ok"],
    ["+5", "-5", "ok", "+5", "-5"],
    ["+1", "ok", "+1", "ok", "+1", "ok"],
    ["+127", "+127", "+127", "ok", "ok"],
  ];
  const out = [];
  for (const script of scripts) {
    const sent: number[] = [];
    const waiting: { resolve: () => void; reject: (e: Error) => void }[] = [];
    const c = new TickCoalescer(
      (ticks) =>
        new Promise<void>((resolve, reject) => {
          sent.push(ticks);
          waiting.push({ resolve, reject });
        }),
    );
    const sends: number[][] = [];
    for (const step of script) {
      if (step === "ok") waiting.shift()?.resolve();
      else if (step === "fail") waiting.shift()?.reject(new Error("failed"));
      else c.add(Number(step));
      await settle();
      sends.push([...sent]);
    }
    out.push({ script, sends });
  }
  return out;
}

/**
 * Serial, driven by a script. "run" asks for a run; "ok" ends the task
 * that runs, "fail" makes it throw. After each step: how many times the
 * task started, and which run() calls (by number) have resolved.
 */
async function serialVectors(): Promise<{ script: string[]; steps: { started: number; resolved: number[] }[] }[]> {
  const scripts = [
    ["run", "ok"],
    ["run", "run", "run", "run", "ok", "ok"],
    ["run", "fail", "run", "ok"],
    ["run", "ok", "run", "ok"],
    ["run", "run", "fail", "ok", "run", "ok"],
    ["run", "run", "ok", "run", "ok", "ok"],
  ];
  const out = [];
  for (const script of scripts) {
    let started = 0;
    const waiting: { resolve: () => void; reject: (e: Error) => void }[] = [];
    const s = new Serial(
      () =>
        new Promise<void>((resolve, reject) => {
          started++;
          waiting.push({ resolve, reject });
        }),
    );
    const resolved: number[] = [];
    let calls = 0;
    const steps = [];
    for (const step of script) {
      if (step === "run") {
        const id = calls++;
        void s.run().then(() => resolved.push(id));
      } else if (step === "ok") waiting.shift()?.resolve();
      else waiting.shift()?.reject(new Error("failed"));
      await settle();
      steps.push({ started, resolved: [...resolved].sort((a, b) => a - b) });
    }
    out.push({ script, steps });
  }
  return out;
}

/** debounce from src/triggers.ts with a fake clock: calls at these times (ms) give fires at those. */
function debounceVectors(): { window: number; calls: number[]; fires: number[] }[] {
  const realSet = globalThis.setTimeout;
  const realClear = globalThis.clearTimeout;
  const out = [];
  try {
    for (const calls of [[0], [0, 10, 20], [0, 49, 98, 200], [0, 50, 100], [0, 51], [0, 100, 101, 300, 349, 351]]) {
      let now = 0;
      let next = 1;
      const timers = new Map<number, { at: number; fn: () => void }>();
      globalThis.setTimeout = ((fn: () => void, ms: number) => {
        const id = next++;
        timers.set(id, { at: now + ms, fn });
        return id;
      }) as unknown as typeof setTimeout;
      globalThis.clearTimeout = ((id: number) => {
        timers.delete(id);
      }) as unknown as typeof clearTimeout;
      const fires: number[] = [];
      const d = debounce(() => fires.push(now), 50);
      const runUntil = (t: number) => {
        for (;;) {
          const due = [...timers.entries()].filter(([, v]) => v.at <= t).sort((a, b) => a[1].at - b[1].at || a[0] - b[0])[0];
          if (!due) break;
          timers.delete(due[0]);
          now = due[1].at;
          due[1].fn();
        }
        now = t;
      };
      for (const t of calls) {
        runUntil(t);
        d();
      }
      runUntil(10_000);
      out.push({ window: 50, calls, fires });
    }
  } finally {
    globalThis.setTimeout = realSet;
    globalThis.clearTimeout = realClear;
  }
  return out;
}

json("vectors/status.json", status);
json("vectors/render.json", render);
json("vectors/behaviour.json", behaviour);

// ---------------------------------------------------------------------------
// JavaScript number and string rules the Go code copies (internal/jsfmt).

const NUMBERS = [
  0,
  -0,
  1,
  -1,
  0.5,
  -0.5,
  1.5,
  -1.5,
  2.5,
  -2.5,
  0.1,
  0.2,
  0.3,
  0.1 + 0.2,
  1 / 3,
  2 / 3,
  100,
  82.9,
  26.24,
  28.2,
  43.865,
  43.875,
  1.005,
  1.015,
  1.025,
  1.045,
  2.675,
  12.345,
  -12.345,
  0.125,
  0.375,
  -0.125,
  0.004999,
  0.005,
  0.015,
  -0.005,
  -0.015,
  99.995,
  199.5,
  1e-7,
  1.5e-7,
  1e-6,
  123456789012,
  1e20,
  1e21,
  1.5e21,
  123e25,
  5e-324,
  1.7976931348623157e308,
  2 ** 53,
  2 ** 53 + 2,
  0.000001234,
  1234.5678,
  114 / 120,
  0.95,
  1.6667,
  0.69,
  39,
  27.1,
  48.5,
  87.55,
  12.7,
  25.1,
  48.4,
  65.9,
  0.55,
  Math.PI,
  Math.E,
  4.35,
  4.45,
  -4.35,
  -4.45,
  1e-10,
  -1e-10,
  1234567.891,
  0.1 * 3,
  17 * 1.05,
  12.75 * 0.7,
  14 + 4 + 0.7 * 30,
];
for (let i = 0; i < 200; i++) NUMBERS.push(((i * 7919) % 20011) / 100 - 50, (i * 0.37) / 7, -((i * 13) / 9));
const jsfmt = {
  string: NUMBERS.map((v) => ({ v, bits: bits(v), s: String(v) })),
  round: NUMBERS.map((v) => ({ v, bits: bits(v), r: Math.round(v), rbits: bits(Math.round(v)) })),
  n: NUMBERS.map((v) => ({ v, bits: bits(v), n: String(Math.round(v * 100) / 100) })),
  round4: NUMBERS.map((v) => ({ v, bits: bits(v), s: String(Math.round(v * 10000) / 10000) })),
  round6: NUMBERS.map((v) => ({ v, bits: bits(v), s: String(Math.round(v * 1e6) / 1e6) })),
  number: [
    "",
    " ",
    "3",
    " 3 ",
    "\n12\t",
    "3.5",
    "3.",
    ".5",
    "-0",
    "+5",
    "-5",
    "abc",
    "3abc",
    "0x10",
    "0X1f",
    "0b11",
    "0o7",
    "1e3",
    "1E-2",
    "Infinity",
    "-Infinity",
    "infinity",
    "NaN",
    "1_000",
    "1,5",
    "00012",
    "1e400",
    "\u00a07",
    "\ufeff8",
    "-0x10",
  ].map((s) => {
    const v = Number(s);
    return { s, isNaN: Number.isNaN(v), v: Number.isNaN(v) || !Number.isFinite(v) ? String(v) : v, bits: bits(v) };
  }),
};
json("vectors/jsfmt.json", jsfmt);

// String.prototype.toUpperCase for every code point it changes.
const upper: [number, number[]][] = [];
for (let cp = 0; cp <= 0x10ffff; cp++) {
  if (cp >= 0xd800 && cp <= 0xdfff) continue;
  const s = String.fromCodePoint(cp);
  const u = s.toUpperCase();
  if (u !== s) upper.push([cp, [...u].map((c) => c.codePointAt(0)!)]);
}
json("vectors/upper.json", upper);

// The README: where the files came from, and what each one is.
const git = (...args: string[]) =>
  Bun.spawnSync(["git", ...args], { cwd: ROOT })
    .stdout.toString()
    .trim();
const commit = git("rev-parse", "HEAD");
const dirty = git("status", "--porcelain", "--untracked-files=no", "--", "src", "scripts", "internal/fonts", "examples") !== "";
write(
  "README.md",
  `# Golden files from the TypeScript tally

Recorded by \`scripts/golden.ts\` (\`./run golden\`) from commit ${commit}${dirty ? ", with changes not committed in src, scripts, internal/fonts or examples" : ""}.
Bun ${Bun.version}, resvg-js, opentype.js and jpeg-js from \`bun.lock\`.
Go tests read these files. Go never writes them. Do not edit them by hand.

| Path | What it is |
|---|---|
| \`cases.json\` | The render cases: name, what made it, pixel size by scale, and if a JPEG exists. |
| \`svg/<case>.svg\` | The exact SVG text of each case. |
| \`png/<case>@<scale>.png\` | The straight RGBA pixels that resvg-js gave, as PNG. Scale 1 is the deck path (\`rasterize\`); other scales are \`png()\` of \`tally render\`. |
| \`jpeg/<case>.jpg\` | The JPEG bytes the deck got for a 120 x 120 key or a 200 x 100 panel: @elgato-stream-deck's transform, then jpeg-js at quality 100. |
| \`covers/\` | The fixed test covers (640 x 640 PNG and JPEG) that the cover cases use as data URIs. |
| \`configs/dan-live.json\` | Dan's live config, as nix-config's \`hosts/dan-desktop/stream-deck.nix\` writes it (keys sorted by Nix). |
| \`render-files.json\` | The files of \`tally render\` for both configs, with and without \`--faces\`, in order. |
| \`widths.json.gz\` | Every \`textWidth\` call made while the cases rendered, and a broad sample: text, size, weight, letter spacing, width, and the float64 bits of the width. |
| \`glyphs.json\` | For the sample strings: the glyph ids, advances (font units) and kerning values that opentype.js used, per weight. |
| \`config/cases.json.gz\` | Config JSON texts (key order kept) with the exact error message, or the parsed config as JSON.stringify gave it. Hand cases, and mutations of both configs. |
| \`config/load-errors.json\` | \`loadConfig\` messages for files that cannot be read or parsed. The reason text comes from Bun; Go keeps only the start. |
| \`config/calibrate.json\` | \`parseKeyArea\` with the \`calibrate\` path. |
| \`vectors/status.json\` | \`outputLines\`, \`selectFace\`, \`parseLevel\`, \`parseBalance\`, \`parseTrack\`, \`siteName\`, \`firstPlayer\`, \`isAudioEvent\`, the media and ATEM faces. |
| \`vectors/render.json\` | \`balance\`, \`fitLabel\` and \`ellipsize\` results. |
| \`vectors/behaviour.json\` | \`show\`, \`turnArgv\`, \`slug\`, \`keyAreaJson\`, \`turnArea\`, \`childEnv\`, \`mediaStatus\`, and scripted runs of \`TickCoalescer\`, \`Serial\` and \`debounce\`. |
| \`vectors/jsfmt.json\` | \`String(number)\`, \`Math.round\`, \`n()\`, 4 and 6 decimal rounding, \`Number(string)\`. Numbers carry their float64 bits, because JSON loses -0. |
| \`vectors/upper.json\` | \`toUpperCase\` of every code point it changes. |

Notes:

- The \`proto key\` config case shows a TS bug: a state named \`__proto__\` is lost. Go must not copy it.
- The warn panels copy the border text of \`DialControl.svg()\` in \`src/engine.ts\`.
- The docs case copies the faces of \`scripts/docs-image.ts\`.
`,
);

console.log(`recorded ${cases.length} render cases, ${widths.size} widths, ${configCases.length} config cases to ${OUT}`);
