// `tally render`: every face of a layout as PNG files, to review the
// design without the deck. With --live it also runs the status commands
// once (they only read) and draws what the deck would show now.

import { mkdirSync } from "node:fs";
import { join } from "node:path";
import { ArtCache } from "./art.ts";
import type { Config, Dial, Status } from "./config.ts";
import { ATEM_FACES } from "./engine.ts";
import type { Runner } from "./exec.ts";
import { mediaFace, runStatus } from "./media.ts";
import { blankKeySvg, faceSize, type KeyFace, keyImageSvg, keySvg } from "./render/key.ts";
import { type PanelView, panelSvg } from "./render/panel.ts";
import { png } from "./render/raster.ts";
import { LCD } from "./render/theme.ts";
import { outputLines, parseBalance, parseLevel, parseTrack, selectFace, type Track } from "./state.ts";

export interface Rendered {
  files: string[];
}

function slug(s: string): string {
  return (
    s
      .toLowerCase()
      .replace(/[^a-z0-9]+/g, "-")
      .replace(/^-|-$/g, "") || "state"
  );
}

function inner(svg: string): string {
  return svg.replace(/^<svg[^>]*>/, "").replace(/<\/svg>$/, "");
}

/** The whole deck, keys over the LCD strip, as it looks from the front. */
export function deckSvg(keys: string[], panels: string[]): string {
  const gap = 24;
  const pad = 32;
  const width = pad * 2 + 4 * 120 + 3 * gap;
  const lcdScale = (width - 2 * pad) / LCD.width;
  const lcdHeight = LCD.height * lcdScale;
  const height = pad * 2 + 2 * 120 + gap + gap + lcdHeight;
  let body = `<rect width="${width}" height="${height}" rx="24" fill="#1A1B1E"/>`;
  keys.forEach((k, i) => {
    const x = pad + (i % 4) * (120 + gap);
    const y = pad + Math.floor(i / 4) * (120 + gap);
    body += `<svg x="${x}" y="${y}" width="120" height="120" viewBox="0 0 120 120">${inner(k)}</svg>`;
  });
  const top = pad + 2 * 120 + 2 * gap;
  body += `<g transform="translate(${pad} ${top}) scale(${lcdScale})">`;
  panels.forEach((p, i) => {
    body += `<svg x="${i * LCD.segment}" y="0" width="${LCD.segment}" height="${LCD.height}">${inner(p)}</svg>`;
  });
  body += "</g>";
  return `<svg xmlns="http://www.w3.org/2000/svg" width="${width}" height="${height}" viewBox="0 0 ${width} ${height}">${body}</svg>`;
}

function samplePanels(dial: Dial): [string, PanelView][] {
  const p = dial.panel;
  switch (p.kind) {
    case "blank":
      return [["blank", { kind: "blank" }]];
    case "level":
      return [
        ["live", { kind: "level", label: p.label, value: 40, badge: p.badge, color: p.color }],
        ["muted", { kind: "level", label: p.label, value: 40, muted: true, badge: p.badge, color: p.color }],
        ["unknown", { kind: "level", label: p.label, badge: p.badge, color: p.color }],
      ];
    case "balance": {
      const b = (position?: number): PanelView => ({
        kind: "balance",
        left: p.left,
        right: p.right,
        position,
        leftColor: p.leftColor,
        rightColor: p.rightColor,
      });
      return [
        ["centre", b(0)],
        ["right-louder", b(-30)],
        ["left-louder", b(60)],
        ["unknown", b()],
      ];
    }
    case "now-playing":
      return [
        [
          "playing",
          {
            kind: "now-playing",
            track: {
              status: "playing",
              source: "Spotify",
              title: "Everything In Its Right Place (Remastered)",
              artist: "Radiohead",
              progress: 0.35,
            },
          },
        ],
        [
          "paused",
          {
            kind: "now-playing",
            track: { status: "paused", source: "YouTube", title: "Live at the BBC", artist: "Radiohead", progress: 0.7 },
          },
        ],
        ["no-player", { kind: "now-playing" }],
      ];
  }
}

function livePanel(dial: Dial, stdout: string): PanelView {
  const p = dial.panel;
  switch (p.kind) {
    case "blank":
      return { kind: "blank" };
    case "level": {
      const l = parseLevel(stdout);
      return { kind: "level", label: p.label, value: l?.value, muted: l?.muted, badge: p.badge, color: p.color };
    }
    case "balance":
      return {
        kind: "balance",
        left: p.left,
        right: p.right,
        position: parseBalance(stdout),
        leftColor: p.leftColor,
        rightColor: p.rightColor,
      };
    case "now-playing": {
      const t = parseTrack(stdout, p.hosts);
      if (!t) return { kind: "now-playing" };
      const progress = t.position !== undefined && t.length ? t.position / t.length : undefined;
      return { kind: "now-playing", track: { status: t.status, source: t.source, title: t.title, artist: t.artist, progress } };
    }
  }
}

export interface RenderOptions {
  /** Also write each face alone, without the key area's black margin, as face-*.png. */
  faces?: boolean;
  /** Sees the SVG and the scale of each file before it is written. scripts/golden.ts records them. */
  onSvg?: (name: string, svg: string, scale: number) => void;
}

