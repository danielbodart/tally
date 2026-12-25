// A key face: an icon, a label and a state word, centred on the key, in
// the colours of one tone.

import { capHeight, textWidth } from "./fonts.ts";
import { ICONS, type Icon } from "./icons.ts";
import { esc, n, svg, text } from "./svg.ts";
import { KEY, TONES, type Tone, type ToneName, WARN } from "./theme.ts";

export interface KeyFace {
  icon?: string | Icon;
  label?: string;
  sub?: string;
  tone: ToneName;
  /** A command of this key failed: show the warning face for a moment. */
  warn?: boolean;
  /**
   * An image behind the face, such as an album cover: a data URI of a
   * JPEG or PNG. It fills the face, cropped to a square, under a black
   * overlay of this opacity, and the text is light on it.
   */
  background?: { image: string; overlay: number };
}

/** The colours on a background image. */
export const ON_IMAGE: Tone = { bg: "#000000", icon: "#F4F4F5", label: "#F4F4F5", sub: "#D5D7DB" };

// Space between the parts, measured from cap top to cap bottom, as the
// mockup has them at 120/182 of its size.
const ICON_TO_LABEL = 11;
const LABEL_TO_SUB = 8;
const LINE_PITCH = 1.05;
const MIN_LABEL = 12;

export function resolveIcon(icon: string | Icon | undefined): Icon | undefined {
  if (icon === undefined) return undefined;
  if (typeof icon !== "string") return icon;
  const found = ICONS[icon];
  if (!found) throw new Error(`unknown icon "${icon}"`);
  return found;
}

/** The label in at most two lines that fit the key, and the size that makes them fit. */
export function fitLabel(label: string, maxWidth: number): { lines: string[]; size: number } {
  const { size: base, weight } = KEY.label;
  const ls = KEY.letterSpacing;
  const width = (s: string, size: number) => textWidth(s, size, weight, ls);
  const words = label.split(/\s+/).filter(Boolean);
  const candidates: string[][] = [[words.join(" ")]];
  // Two lines: every split point, the most even first.
  const splits: string[][] = [];
  for (let i = 1; i < words.length; i++) splits.push([words.slice(0, i).join(" "), words.slice(i).join(" ")]);
  splits.sort((a, b) => Math.abs(width(a[0]!, base) - width(a[1]!, base)) - Math.abs(width(b[0]!, base) - width(b[1]!, base)));
  candidates.push(...splits);
  for (let size = base; size >= MIN_LABEL; size -= 0.5) {
    for (const lines of candidates) {
      if (lines.every((l) => width(l, size) <= maxWidth)) return { lines, size };
    }
  }
  const lines = candidates[candidates.length - 1]!;
  const widest = Math.max(...lines.map((l) => width(l, MIN_LABEL)));
  return { lines, size: (MIN_LABEL * maxWidth) / widest };
}

export function iconSvg(icon: Icon, x: number, y: number, size: number, color: string): string {
  const s = size / 24;
  const fill = icon.filled ? color : "none";
  const solid = icon.solid ? `<path d="${icon.solid}" fill="${color}" stroke="none"/>` : "";
  return (
    `<g transform="translate(${n(x)} ${n(y)}) scale(${Math.round(s * 10000) / 10000})">` +
    `<path d="${icon.d}" fill="${fill}" stroke="${color}" stroke-width="${KEY.strokeWidth}" stroke-linecap="round" stroke-linejoin="round"/>` +
    `${solid}</g>`
  );
}

/**
 * A key face as an SVG of size × size. The design is laid out on the
 * 120 px key and scaled as one to the size, so the radius, the icon, the
 * text and the gaps all keep their proportions to the face.
 */
export function keySvg(face: KeyFace, faceSize: number = KEY.size): string {
  const drawn = designSvg(face);
  if (faceSize === KEY.size) return drawn;
  const k = Math.round((faceSize / KEY.size) * 1e6) / 1e6;
  return svg(faceSize, faceSize, `<g transform="scale(${k})">${inner(drawn)}</g>`);
}

function inner(s: string): string {
  return s.replace(/^<svg[^>]*>/, "").replace(/<\/svg>$/, "");
}

/**
 * Where the face goes in the key's 120 x 120 image. The deck's screen can
 * sit a little off from the key caps, so the face is made smaller by inset
 * on each side and moved by offset. All else is black.
 */
export interface KeyArea {
  inset: number;
  x: number;
  y: number;
}

export const FULL_AREA: KeyArea = { inset: 0, x: 0, y: 0 };

export function faceSize(area: KeyArea): number {
  return KEY.size - 2 * area.inset;
}

/** The face's top-left corner in the key image. */
export function facePosition(area: KeyArea): { x: number; y: number } {
  return { x: area.inset + area.x, y: area.inset + area.y };
}

/** A face, of faceSize(area), put into the black key image the deck gets. */
export function keyImageSvg(faceSvg: string, area: KeyArea): string {
  if (area.inset === 0 && area.x === 0 && area.y === 0) return faceSvg;
  const size = faceSize(area);
  const { x, y } = facePosition(area);
  return svg(
    KEY.size,
    KEY.size,
    `<rect width="${KEY.size}" height="${KEY.size}" fill="${KEY.outside}"/>` +
      `<svg x="${x}" y="${y}" width="${size}" height="${size}" viewBox="0 0 ${size} ${size}">${inner(faceSvg)}</svg>`,
  );
}

