// Small helpers to write SVG by hand.

export function esc(text: string): string {
  return text.replace(/[&<>"']/g, (c) => `&#${c.charCodeAt(0)};`);
}

/** A number for an attribute: two decimals at most, no trailing zeros. */
export function n(v: number): string {
  return String(Math.round(v * 100) / 100);
}

export interface TextRun {
  text: string;
  x: number;
  baseline: number;
  size: number;
  weight: number;
  fill: string;
  letterSpacing?: number;
}

export function text(t: TextRun): string {
  const ls = t.letterSpacing ? ` letter-spacing="${n(t.letterSpacing * t.size)}"` : "";
  return `<text x="${n(t.x)}" y="${n(t.baseline)}" font-family="Barlow Condensed" font-size="${n(t.size)}" font-weight="${t.weight}"${ls} fill="${t.fill}">${esc(t.text)}</text>`;
}

export function svg(width: number, height: number, body: string): string {
  return `<svg xmlns="http://www.w3.org/2000/svg" width="${width}" height="${height}" viewBox="0 0 ${width} ${height}">${body}</svg>`;
}
