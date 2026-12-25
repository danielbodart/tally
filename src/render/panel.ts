// An LCD segment: the 200 x 100 strip above one dial.

import { capHeight, textWidth } from "./fonts.ts";
import { n, svg, text } from "./svg.ts";
import { LCD } from "./theme.ts";

export type PanelView =
  | { kind: "blank" }
  | {
      kind: "level";
      label: string;
      /** 0..100, or undefined when not known yet. */
      value?: number;
      muted?: boolean;
      /** Show LIVE next to the bar when not muted. MUTED shows always. */
      badge?: boolean;
      color?: string;
    }
  | {
      kind: "balance";
      left: string;
      right: string;
      /** -100..100: > 0 lowers the right side, < 0 lowers the left. */
      position?: number;
      leftColor?: string;
      rightColor?: string;
    }
  | {
      kind: "now-playing";
      /** undefined: no player. */
      track?: {
        status: "playing" | "paused" | "stopped";
        source: string;
        title: string;
        artist: string;
        /** 0..1, if known. */
        progress?: number;
      };
    };

export interface Balance {
  /** The level of each side, in percent. */
  left: number;
  right: number;
  /** The marker, as a fraction of the track from the left. */
  marker: number;
}

/**
 * The marker sits toward the side that is louder: a position of -30
 * lowers the left side to 70 % and puts the marker at 65 %, toward the right.
 */
export function balance(position: number): Balance {
  const p = Math.max(-100, Math.min(100, position));
  return {
    left: p < 0 ? 100 + p : 100,
    right: p > 0 ? 100 - p : 100,
    marker: 0.5 - p / 200,
  };
}

const W = LCD.segment;
const H = LCD.height;
const content = W - 2 * LCD.padX;
const barY = H - LCD.padY - LCD.bar;

function caption(label: string, x: number, baseline: number, fill: string, align: "left" | "right" = "left"): string {
  const t = label.toUpperCase();
  const { size, weight, letterSpacing } = LCD.caption;
  const w = textWidth(t, size, weight, letterSpacing);
  return text({ text: t, x: align === "left" ? x : x - w, baseline, size, weight, fill, letterSpacing });
}

function figure(value: string, right: number, baseline: number, size: number, fill: string): string {
  const w = textWidth(value, size, 700);
  return text({ text: value, x: right - w, baseline, size, weight: 700, fill });
}

function track(x: number, width: number): string {
  return `<rect x="${n(x)}" y="${barY}" width="${n(width)}" height="${LCD.bar}" rx="${LCD.bar / 2}" fill="${LCD.track}"/>`;
}

function fill(x: number, width: number, color: string): string {
  if (width <= 0) return "";
  return `<rect x="${n(x)}" y="${barY}" width="${n(width)}" height="${LCD.bar}" rx="${LCD.bar / 2}" fill="${color}"/>`;
}

function percent(v: number | undefined): string {
  return v === undefined ? "–" : `${Math.round(v)}%`;
}

function level(p: Extract<PanelView, { kind: "level" }>): string {
  const top = LCD.padY + 4;
  const bigBase = top + capHeight(LCD.big.size);
  const parts: string[] = [];
  parts.push(caption(p.label, LCD.padX, bigBase, LCD.muted));
  parts.push(figure(percent(p.value), W - LCD.padX, bigBase, LCD.big.size, p.muted ? LCD.muted : LCD.text));
  const badge = p.muted ? "MUTED" : p.badge ? "LIVE" : undefined;
  const color = p.muted ? LCD.alert : (p.color ?? LCD.level);
  let width = content;
  if (badge) {
    const { size, weight, letterSpacing } = LCD.caption;
    const bw = textWidth(badge, size, weight, letterSpacing);
    width = content - bw - 10;
    const base = barY + LCD.bar / 2 + capHeight(size) / 2;
    parts.push(text({ text: badge, x: W - LCD.padX - bw, baseline: base, size, weight, fill: color, letterSpacing }));
  }
  parts.push(track(LCD.padX, width));
  if (p.value !== undefined) parts.push(fill(LCD.padX, (width * Math.max(0, Math.min(100, p.value))) / 100, color));
  return parts.join("");
}

function balancePanel(p: Extract<PanelView, { kind: "balance" }>): string {
  const leftColor = p.leftColor ?? LCD.left;
  const rightColor = p.rightColor ?? LCD.right;
  const b = p.position === undefined ? undefined : balance(p.position);
  const top = LCD.padY + 4;
  const capBase = top + capHeight(LCD.caption.size);
  const valueBase = capBase + 6 + capHeight(LCD.value.size);
  const parts: string[] = [];
  parts.push(caption(p.left, LCD.padX, capBase, leftColor));
  parts.push(caption(p.right, W - LCD.padX, capBase, rightColor, "right"));
  const lv = percent(b?.left);
  parts.push(text({ text: lv, x: LCD.padX, baseline: valueBase, size: LCD.value.size, weight: 700, fill: LCD.text }));
  parts.push(figure(percent(b?.right), W - LCD.padX, valueBase, LCD.value.size, LCD.text));
  parts.push(track(LCD.padX, content));
  const centre = LCD.padX + content / 2;
  if (b) {
    const x = LCD.padX + content * b.marker;
    // From the centre to the marker, in the colour of the louder side.
    if (x > centre) parts.push(`<rect x="${n(centre)}" y="${barY}" width="${n(x - centre)}" height="${LCD.bar}" fill="${rightColor}"/>`);
    if (x < centre) parts.push(`<rect x="${n(x)}" y="${barY}" width="${n(centre - x)}" height="${LCD.bar}" fill="${leftColor}"/>`);
  }
  parts.push(`<rect x="${n(centre - 1)}" y="${barY - 4}" width="2" height="${LCD.bar + 8}" fill="${LCD.muted}"/>`);
  if (b) {
    const x = LCD.padX + content * b.marker;
    parts.push(`<circle cx="${n(x)}" cy="${barY + LCD.bar / 2}" r="${LCD.marker / 2}" fill="${LCD.text}"/>`);
  }
  return parts.join("");
}