/** The key image for a face, as the deck gets it. */
export function keyImage(face: KeyFace, area: KeyArea = FULL_AREA): string {
  return keyImageSvg(keySvg(face, faceSize(area)), area);
}

function designSvg(face: KeyFace): string {
  const size = KEY.size;
  const background = face.warn ? undefined : face.background;
  const tone: Tone = face.warn ? TONES.idle : background ? ON_IMAGE : TONES[face.tone];
  // On a picture, one weight heavier, so the words hold against it.
  const labelWeight = background ? 700 : KEY.label.weight;
  const subWeight = background ? 600 : KEY.sub.weight;
  const icon = resolveIcon(face.icon);
  const label = face.label?.toUpperCase();
  const sub = face.warn ? "FAILED" : face.sub?.toUpperCase();
  const subColor = face.warn ? WARN : tone.sub;
  const maxWidth = size - 2 * KEY.padding;

  const fitted = label ? fitLabel(label, maxWidth) : { lines: [], size: KEY.label.size };
  const subSize = Math.min(KEY.sub.size, fitted.size);
  const labelCap = capHeight(fitted.size);
  const labelHeight = fitted.lines.length ? labelCap + (fitted.lines.length - 1) * fitted.size * LINE_PITCH : 0;
  const subCap = sub ? capHeight(subSize) : 0;
  const textHeight = labelHeight + (sub ? (labelHeight ? LABEL_TO_SUB : 0) + subCap : 0);

  // Two lines of label take room from the icon, so the whole still fits.
  let iconSize = icon ? KEY.icon : 0;
  const room = size - 2 * KEY.padding;
  const gap = icon && textHeight ? ICON_TO_LABEL : 0;
  if (iconSize + gap + textHeight > room) iconSize = Math.max(24, room - gap - textHeight);
  const total = iconSize + gap + textHeight;
  let y = (size - total) / 2;

  const parts: string[] = [];
  parts.push(`<rect width="${size}" height="${size}" fill="${KEY.outside}"/>`);
  parts.push(`<rect width="${size}" height="${size}" rx="${KEY.radius}" fill="${tone.bg}"/>`);
  if (background) {
    const overlay = Math.max(0, Math.min(1, background.overlay));
    parts.push(
      `<clipPath id="face"><rect width="${size}" height="${size}" rx="${KEY.radius}"/></clipPath>` +
        `<g clip-path="url(#face)"><image href="${esc(background.image)}" width="${size}" height="${size}" preserveAspectRatio="xMidYMid slice"/>` +
        `<rect width="${size}" height="${size}" fill="#000000" fill-opacity="${overlay}"/></g>`,
    );
  }
  if (face.warn) {
    parts.push(
      `<rect x="1.5" y="1.5" width="${size - 3}" height="${size - 3}" rx="${KEY.radius - 1}" fill="none" stroke="${WARN}" stroke-width="3"/>`,
    );
  }
  if (icon) {
    parts.push(iconSvg(icon, (size - iconSize) / 2, y, iconSize, tone.icon));
    y += iconSize + gap;
  }
  for (const [i, line] of fitted.lines.entries()) {
    const w = textWidth(line, fitted.size, labelWeight, KEY.letterSpacing);
    const base = y + labelCap + i * fitted.size * LINE_PITCH;
    parts.push(
      text({
        text: line,
        x: (size - w) / 2,
        baseline: base,
        size: fitted.size,
        weight: labelWeight,
        fill: tone.label,
        letterSpacing: KEY.letterSpacing,
      }),
    );
  }
  y += labelHeight;
  if (sub) {
    if (labelHeight) y += LABEL_TO_SUB;
    const w = textWidth(sub, subSize, subWeight, KEY.letterSpacing);
    parts.push(
      text({
        text: sub,
        x: (size - w) / 2,
        baseline: y + subCap,
        size: subSize,
        weight: subWeight,
        fill: subColor,
        letterSpacing: KEY.letterSpacing,
      }),
    );
  }
  return svg(size, size, parts.join(""));
}

/**
 * The calibration pattern, as a face: 2 px bands from each edge (red,
 * orange, yellow, green, blue, white), dark grey inside, and a 2 px white
 * cross at the centre. Put it in the key area to see where the screen's
 * edges and centre fall under the key cap.
 */
export const CALIBRATION_BANDS = ["#FF0000", "#FF8000", "#FFFF00", "#00FF00", "#0060FF", "#FFFFFF"];

export function calibrationSvg(size: number): string {
  const parts: string[] = [];
  CALIBRATION_BANDS.forEach((color, i) => {
    const o = i * 2;
    parts.push(`<rect x="${o}" y="${o}" width="${size - 2 * o}" height="${size - 2 * o}" fill="${color}"/>`);
  });
  const o = CALIBRATION_BANDS.length * 2;
  parts.push(`<rect x="${o}" y="${o}" width="${size - 2 * o}" height="${size - 2 * o}" fill="#303236"/>`);
  const c = size / 2;
  parts.push(`<rect x="${c - 1}" y="${o}" width="2" height="${size - 2 * o}" fill="#FFFFFF"/>`);
  parts.push(`<rect x="${o}" y="${c - 1}" width="${size - 2 * o}" height="2" fill="#FFFFFF"/>`);
  return svg(size, size, parts.join(""));
}

/** A key with nothing on it. */
export function blankKeySvg(): string {
  return svg(KEY.size, KEY.size, `<rect width="${KEY.size}" height="${KEY.size}" fill="${KEY.outside}"/>`);
}