/** A stand-in cover for the media key's sample faces: a soft gradient, as a PNG would give. */
export const SAMPLE_COVER = `data:image/svg+xml;base64,${Buffer.from(
  '<svg xmlns="http://www.w3.org/2000/svg" width="300" height="300"><defs><linearGradient id="g" x1="0" y1="0" x2="1" y2="1"><stop offset="0" stop-color="#1D6FA3"/><stop offset="0.55" stop-color="#7B3FA0"/><stop offset="1" stop-color="#E0663A"/></linearGradient></defs><rect width="300" height="300" fill="url(#g)"/><circle cx="210" cy="95" r="60" fill="#FFD36B" fill-opacity="0.85"/><path d="M0 230 Q75 170 150 220 T300 200 V300 H0z" fill="#10141F" fill-opacity="0.7"/></svg>',
).toString("base64")}`;

export async function renderAll(
  config: Config,
  out: string,
  runner?: Runner,
  options: RenderOptions = {},
  art?: ArtCache,
): Promise<Rendered> {
  mkdirSync(out, { recursive: true });
  const files: string[] = [];
  const write = async (name: string, svg: string, scale: number) => {
    options.onSvg?.(name, svg, scale);
    const file = join(out, `${name}.png`);
    await Bun.write(file, png(svg, scale));
    files.push(file);
  };
  // key-*.png is the 120 px image the deck gets; face-*.png the face alone.
  const area = config.keyArea;
  const drawKey = async (name: string, face: KeyFace): Promise<string> => {
    const faceSvg = keySvg(face, faceSize(area));
    const image = keyImageSvg(faceSvg, area);
    await write(`key-${name}`, image, 2);
    if (options.faces) await write(`face-${name}`, faceSvg, 2);
    return image;
  };
  const live = async (status: Status | undefined) => (runner && status ? (await runStatus(status, runner)).stdout : undefined);

  const overviewKeys: string[] = [];
  for (const [i, key] of config.keys.entries()) {
    if (!key) {
      overviewKeys.push(blankKeySvg());
      continue;
    }
    let first: string | undefined;
    if (key.kind === "atem-fade-to-black") {
      const base = { icon: "fade-to-black", label: "Fade to black", ...key.face };
      for (const state of Object.keys(ATEM_FACES) as (keyof typeof ATEM_FACES)[]) {
        const svg = await drawKey(`${i}-${state}`, selectFace(base, { [state]: { ...ATEM_FACES[state], ...key.states[state] } }, state));
        first ??= svg;
      }
      await drawKey(`${i}-failed`, { ...selectFace(base, {}, undefined), warn: true });
    } else if (key.kind === "media") {
      const sample = (status: "playing" | "paused"): Track => ({ status, source: "Spotify", title: "Below zero", artist: "Kimo Sounds" });
      first = await drawKey(`${i}-playing-art`, mediaFace(key, sample("playing"), SAMPLE_COVER));
      await drawKey(`${i}-paused-art`, mediaFace(key, sample("paused"), SAMPLE_COVER));
      await drawKey(`${i}-playing`, mediaFace(key, sample("playing"), undefined));
      await drawKey(`${i}-no-player`, mediaFace(key, undefined, undefined));
      await drawKey(`${i}-failed`, { ...mediaFace(key, sample("playing"), undefined), warn: true });
      const now = await live(key.status);
      if (now !== undefined) {
        const track = parseTrack(now, key.hosts);
        const cover = track?.art && key.art ? await (art ?? new ArtCache()).get(track.art) : undefined;
        first = await drawKey(`${i}-now`, mediaFace(key, track, cover));
      }
    } else {
      const now = await live(key.status);
      const extra = outputLines(now).slice(1);
      const names = Object.keys(key.states);
      if (!names.includes("default")) names.push("default");
      for (const name of names) {
        const stdout = [name === "default" ? "" : name, ...extra].join("\n");
        const svg = await drawKey(`${i}-${slug(name)}`, selectFace(key.face, key.states, stdout));
        first ??= svg;
      }
      await drawKey(`${i}-failed`, { ...selectFace(key.face, key.states, undefined), warn: true });
      if (now !== undefined) first = await drawKey(`${i}-now`, selectFace(key.face, key.states, now));
    }
    overviewKeys.push(first ?? blankKeySvg());
  }

  const overviewPanels: string[] = [];
  for (const [i, dial] of config.dials.entries()) {
    const last = i === config.dials.length - 1;
    if (!dial) {
      const svg = panelSvg({ kind: "blank" }, last);
      overviewPanels.push(svg);
      await write(`dial-${i}-blank`, svg, 2);
      continue;
    }
    let first: string | undefined;
    for (const [name, view] of samplePanels(dial)) {
      const svg = panelSvg(view, last);
      first ??= svg;
      await write(`dial-${i}-${name}`, svg, 2);
    }
    const now = await live(dial.status);
    if (now !== undefined) {
      first = panelSvg(livePanel(dial, now), last);
      await write(`dial-${i}-now`, first, 2);
    }
    overviewPanels.push(first ?? panelSvg({ kind: "blank" }, last));
  }
  await write("deck", deckSvg(overviewKeys, overviewPanels), 2);
  return { files };
}