/** The text cut to fit maxWidth, with an ellipsis if cut. */
export function ellipsize(t: string, size: number, weight: number, maxWidth: number, letterSpacing = 0): string {
  if (textWidth(t, size, weight, letterSpacing) <= maxWidth) return t;
  const chars = [...t];
  let lo = 0;
  let hi = chars.length;
  while (lo < hi) {
    const mid = Math.ceil((lo + hi) / 2);
    const s = `${chars.slice(0, mid).join("").trimEnd()}…`;
    if (textWidth(s, size, weight, letterSpacing) <= maxWidth) lo = mid;
    else hi = mid - 1;
  }
  return `${chars.slice(0, lo).join("").trimEnd()}…`;
}

const NOW = { padX: 16, title: 19, artist: 15, bar: 3, dim: "#5C5F66", fill: "#4DA3FF", tag: 11 } as const;

function nowPlaying(p: Extract<PanelView, { kind: "now-playing" }>): string {
  const t = p.track;
  const width = W - 2 * NOW.padX;
  const { size, weight, letterSpacing } = LCD.caption;
  const capBase = LCD.padY + 2 + capHeight(size);
  const parts: string[] = [];
  const barTop = H - LCD.padY - NOW.bar;
  const bar = (fraction: number | undefined, color: string) => {
    parts.push(`<rect x="${NOW.padX}" y="${barTop}" width="${width}" height="${NOW.bar}" rx="${NOW.bar / 2}" fill="${LCD.track}"/>`);
    if (fraction !== undefined && fraction > 0) {
      const w = Math.max(NOW.bar, width * Math.min(1, fraction));
      parts.push(`<rect x="${NOW.padX}" y="${barTop}" width="${n(w)}" height="${NOW.bar}" rx="${NOW.bar / 2}" fill="${color}"/>`);
    }
  };
  if (!t) {
    parts.push(text({ text: "NO PLAYER", x: NOW.padX, baseline: capBase, size, weight, fill: NOW.dim, letterSpacing }));
    bar(undefined, NOW.fill);
    return parts.join("");
  }
  // The tag first, so the source gives way to it.
  let sourceWidth = width;
  if (t.status !== "playing") {
    const word = t.status === "paused" ? "PAUSED" : "STOPPED";
    const tw = textWidth(word, NOW.tag, 700, 0.08);
    const padX = 5;
    const h = capHeight(NOW.tag) + 8;
    const x = W - NOW.padX - tw - 2 * padX;
    const y = capBase - capHeight(size) / 2 - h / 2;
    parts.push(`<rect x="${n(x)}" y="${n(y)}" width="${n(tw + 2 * padX)}" height="${n(h)}" rx="3" fill="${LCD.muted}"/>`);
    parts.push(
      text({
        text: word,
        x: x + padX,
        baseline: y + 4 + capHeight(NOW.tag),
        size: NOW.tag,
        weight: 700,
        fill: LCD.bg,
        letterSpacing: 0.08,
      }),
    );
    sourceWidth = x - NOW.padX - 8;
  }
  const source = ellipsize(t.source.toUpperCase(), size, weight, sourceWidth, letterSpacing);
  parts.push(text({ text: source, x: NOW.padX, baseline: capBase, size, weight, fill: LCD.muted, letterSpacing }));
  const titleBase = capBase + 9 + capHeight(NOW.title) + 1;
  const title = ellipsize(t.title || "Unknown", NOW.title, 700, width);
  parts.push(
    text({
      text: title,
      x: NOW.padX,
      baseline: titleBase,
      size: NOW.title,
      weight: 700,
      fill: t.status === "playing" ? LCD.text : LCD.muted,
    }),
  );
  if (t.artist) {
    const artistBase = titleBase + 6 + capHeight(NOW.artist) + 1;
    const artist = ellipsize(t.artist, NOW.artist, 500, width);
    parts.push(text({ text: artist, x: NOW.padX, baseline: artistBase, size: NOW.artist, weight: 500, fill: LCD.muted }));
  }
  bar(t.progress, t.status === "playing" ? NOW.fill : LCD.muted);
  return parts.join("");
}

export function panelSvg(p: PanelView, last = false): string {
  const parts = [`<rect width="${W}" height="${H}" fill="${LCD.bg}"/>`];
  if (p.kind === "level") parts.push(level(p));
  if (p.kind === "balance") parts.push(balancePanel(p));
  if (p.kind === "now-playing") parts.push(nowPlaying(p));
  if (!last) parts.push(`<rect x="${W - 1}" y="0" width="1" height="${H}" fill="${LCD.separator}"/>`);
  return svg(W, H, parts.join(""));
}
